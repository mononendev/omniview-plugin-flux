import { CodeEditor, type PageHeaderFact, type PageHeaderState } from '@omniviewdev/kit';
import type { ContextV1, DetailPageV1, DetailPageViewV1, DetailState, DetailView } from '@omniviewdev/runtime/ui/pages/v1';
import { resourceVisualKey, typeVisualKey, type HostRecord } from '@omniviewdev/runtime/ui/v2';
import { useMemo } from 'react';

import { overviewSections } from '../detail/sections';
import { useFluxConnection } from '../data/connection';
import { rowOf, type FluxRow } from '../data/rows';
import { useRecords } from '../data/useRecords';
import { STATE_LABEL, STATE_ROLE, type FluxObject } from '../flux';
import { PROVIDER, type FluxKind } from '../kinds';
import { connectionFace, stateCell } from './shared';

/** The Kubernetes object, as the JSON tab shows it: the object itself, without what the backend adds for the pages. */
export function jsonOf(object: FluxObject): string {
  const { omniview: _summary, ...plain } = object;
  return JSON.stringify(plain, null, 2);
}

function headerState(row: FluxRow): PageHeaderState {
  const label = STATE_LABEL[row.state];
  const role = STATE_ROLE[row.state];
  return role === 'progress' ? { label, role } : { label, role };
}

/** The view of one object: its header, and the Overview and JSON tabs. A function of the row alone. */
export function viewOf(kind: FluxKind, row: FluxRow): DetailView {
  const facts: PageHeaderFact[] = [{ text: kind.kind }, ...(row.namespace === '' ? [] : [{ text: row.namespace, icon: 'folder' as const }])];
  return {
    visual: resourceVisualKey(row.record.addressKey),
    extensionScopeKey: row.key,
    state: headerState(row),
    facts,
    tabs: {
      overview: { kind: 'overview', sections: overviewSections(row.object, stateCell(row.state, row.message)) },
      json: {
        kind: 'custom',
        fill: true,
        content: <CodeEditor uri={`flux://${kind.kind}/${row.id}.json`} language="json" value={jsonOf(row.object)} readOnly accessibleLabel={`${kind.kind} ${row.name} as JSON`} />,
      },
    },
  };
}

/** The data hook of the page of one object: the connection, the records of its type and the one the route names. */
function useKindDetail(kind: FluxKind, context: ContextV1): DetailPageViewV1 {
  const { route } = context;
  const namespace = route.params.namespace ?? '';
  const name = route.params.name ?? '';
  const connection = useFluxConnection(context.plugin, route.connection);
  const read = useRecords(connection, kind.type);
  const id = `${namespace}/${name}`;
  const record: HostRecord | undefined = useMemo(() => read.records.find((candidate) => candidate.record.reference.address.id === id), [read.records, id]);
  const row = useMemo(() => (record === undefined ? undefined : rowOf(kind, record)), [kind, record]);
  const view = useMemo(() => (row === undefined ? undefined : viewOf(kind, row)), [kind, row]);

  let state: DetailState;
  if (namespace === '' || name === '') {
    state = { kind: 'not-found' };
  } else if (row !== undefined) {
    state = read.state.kind === 'failed' ? { kind: 'failed', message: read.state.message, retry: read.state.retry } : { kind: 'ready' };
  } else if (read.state.kind === 'loading') {
    state = { kind: 'loading' };
  } else if (read.state.kind === 'failed') {
    state = { kind: 'failed', message: read.state.message, retry: read.state.retry };
  } else if (!read.served) {
    state = { kind: 'failed', message: `This cluster does not serve ${kind.plural}.` };
  } else if (!read.complete) {
    state = { kind: 'loading' };
  } else {
    state = { kind: 'not-found', message: `${kind.kind} ${name} doesn't exist in ${namespace}. It may have been deleted.` };
  }

  return {
    scope: [connectionFace(connection)],
    source: { state, view, refreshing: read.refreshing, refresh: read.refresh },
    resourceReference: row?.reference,
    // The host makes the object's actions from its record, so it gets one only while what is shown is current.
    record: state.kind === 'ready' && record !== undefined ? () => record : undefined,
  };
}

/** The page of one Flux object. */
export function detailPage(kind: FluxKind): DetailPageV1 {
  return {
    kind: 'detail',
    resourceType: typeVisualKey(PROVIDER, kind.type),
    definition: {
      kind: kind.kind,
      tile: { icon: kind.icon, type: typeVisualKey(PROVIDER, kind.type) },
      identity: { name: 'name', facets: ['namespace'] },
      list: { page: kind.listPage, label: kind.plural },
      tabs: [
        { id: 'overview', label: 'Overview', icon: 'layout-dashboard' },
        { id: 'json', label: 'JSON', icon: 'braces' },
      ],
    },
    usePage: (context) => useKindDetail(kind, context),
  };
}
