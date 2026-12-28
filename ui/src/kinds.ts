import type { IconName } from '@omniviewdev/kit';

/** The resource provider the plugin's backend serves its types under. */
export const PROVIDER = 'flux';

export type KindGroupId = 'deploy' | 'sources' | 'notifications' | 'image';

export const KIND_GROUPS: ReadonlyArray<{ readonly id: KindGroupId; readonly label: string }> = [
  { id: 'deploy', label: 'Deploy' },
  { id: 'sources', label: 'Sources' },
  { id: 'notifications', label: 'Notifications' },
  { id: 'image', label: 'Image automation' },
];

export type FluxKind = {
  /** The Kubernetes kind, which is also the last part of the type id. */
  readonly kind: string;
  readonly plural: string;
  readonly group: KindGroupId;
  readonly icon: IconName;
  /** The type id the backend's catalog uses. */
  readonly type: string;
  /** The ids of this kind's pages in `contributionV1.pages`. */
  readonly listPage: string;
  readonly detailPage: string;
  /** What the backend offers on the kind (`kindDef` in `pkg/flux/kinds.go`): its controller acts on a reconcile request; it can be reconciled with the source it reads; it honours `spec.suspend`. */
  readonly reconcilable: boolean;
  readonly withSource: boolean;
  readonly suspendable: boolean;
};

const kind = (name: string, plural: string, group: KindGroupId, icon: IconName, can: Partial<Pick<FluxKind, 'withSource'>> & { reconcilable?: false; suspendable?: false } = {}): FluxKind => ({
  kind: name,
  plural,
  group,
  icon,
  type: `flux::v1::${name}`,
  listPage: `list-${name.toLowerCase()}`,
  detailPage: `detail-${name.toLowerCase()}`,
  reconcilable: can.reconcilable ?? true,
  withSource: can.withSource ?? false,
  suspendable: can.suspendable ?? true,
});

/** The 13 Flux custom resource kinds, in the order the sidebar lists them. */
export const FLUX_KINDS: readonly FluxKind[] = [
  kind('Kustomization', 'Kustomizations', 'deploy', 'layers', { withSource: true }),
  kind('HelmRelease', 'HelmReleases', 'deploy', 'package', { withSource: true }),
  kind('GitRepository', 'GitRepositories', 'sources', 'git-branch'),
  kind('OCIRepository', 'OCIRepositories', 'sources', 'container'),
  kind('HelmRepository', 'HelmRepositories', 'sources', 'archive'),
  kind('HelmChart', 'HelmCharts', 'sources', 'box', { withSource: true }),
  kind('Bucket', 'Buckets', 'sources', 'hard-drive'),
  kind('Alert', 'Alerts', 'notifications', 'bell', { reconcilable: false, suspendable: false }),
  kind('Provider', 'Providers', 'notifications', 'plug', { reconcilable: false, suspendable: false }),
  kind('Receiver', 'Receivers', 'notifications', 'inbox'),
  kind('ImageRepository', 'ImageRepositories', 'image', 'boxes'),
  kind('ImagePolicy', 'ImagePolicies', 'image', 'list-checks', { suspendable: false }),
  kind('ImageUpdateAutomation', 'ImageUpdateAutomations', 'image', 'refresh'),
];

/** The type id of the Flux controller Deployments. */
export const CONTROLLER_TYPE = 'flux::v1::Controller';

export const kindByName = (name: string): FluxKind | undefined => FLUX_KINDS.find((k) => k.kind === name);
export const kindByType = (type: string): FluxKind | undefined => FLUX_KINDS.find((k) => k.type === type);

/** The deploy and source kinds the Overview counts, as the previous Flux page did. */
export const OVERVIEW_KINDS: readonly FluxKind[] = FLUX_KINDS.filter((k) => k.group === 'deploy' || k.group === 'sources');

export const OVERVIEW_PAGE = 'overview';
