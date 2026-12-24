import type { Cell, TagItem } from '@omniviewdev/kit';
import type { DetailKvRow, DetailKvSection, DetailListRow, DetailListSection, DetailSection, DetailTagsSection, DetailTableSection } from '@omniviewdev/runtime/ui/pages/v1';

import { formatBytes, readyCondition, shortRevision, type FluxCondition, type FluxObject } from '../flux';
import { ageCell, refCell, textCell } from '../pages/shared';

// What the previous plugin's side panel said of each kind (`components/sidebar/*`), as the sections of the Overview of a detail page. A row whose value is empty is left out; a section with no row is not drawn.

type Spec = Record<string, any> | undefined;
type Pair = readonly [label: string, cell: Cell | undefined];

const flag = (value: unknown): Cell | undefined => (typeof value === 'boolean' ? { kind: 'bool', value, trueLabel: 'yes', falseLabel: 'no' } : undefined);
const mono = (value: unknown): Cell | undefined => (value === undefined || value === null || value === '' ? undefined : { kind: 'text', text: String(value), mono: true });
const text = (value: unknown): Cell | undefined => (value === undefined || value === null || value === '' || value === false ? undefined : { kind: 'text', text: String(value) });
const count = (value: unknown): Cell | undefined => (typeof value === 'number' && value > 0 ? { kind: 'number', value, unit: 'count' } : undefined);

function kv(id: string, title: string, pairs: readonly Pair[], columns?: 1 | 2): DetailKvSection | undefined {
  const rows: DetailKvRow[] = pairs.flatMap(([label, cell]): DetailKvRow[] => (cell === undefined ? [] : [{ label, cell }]));
  return rows.length === 0 ? undefined : { kind: 'kv', id, title, rows, ...(columns === undefined ? {} : { columns }) };
}

type ObjectRef = { kind?: string; name?: string; namespace?: string };

/** References, one to a row, such as `dependsOn` or an alert's event sources. */
function refs(id: string, title: string, list: readonly ObjectRef[] | undefined, home: string, kind?: string): DetailListSection | undefined {
  const rows: DetailListRow[] = (list ?? []).flatMap((ref, i): DetailListRow[] => {
    const name = ref.name ?? '';
    if (name === '') return [];
    return [{ id: `${ref.kind ?? kind ?? ''}/${ref.namespace ?? home}/${name}/${i}`, title: refCell(ref.kind ?? kind ?? '', name, ref.namespace ?? home, home) }];
  });
  return rows.length === 0 ? undefined : { kind: 'list', id, title, rows, count: rows.length };
}

function tags(id: string, title: string, values: readonly string[] | undefined): DetailTagsSection | undefined {
  const items: TagItem[] = (values ?? []).map((key) => ({ key }));
  return items.length === 0 ? undefined : { kind: 'tags', id, title, items };
}

/** The reference a Git or OCI source tracks, in the order Flux resolves them. */
const refOf = (ref: Record<string, string> | undefined): string | undefined => {
  if (!ref) return undefined;
  const key = ['commit', 'digest', 'name', 'semver', 'tag', 'branch'].find((k) => ref[k]);
  return key ? `${key} ${ref[key]}` : undefined;
};

const secretRow = (spec: Spec, label = 'Secret'): Pair => [label, text(spec?.secretRef?.name)];

function artifact(object: FluxObject): DetailKvSection | undefined {
  const artifactOf = object.status?.artifact;
  return kv('artifact', 'Artifact', [
    ['Revision', artifactOf?.revision ? { kind: 'text', text: shortRevision(artifactOf.revision), mono: true, tip: artifactOf.revision } : undefined],
    ['Fetched', artifactOf?.lastUpdateTime ? ageCell(artifactOf.lastUpdateTime) : undefined],
    ['Size', text(formatBytes(artifactOf?.size))],
  ]);
}

const defined = <T>(items: ReadonlyArray<T | undefined>): T[] => items.filter((item): item is T => item !== undefined);

