import { CellView, type Cell, type DataTableColumn, type IconName, type PageLinkTarget, type StatusCell } from '@omniviewdev/kit';
import type { FrameV1, ShellScopeFace } from '@omniviewdev/runtime/ui/pages/v1';

import type { FluxConnection } from '../data/connection';
import { STATE_LABEL, STATE_ROLE, shortRevision, type FluxState } from '../flux';
import { FLUX_KINDS, kindByName, type FluxKind } from '../kinds';
import { PLUGIN_NAME } from '../plugin';

/** The most characters a scope face's text may have (`ShellScopeFace.text`). */
const FACE_LIMIT = 24;

/** The scope lane's Connection face. A page declares its lane from its first render, whatever it does not know yet. */
export function connectionFace(connection: Pick<FluxConnection, 'name' | 'status'>): ShellScopeFace {
  const text = connection.name ?? (connection.status === 'loading' ? 'Loading…' : 'None');
  return { label: 'Connection', icon: 'server', text: text.length > FACE_LIMIT ? `${text.slice(0, FACE_LIMIT - 1)}…` : text, role: 'connection' };
}

export const frameOf = (title: string, icon: IconName, face: ShellScopeFace): FrameV1 => ({ tab: { title, icon }, path: [PLUGIN_NAME, title], scope: [face] });

/** The status cell of a state: the glyph of its role beside the state's own word. */
export function stateCell(state: FluxState, message?: string): StatusCell {
  const cell: StatusCell = { kind: 'status', label: STATE_LABEL[state], role: STATE_ROLE[state] };
  return message === undefined || message === '' ? cell : { ...cell, tip: message };
}

/** Where the page of one Flux object is: the one place a name, a reference and the palette all open. */
export function detailTarget(kind: FluxKind, namespace: string, name: string): PageLinkTarget {
  return { page: kind.detailPage, params: { namespace, name } };
}

/** A reference to another object: a link to its page when it is a Flux kind the plugin has a page for, plain text when it is not. */
export function refCell(kindName: string, name: string, namespace: string, home?: string): Cell {
  const kind = kindByName(kindName);
  const where = home !== undefined && namespace !== home ? ` (${namespace})` : '';
  const text = `${kindName}/${name}${where}`;
  if (kind === undefined || name === '*' || name === '') {
    return { kind: 'text', text, mono: true };
  }
  return { kind: 'ref', text, to: detailTarget(kind, namespace, name) };
}

export const textCell = (text: string | undefined, mono = false): Cell =>
  text === undefined || text === '' ? { kind: 'none' } : mono ? { kind: 'text', text, mono: true } : { kind: 'text', text };

export const ageCell = (iso: string | undefined): Cell => {
  const at = iso === undefined ? Number.NaN : Date.parse(iso);
  return Number.isNaN(at) ? { kind: 'none', reason: 'Not reported' } : { kind: 'age', at };
};

export const revisionCell = (revision: string): Cell => (revision === '' ? { kind: 'none', reason: 'No revision' } : { kind: 'text', text: shortRevision(revision), mono: true, tip: revision });

/** A column that draws one kit cell for a row. */
export function cellColumn<TRow>(
  id: string,
  header: string,
  fit: DataTableColumn<TRow>['fit'],
  cell: (row: TRow) => Cell,
  rest: Partial<Pick<DataTableColumn<TRow>, 'width' | 'sortKey' | 'sortKind' | 'defaultHidden' | 'lead' | 'text'>> = {},
): DataTableColumn<TRow> {
  return { id, header, fit, cell: (row) => <CellView cell={cell(row)} />, ...rest };
}

/** The kind of a Flux type, for a reference by kind name. */
export const kinds = FLUX_KINDS;
