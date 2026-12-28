import type { DataTableColumn } from '@omniviewdev/kit';
import type { ContextV1, FilterListPageV1, ListFilterCatalog, ListFilterPageViewV1 } from '@omniviewdev/runtime/ui/pages/v1';
import { typeVisualKey, useResolvedResourceTarget, type TypeActionTarget } from '@omniviewdev/runtime/ui/v2';
import { useMemo } from 'react';

import { useFluxConnection } from '../data/connection';
import { byAttention, rowsOf, type FluxRow } from '../data/rows';
import { useRecords } from '../data/useRecords';
import { STATE_LABEL, STATE_ORDER } from '../flux';
import { PROVIDER, type FluxKind } from '../kinds';
import { ageCell, cellColumn, connectionFace, detailTarget, frameOf, revisionCell, stateCell, textCell } from './shared';

const nameColumn = (): DataTableColumn<FluxRow> => ({
  ...cellColumn<FluxRow>('name', 'Name', 'id', (row) => ({ kind: 'ref', text: row.name, to: detailTarget(row.kind, row.namespace, row.name) }), {
    sortKey: (row) => row.name.toLowerCase(),
    text: (row) => row.name,
  }),
  required: true,
});

/** The columns of every list: what Flux says of an object is the same for each kind. */
function columnsOf(): ReadonlyArray<DataTableColumn<FluxRow>> {
  return [
    cellColumn<FluxRow>('state', 'Status', 'fixed', (row) => stateCell(row.state), {
      width: 132,
      sortKey: (row) => STATE_ORDER.indexOf(row.state),
      sortKind: 'number',
    }),
    nameColumn(),
    cellColumn<FluxRow>('namespace', 'Namespace', 'flex', (row) => textCell(row.namespace), { sortKey: (row) => row.namespace, text: (row) => row.namespace }),
    cellColumn<FluxRow>('revision', 'Revision', 'flex', (row) => revisionCell(row.revision), { sortKey: (row) => row.revision, text: (row) => row.revision.slice(0, 20) }),
    cellColumn<FluxRow>('since', 'Since', 'fixed', (row) => ageCell(row.since), { width: 80, sortKey: (row) => (row.since === undefined ? undefined : Date.parse(row.since)), sortKind: 'number' }),
    cellColumn<FluxRow>('message', 'Message', 'flex', (row) => (row.state === 'ready' ? { kind: 'none' } : textCell(row.message)), { text: (row) => row.message }),
  ];
}

const filters: ListFilterCatalog<FluxRow> = {
  fields: [
    { id: 'state', label: 'Status', kind: 'choice', options: STATE_ORDER.map((state) => ({ value: state, label: STATE_LABEL[state] })), read: (row) => row.state },
    { id: 'namespace', label: 'Namespace', kind: 'string', suggest: 'observed', read: (row) => row.namespace },
  ],
  primary: 'state',
  pinned: ['state', 'namespace'],
};

/** The data hook of the list of one kind: the rows of its type, worst state first, in the connection the page is read in. */
function useKindList(kind: FluxKind, context: ContextV1): ListFilterPageViewV1<FluxRow> {
  const connection = useFluxConnection(context.plugin, context.route.connection);
  const read = useRecords(connection, kind.type);
  const { records, complete } = read;
  const rows = useMemo(() => [...rowsOf(kind, records)].sort(byAttention), [kind, records]);
  const unserved = connection.status === 'ready' && !read.served;
  const readable = read.state.kind === 'ready' && !unserved;
  const route = useMemo(() => ({ connection: connection.connection ?? '' }), [connection.connection]);
  const target = useResolvedResourceTarget({ pluginID: context.plugin, route, type: kind.type, enabled: read.served }).data?.target;
  // The host offers a row's actions only while the page names the type that it lists, whole.
  const typeTarget = useMemo<TypeActionTarget | undefined>(
    () => (target === undefined || !complete ? undefined : { provider: target.provider, authority: target.authority, type: kind.type, scope: target.scope }),
    [target, complete, kind.type],
  );
  return {
    frame: frameOf(kind.plural, kind.icon, connectionFace(connection)),
    source: {
      state: unserved
        ? { kind: 'failed', message: `This cluster does not serve ${kind.plural}. The Flux controller that provides them may not be installed.` }
        : read.state,
      rows,
      complete: read.complete,
      refreshing: read.refreshing,
      refresh: read.refresh,
      filtering: {
        contextKey: `${context.route.connection ?? ''}/${kind.type}`,
        received: readable ? 'snapshot' : rows.length > 0 ? 'page' : 'none',
        enumeration: read.complete && !unserved ? 'exhausted' : rows.length > 0 ? 'partial' : 'unknown',
        access: readable ? 'readable' : 'stale',
      },
    },
    record: (row) => row.record,
    typeTarget,
  };
}

/** The list page of one kind, drawn by the host from this definition and the data hook. The host's action surfaces come from the backend's action descriptors, through `record`. */
export function listPage(kind: FluxKind): FilterListPageV1<FluxRow> {
  const columns = columnsOf();
  return {
    kind: 'filter-list',
    resourceType: typeVisualKey(PROVIDER, kind.type),
    definition: {
      title: kind.plural,
      nouns: { one: kind.kind, other: kind.plural },
      tile: { icon: kind.icon, type: typeVisualKey(PROVIDER, kind.type) },
      columns,
      defaultSort: { column: 'state', direction: 'ascending' },
      filters,
      lines: 1,
      getRowKey: (row) => row.key,
      searchText: (row) => `${row.name} ${row.namespace} ${row.revision} ${row.message}`.toLowerCase(),
      rowDetail: (row) => ({ page: kind.detailPage, params: { namespace: row.namespace, name: row.name } }),
      rowLabel: (row) => row.name,
    },
    usePage: (context) => useKindList(kind, context),
  };
}