function kustomization(object: FluxObject, home: string): DetailSection[] {
  const { spec, status } = object;
  const source = spec?.sourceRef;
  const applied = status?.lastAppliedRevision as string | undefined;
  const attempted = status?.lastAttemptedRevision as string | undefined;
  const substituteFrom = spec?.postBuild?.substituteFrom as ObjectRef[] | undefined;
  return defined([
    kv('source', 'Source', [
      ['Source', source?.name ? refCell(source.kind ?? '', source.name, source.namespace ?? home, home) : undefined],
      ['Path', text(spec?.path ?? './')],
      ['Applied', applied ? { kind: 'text', text: shortRevision(applied), mono: true, tip: applied } : undefined],
      ['Attempted', attempted && attempted !== applied ? { kind: 'text', text: shortRevision(attempted), mono: true, tip: attempted } : undefined],
    ]),
    kv('apply', 'Apply', [
      ['Prune', flag(spec?.prune)],
      ['Wait', flag(spec?.wait)],
      ['Force', flag(spec?.force)],
      ['Target namespace', text(spec?.targetNamespace)],
      ['Service account', text(spec?.serviceAccountName)],
      ['Remote cluster', text(spec?.kubeConfig?.secretRef?.name)],
      ['Decryption', text(spec?.decryption?.provider)],
      ['Health checks', count((spec?.healthChecks as unknown[] | undefined)?.length)],
      ['Timeout', text(spec?.timeout)],
      ['Retry interval', text(spec?.retryInterval)],
      ['Managed objects', count((status?.inventory?.entries as unknown[] | undefined)?.length)],
    ]),
    refs('depends-on', 'Depends on', spec?.dependsOn, home, 'Kustomization'),
    refs('substitutes-from', 'Substitutes from', substituteFrom?.map((ref) => ({ ...ref, namespace: home })), home),
  ]);
}

function helmRelease(object: FluxObject, home: string): DetailSection[] {
  const { spec, status } = object;
  const chart = spec?.chart?.spec;
  const source = spec?.chartRef ?? chart?.sourceRef;
  // Flux records the HelmChart it generated as "<namespace>/<name>".
  const [chartNamespace, chartName] = ((status?.helmChart as string | undefined) ?? '').split('/');
  const release = status?.history?.[0];
  const valuesFrom = spec?.valuesFrom as ObjectRef[] | undefined;
  return defined([
    kv('chart', 'Chart', [
      ['Chart', text(chart?.chart)],
      ['Version', chart ? text(chart.version ?? '*') : undefined],
      ['Source', source?.name ? refCell(source.kind ?? 'HelmChart', source.name, source.namespace ?? home, home) : undefined],
      ['Helm chart', chartName ? refCell('HelmChart', chartName, chartNamespace ?? home, home) : undefined],
    ]),
    kv('release', 'Release', [
      ['Name', text(release?.name ?? spec?.releaseName)],
      ['Namespace', text(release?.namespace ?? spec?.targetNamespace)],
      ['Revision', text(release?.version)],
      ['Chart version', mono(release?.chartVersion)],
      ['App version', mono(release?.appVersion)],
      ['Helm status', text(release?.status)],
      ['Deployed', release?.lastDeployed ? ageCell(release.lastDeployed) : undefined],
      ['Attempted', status?.lastAttemptedRevision !== release?.chartVersion ? mono(status?.lastAttemptedRevision) : undefined],
      ['Install failures', count(status?.installFailures)],
      ['Upgrade failures', count(status?.upgradeFailures)],
    ]),
    kv('behaviour', 'Behaviour', [
      ['Drift detection', text(spec?.driftDetection?.mode)],
      ['Install retries', text(spec?.install?.remediation?.retries)],
      ['Upgrade retries', text(spec?.upgrade?.remediation?.retries)],
      ['Service account', text(spec?.serviceAccountName)],
      ['Remote cluster', text(spec?.kubeConfig?.secretRef?.name)],
      ['Timeout', text(spec?.timeout)],
    ]),
    refs('values-from', 'Values from', valuesFrom?.map((ref) => ({ ...ref, namespace: home })), home),
    refs('depends-on', 'Depends on', spec?.dependsOn, home, 'HelmRelease'),
  ]);
}

