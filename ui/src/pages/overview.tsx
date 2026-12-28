import {
  CellView,
  DataTable,
  EmptyState,
  ListRows,
  Notice,
  PageHeader,
  SectionCard,
  Stack,
  StatStrip,
  useMenu,
  ViewFrame,
  type DataTableColumn,
  type ListRow,
  type StatItem,
} from '@omniviewdev/kit';
import type { CustomPageContextV1, CustomPageV1 } from '@omniviewdev/runtime/ui/pages/v1';
import { useMemo, useState } from 'react';

import type { ControllerRow, Counts, FluxRow } from '../data/rows';
import { useOverview } from '../data/useOverview';
import { STATE_ORDER } from '../flux';
import { OVERVIEW_PAGE } from '../kinds';
import { PLUGIN_NAME, TILE } from '../plugin';
import { menuItemsOf, type ActionAnswer } from './actions';
import { ageCell, cellColumn, detailTarget, revisionCell, stateCell, textCell } from './shared';

const TITLE = 'Overview';

/**
 * The words of the notice over partial counts: each kind that failed to read with its cause, and each kind whose API group the cluster did not answer for. Nothing when every kind was read.
 */
export function partialWords(failures: ReadonlyArray<{ readonly kind: string; readonly message: string }>, unread: readonly string[]): string | undefined {
  const named = new Set(failures.map((failure) => failure.kind));
  const parts = [...failures.map((failure) => `${failure.kind}: ${failure.message}`), ...unread.filter((kind) => !named.has(kind)).map((kind) => `${kind}: the cluster did not answer`)];
  return parts.length === 0 ? undefined : `Some Flux resources could not be loaded: ${parts.join('; ')}. Counts are partial.`;
}

export const NO_CONTROLLERS_WORDS = 'No Flux controllers were found in the flux-system namespace.';

export function emptyWords(total: number, partial: boolean): string {
  if (total === 0) return partial ? 'No readable Flux resources found.' : 'No Flux resources found.';
  return `All ${total} ${partial ? 'readable ' : ''}Flux resources are ready.`;
}

const tableColumns: ReadonlyArray<DataTableColumn<FluxRow>> = [
  cellColumn<FluxRow>('state', 'Status', 'fixed', (row) => stateCell(row.state), { width: 132, sortKey: (row) => STATE_ORDER.indexOf(row.state), sortKind: 'number' }),
  cellColumn<FluxRow>('kind', 'Kind', 'flex', (row) => textCell(row.kind.kind), { sortKey: (row) => row.kind.kind, text: (row) => row.kind.kind }),
  cellColumn<FluxRow>('namespace', 'Namespace', 'flex', (row) => textCell(row.namespace), { sortKey: (row) => row.namespace, text: (row) => row.namespace }),
  {
    ...cellColumn<FluxRow>('name', 'Name', 'id', (row) => ({ kind: 'ref', text: row.name, to: detailTarget(row.kind, row.namespace, row.name) }), { sortKey: (row) => row.name.toLowerCase(), text: (row) => row.name }),
    required: true,
  },
  cellColumn<FluxRow>('revision', 'Revision', 'flex', (row) => revisionCell(row.revision), { text: (row) => row.revision.slice(0, 20) }),
  cellColumn<FluxRow>('since', 'Since', 'fixed', (row) => ageCell(row.since), { width: 80, sortKey: (row) => (row.since === undefined ? undefined : Date.parse(row.since)), sortKind: 'number' }),
  cellColumn<FluxRow>('message', 'Message', 'flex', (row) => (row.state === 'ready' ? { kind: 'none' } : textCell(row.message)), { text: (row) => row.message }),
];

const statItems = (counts: Counts): readonly StatItem[] => [
  { label: 'Resources', value: counts.total },
  { label: 'Ready', value: counts.ready },
  { label: 'Failing', value: counts.failing, ...(counts.failing > 0 ? { tone: 'error' as const } : {}) },
  { label: 'Reconciling', value: counts.pending, ...(counts.pending > 0 ? { tone: 'info' as const } : {}) },
  { label: 'Suspended', value: counts.suspended, ...(counts.suspended > 0 ? { tone: 'warning' as const } : {}) },
];

