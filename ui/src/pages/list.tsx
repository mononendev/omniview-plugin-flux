import type { DataTableColumn } from '@omniviewdev/kit';
import type { ContextV1, ListPageV1, ListPageViewV1, ListQuickFilters } from '@omniviewdev/runtime/ui/pages/v1';
import { typeVisualKey } from '@omniviewdev/runtime/ui/v2';
import { useMemo } from 'react';

import { useFluxConnection } from '../data/connection';
import { byAttention, rowsOf, type FluxRow } from '../data/rows';
import { useRecords } from '../data/useRecords';
import { STATE_ORDER } from '../flux';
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

const quickFilters: ListQuickFilters<FluxRow> = {
  label: 'Object state',
  filters: [
    { id: 'attention', label: 'Needs attention', tone: 'error', test: (row) => row.state !== 'ready' },
    { id: 'failing', label: 'Failing', tone: 'error', test: (row) => row.state === 'failed' || row.state === 'stalled' },
    { id: 'reconciling', label: 'Reconciling', tone: 'info', test: (row) => row.state === 'reconciling' || row.state === 'unknown' },
    { id: 'suspended', label: 'Suspended', tone: 'warning', test: (row) => row.state === 'suspended' },
  ],
};

/** The data hook of the list of one kind: the rows of its type, worst state first, in the connection the page is read in. */
function useKindList(kind: FluxKind, context: ContextV1): ListPageViewV1<FluxRow> {
  const connection = useFluxConnection(context.plugin, context.route.connection);
  const read = useRecords(connection, kind.type);
  const { records } = read;
  const rows = useMemo(() => [...rowsOf(kind, records)].sort(byAttention), [kind, records]);
  const unserved = connection.status === 'ready' && !read.served;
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
    },
    record: (row) => row.record,
  };
}

/** The list page of one kind, drawn by the host from this definition and the data hook. The host's action surfaces come from the backend's action descriptors, through `record`. */
export function listPage(kind: FluxKind): ListPageV1<FluxRow> {
  const columns = columnsOf();
  return {
    kind: 'list',
    resourceType: typeVisualKey(PROVIDER, kind.type),
    definition: {
      title: kind.plural,
      nouns: { one: kind.kind, other: kind.plural },
      tile: { icon: kind.icon, type: typeVisualKey(PROVIDER, kind.type) },
      columns,
      defaultSort: { column: 'state', direction: 'ascending' },
      quickFilters,
      lines: 1,
      getRowKey: (row) => row.key,
      searchText: (row) => `${row.name} ${row.namespace} ${row.revision} ${row.message}`.toLowerCase(),
      rowDetail: (row) => ({ page: kind.detailPage, params: { namespace: row.namespace, name: row.name } }),
      rowLabel: (row) => row.name,
    },
    usePage: (context) => useKindList(kind, context),
  };
}