function gitRepository(object: FluxObject): DetailSection[] {
  const { spec } = object;
  return defined([
    kv('repository', 'Repository', [
      ['URL', mono(spec?.url)],
      ['Tracking', text(refOf(spec?.ref) ?? 'branch master')],
      secretRow(spec),
      ['Provider', text(spec?.provider)],
      ['Submodules', flag(spec?.recurseSubmodules)],
      ['Verify', spec?.verify ? text(`${spec.verify.mode ?? 'HEAD'} signature`) : undefined],
      ['Ignore', spec?.ignore ? text('custom rules') : undefined],
      ['Timeout', text(spec?.timeout)],
    ]),
    artifact(object),
  ]);
}

function ociRepository(object: FluxObject): DetailSection[] {
  const { spec, status } = object;
  const metadata = status?.artifact?.metadata as Record<string, string> | undefined;
  return defined([
    kv('repository', 'Repository', [
      ['URL', mono(spec?.url)],
      ['Tracking', text(refOf(spec?.ref) ?? 'tag latest')],
      ['Provider', text(spec?.provider)],
      secretRow(spec),
      ['Verify', text(spec?.verify?.provider)],
      ['Layer', text(spec?.layerSelector?.mediaType)],
      ['Insecure', flag(spec?.insecure)],
      ['Timeout', text(spec?.timeout)],
    ]),
    artifact(object),
    kv('built-from', 'Built from', [
      ['Source', mono(metadata?.['org.opencontainers.image.source'])],
      ['Revision', mono(metadata?.['org.opencontainers.image.revision'])],
      ['Created', text(metadata?.['org.opencontainers.image.created'])],
    ]),
  ]);
}

function helmRepository(object: FluxObject): DetailSection[] {
  const { spec } = object;
  const oci = spec?.type === 'oci';
  return defined([
    kv('repository', 'Repository', [
      ['URL', mono(spec?.url)],
      ['Type', text(oci ? 'OCI registry' : 'HTTP index')],
      ['Provider', text(spec?.provider)],
      secretRow(spec),
      ['Pass credentials', flag(spec?.passCredentials)],
      ['Insecure', flag(spec?.insecure)],
      ['Timeout', text(spec?.timeout)],
    ]),
    // OCI repositories are only read by charts; there is no index to fetch.
    oci ? undefined : artifact(object),
  ]);
}

function helmChart(object: FluxObject, home: string): DetailSection[] {
  const { spec, status } = object;
  const source = spec?.sourceRef;
  return defined([
    kv('chart', 'Chart', [
      ['Chart', text(spec?.chart)],
      ['Version', text(spec?.version ?? '*')],
      ['Source', source?.name ? refCell(source.kind ?? '', source.name, home) : undefined],
      ['Values files', text((spec?.valuesFiles as string[] | undefined)?.join(', '))],
      ['Rebuild on', text(spec?.reconcileStrategy)],
      ['Verify', text(spec?.verify?.provider)],
    ]),
    artifact(object),
    kv('observed', 'Observed', [
      ['Chart name', text(status?.observedChartName)],
      ['Source revision', status?.observedSourceArtifactRevision ? { kind: 'text', text: shortRevision(status.observedSourceArtifactRevision), mono: true, tip: status.observedSourceArtifactRevision } : undefined],
    ]),
  ]);
}

function bucket(object: FluxObject): DetailSection[] {
  const { spec } = object;
  return defined([
    kv('bucket', 'Bucket', [
      ['Bucket', text(spec?.bucketName)],
      ['Endpoint', mono(spec?.endpoint)],
      ['Provider', text(spec?.provider)],
      ['Region', text(spec?.region)],
      ['Prefix', text(spec?.prefix)],
      secretRow(spec),
      ['Insecure', flag(spec?.insecure)],
      ['Timeout', text(spec?.timeout)],
    ]),
    artifact(object),
  ]);
}