function controllerRows(controllers: readonly ControllerRow[]): readonly ListRow[] {
  return controllers.map((controller) => ({
    id: controller.key,
    title: controller.name,
    detail: controller.version === '' ? undefined : controller.version,
    meta: (
      <CellView
        cell={{
          kind: 'status',
          label: controller.ready ? 'Ready' : `${controller.readyReplicas}/${controller.replicas} ready`,
          role: controller.ready ? 'healthy' : 'error',
          tip: `${controller.namespace}/${controller.name}: ${controller.readyReplicas}/${controller.replicas} replicas ready`,
        }}
      />
    ),
  }));
}

function Overview({ context }: { readonly context: CustomPageContextV1 }) {
  const { plugin, route } = context;
  const overview = useOverview(plugin, route.connection);
  const { connection, rows, counts, groups, controllers, unread, failures } = overview;
  const attention = useMemo(() => rows.filter((row) => row.state !== 'ready'), [rows]);
  const partialText = partialWords(failures, unread);
  const partial = partialText !== undefined;
  const [answer, setAnswer] = useState<ActionAnswer | undefined>(undefined);
  const menu = useMenu((key) => {
    const row = rows.find((candidate) => candidate.key === key);
    return row === undefined ? null : menuItemsOf(plugin, row, setAnswer);
  }, rows);
  const fluxVersion = controllers.map((controller) => controller.fluxVersion).find((version) => version !== '');

  let body;
  if (overview.failure !== undefined) {
    body = (
      <EmptyState
        icon="octagon-x"
        title="Flux could not be read"
        hint={overview.failure}
        action={{ label: 'Retry', onSelect: overview.retry }}
      />
    );
  } else if (overview.loading && rows.length === 0) {
    body = <EmptyState icon="loader" title="Loading Flux resources" />;
  } else if (!overview.installed) {
    body = <EmptyState icon="git-branch" title="Flux is not installed on this cluster" hint="None of the Flux resource types were found. Install Flux with `flux bootstrap` or `flux install`, then reopen this page." />;
  } else {
    body = (
      <Stack gap={12}>
        {partialText === undefined ? null : <Notice tone="warning">{partialText}</Notice>}
        {answer === undefined ? null : (
          <Notice tone={answer.tone === 'success' ? 'success' : 'error'} live="status" dismiss={{ label: 'Dismiss', onDismiss: () => setAnswer(undefined) }}>
            {answer.text}
          </Notice>
        )}
        <StatStrip label="Flux resources" items={statItems(counts)} />
        <StatStrip
          label="By kind"
          items={groups.map((group) => ({
            label: group.title,
            value: group.counts.total,
            note: group.counts.total === 0 ? undefined : `${group.counts.ready} ready${group.counts.failing > 0 ? `, ${group.counts.failing} failing` : ''}${group.counts.suspended > 0 ? `, ${group.counts.suspended} suspended` : ''}`,
            ...(group.counts.failing > 0 ? { tone: 'error' as const } : group.counts.suspended > 0 ? { tone: 'warning' as const } : {}),
          }))}
        />
        {overview.controllersKnown ? (
          controllers.length === 0 ? (
            <Notice tone="warning">{NO_CONTROLLERS_WORDS}</Notice>
          ) : (
            <SectionCard title="Controllers" count={controllers.length} meta={fluxVersion === undefined ? undefined : `Flux ${fluxVersion}`}>
              <ListRows label="Flux controllers" rows={controllerRows(controllers)} />
            </SectionCard>
          )
        ) : null}
        <SectionCard title="Flux resources" count={rows.length} meta={attention.length === 0 ? undefined : `${attention.length} need attention`}>
          {rows.length === 0 || attention.length === 0 ? (
            <Notice tone={rows.length === 0 ? 'info' : 'success'}>{emptyWords(rows.length, partial)}</Notice>
          ) : null}
          {rows.length === 0 ? null : <DataTable label="Flux resources" rows={rows} getRowKey={(row) => row.key} columns={tableColumns} maxHeight={420} rowMenu={menu} />}
        </SectionCard>
      </Stack>
    );
  }

  return (
    <ViewFrame
      label="Flux overview"
      header={<PageHeader title={TITLE} subtitle={connection.name ?? PLUGIN_NAME} tile={TILE} facts={fluxVersion === undefined ? [] : [{ text: `Flux ${fluxVersion}` }]} />}
    >
      {body}
    </ViewFrame>
  );
}

/** The page a connection opens: Flux's own overview of the cluster. The Kubernetes cluster view's "Flux" status bar item opens it for the same connection. */
export const overviewPage = { kind: 'custom', scope: 'connection', title: TITLE, icon: 'layout-template', layout: 'frame', Body: Overview } satisfies CustomPageV1;

export { OVERVIEW_PAGE };