function alert(object: FluxObject, home: string): DetailSection[] {
  const { spec } = object;
  return defined([
    kv('alert', 'Alert', [
      ['Provider', spec?.providerRef?.name ? refCell('Provider', spec.providerRef.name, home) : undefined],
      ['Severity', text(spec?.eventSeverity ?? 'info')],
      ['Summary', text(spec?.summary ?? spec?.eventMetadata?.summary)],
      ['Include patterns', count((spec?.inclusionList as unknown[] | undefined)?.length)],
      ['Exclude patterns', count((spec?.exclusionList as unknown[] | undefined)?.length)],
    ]),
    refs('event-sources', 'Event sources', spec?.eventSources, home),
  ]);
}

function provider(object: FluxObject): DetailSection[] {
  const { spec } = object;
  return defined([
    kv('provider', 'Provider', [
      ['Type', text(spec?.type)],
      ['Channel', text(spec?.channel)],
      ['Address', mono(spec?.address)],
      ['Username', text(spec?.username)],
      secretRow(spec),
      ['Proxy', mono(spec?.proxy)],
      ['Timeout', text(spec?.timeout)],
    ]),
  ]);
}

function receiver(object: FluxObject, home: string): DetailSection[] {
  const { spec, status } = object;
  return defined([
    kv('receiver', 'Receiver', [['Type', text(spec?.type)], ['Webhook path', mono(status?.webhookPath)], secretRow(spec)]),
    tags('events', 'Events', spec?.events as string[] | undefined),
    refs('reconciles', 'Reconciles', spec?.resources, home),
  ]);
}

function imageRepository(object: FluxObject): DetailSection[] {
  const { spec, status } = object;
  const scan = status?.lastScanResult;
  return defined([
    kv('image', 'Image', [
      ['Image', mono(status?.canonicalImageName ?? spec?.image)],
      ['Provider', text(spec?.provider)],
      secretRow(spec),
      ['Exclusions', count((spec?.exclusionList as unknown[] | undefined)?.length)],
    ]),
    kv('last-scan', 'Last scan', [['Tags found', count(scan?.tagCount)], ['Scanned', scan?.scanTime ? ageCell(scan.scanTime) : undefined]]),
    tags('latest-tags', 'Latest tags', scan?.latestTags as string[] | undefined),
  ]);
}

/** The rule a policy picks a tag by, e.g. `semver >=1.0.0`. */
const policyRule = (policy: Record<string, any> | undefined): string | undefined => {
  if (policy?.semver) return `semver ${policy.semver.range}`;
  if (policy?.alphabetical) return `alphabetical, ${policy.alphabetical.order ?? 'asc'}`;
  if (policy?.numerical) return `numerical, ${policy.numerical.order ?? 'asc'}`;
  return undefined;
};

function imagePolicy(object: FluxObject, home: string): DetailSection[] {
  const { spec, status } = object;
  const repository = spec?.imageRepositoryRef;
  const latest = status?.latestRef;
  const previous = status?.observedPreviousRef;
  return defined([
    kv('policy', 'Policy', [
      ['Repository', repository?.name ? refCell('ImageRepository', repository.name, repository.namespace ?? home, home) : undefined],
      ['Select by', text(policyRule(spec?.policy))],
      ['Tag filter', mono(spec?.filterTags?.pattern)],
      ['Extract', mono(spec?.filterTags?.extract)],
      ['Digest', text(spec?.digestReflectionPolicy)],
    ]),
    kv('selected-image', 'Selected image', [
      ['Latest', mono(latest ? `${latest.name}:${latest.tag}` : status?.latestImage)],
      ['Digest', mono(latest?.digest)],
      ['Previous', mono(previous ? `${previous.name}:${previous.tag}` : status?.observedPreviousImage)],
    ]),
  ]);
}

function imageUpdateAutomation(object: FluxObject, home: string): DetailSection[] {
  const { spec, status } = object;
  const source = spec?.sourceRef;
  const author = spec?.git?.commit?.author;
  return defined([
    kv('git', 'Git', [
      ['Repository', source?.name ? refCell(source.kind ?? 'GitRepository', source.name, source.namespace ?? home, home) : undefined],
      ['Checkout branch', text(spec?.git?.checkout?.ref?.branch)],
      ['Push branch', text(spec?.git?.push?.branch)],
      ['Author', author ? text(`${author.name ?? ''} <${author.email ?? ''}>`) : undefined],
      ['Update path', text(spec?.update?.path)],
      ['Strategy', text(spec?.update?.strategy)],
    ]),
    kv('last-run', 'Last run', [
      ['Ran', status?.lastAutomationRunTime ? ageCell(status.lastAutomationRunTime) : undefined],
      ['Pushed commit', mono((status?.lastPushCommit as string | undefined)?.slice(0, 12))],
      ['Pushed', status?.lastPushTime ? ageCell(status.lastPushTime) : undefined],
    ]),
    tags('policies', 'Policies applied', Object.keys((status?.observedPolicies as Record<string, unknown> | undefined) ?? {})),
  ]);
}

const KIND_SECTIONS: Record<string, (object: FluxObject, home: string) => DetailSection[]> = {
  Kustomization: kustomization,
  HelmRelease: helmRelease,
  GitRepository: (object) => gitRepository(object),
  OCIRepository: (object) => ociRepository(object),
  HelmRepository: (object) => helmRepository(object),
  HelmChart: helmChart,
  Bucket: (object) => bucket(object),
  Alert: alert,
  Provider: (object) => provider(object),
  Receiver: receiver,
  ImageRepository: (object) => imageRepository(object),
  ImagePolicy: imagePolicy,
  ImageUpdateAutomation: imageUpdateAutomation,
};

function conditionsTable(conditions: readonly FluxCondition[]): DetailTableSection<FluxCondition> | undefined {
  if (conditions.length === 0) return undefined;
  return {
    kind: 'table',
    id: 'conditions',
    title: 'Conditions',
    count: conditions.length,
    rows: conditions,
    getRowKey: (condition) => condition.type,
    columns: [
      { id: 'type', header: 'Type', cell: (c) => ({ kind: 'text', text: c.type }) },
      { id: 'status', header: 'Status', width: 96, cell: (c) => ({ kind: 'bool', value: c.status === 'True', trueLabel: 'True', falseLabel: c.status }) },
      { id: 'reason', header: 'Reason', cell: (c) => textCell(c.reason) },
      { id: 'message', header: 'Message', cell: (c) => textCell(c.message) },
      { id: 'changed', header: 'Changed', width: 80, cell: (c) => ageCell(c.lastTransitionTime) },
    ],
  };
}

/** The status block every kind has: how the object stands, how often it reconciles, and what the controller last said. */
function status(object: FluxObject, stateCell: Cell): DetailKvSection | undefined {
  const ready = readyCondition(object);
  const suspended = object.spec?.suspend === true;
  return kv('status', 'Status', [
    ['Status', stateCell],
    ['Interval', text(object.spec?.interval)],
    ['Message', ready?.message ? { kind: 'text', text: ready.message } : undefined],
    ['Suspended', suspended ? flag(true) : undefined],
    ['Last change', ready?.lastTransitionTime ? ageCell(ready.lastTransitionTime) : undefined],
  ]);
}

/** The sections of the Overview of one object: its status, what is particular to its kind, its conditions and its labels. */
export function overviewSections(object: FluxObject, stateCell: Cell): readonly DetailSection[] {
  const home = object.metadata?.namespace ?? '';
  const labels = object.metadata?.labels ?? {};
  const labelTags: TagItem[] = Object.entries(labels).map(([key, value]) => ({ key, value }));
  return defined<DetailSection>([
    status(object, stateCell),
    ...(KIND_SECTIONS[object.kind ?? '']?.(object, home) ?? []),
    conditionsTable(object.status?.conditions ?? []),
    labelTags.length === 0 ? undefined : { kind: 'tags', id: 'labels', title: 'Labels', items: labelTags },
  ]);
}

