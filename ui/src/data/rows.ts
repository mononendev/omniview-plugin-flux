import type { HostRecord, ResourceReference } from '@omniviewdev/runtime/ui/v2';

import { STATE_ORDER, type ControllerSummary, type FluxObject, type FluxState } from '../flux';
import type { FluxKind } from '../kinds';

/** One Flux object, as a list and the Overview draw it. A row is made once from its record and never changed. */
export type FluxRow = {
  /** `HostRecord.key`, the host's identity of the record. */
  readonly key: string;
  readonly record: HostRecord;
  readonly reference: ResourceReference;
  readonly kind: FluxKind;
  /** `<namespace>/<name>`, the record's id. */
  readonly id: string;
  readonly namespace: string;
  readonly name: string;
  readonly object: FluxObject;
  readonly state: FluxState;
  readonly ready: boolean | null;
  readonly message: string;
  readonly revision: string;
  /** When the Ready condition last changed, as the Since column says it. */
  readonly since: string | undefined;
  /** Epoch milliseconds the object was created, when it says. */
  readonly createdAt: number | undefined;
  readonly suspended: boolean;
};

const STATES = new Set<string>(STATE_ORDER);

/** The object a record holds. A body that is no object is an empty one: the row then says unknown. */
export function objectOf(record: HostRecord): FluxObject {
  const body = record.record.body;
  return typeof body === 'object' && body !== null && !Array.isArray(body) ? (body as FluxObject) : {};
}

export function rowOf(kind: FluxKind, record: HostRecord): FluxRow {
  const object = { ...objectOf(record), kind: kind.kind };
  const summary = object.omniview;
  const state: FluxState = summary !== undefined && STATES.has(summary.state) ? summary.state : 'unknown';
  const created = object.metadata?.creationTimestamp === undefined ? Number.NaN : Date.parse(object.metadata.creationTimestamp);
  const ready = object.status?.conditions?.find((c) => c.type === 'Ready');
  const { address } = record.record.reference;
  return {
    key: record.key,
    record,
    reference: record.record.reference,
    kind,
    id: address.id,
    namespace: object.metadata?.namespace ?? '',
    name: object.metadata?.name ?? address.id,
    object,
    state,
    ready: summary?.ready ?? null,
    message: summary?.message ?? '',
    revision: summary?.revision ?? '',
    since: ready?.lastTransitionTime,
    createdAt: Number.isNaN(created) ? undefined : created,
    suspended: summary?.suspended ?? false,
  };
}

export const rowsOf = (kind: FluxKind, records: readonly HostRecord[]): readonly FluxRow[] => records.map((record) => rowOf(kind, record));

/** Worst state first, then kind, namespace and name. */
export function byAttention(a: FluxRow, b: FluxRow): number {
  return (
    STATE_ORDER.indexOf(a.state) - STATE_ORDER.indexOf(b.state) ||
    a.kind.kind.localeCompare(b.kind.kind) ||
    a.namespace.localeCompare(b.namespace) ||
    a.name.localeCompare(b.name)
  );
}

export type Counts = { readonly total: number; readonly ready: number; readonly failing: number; readonly pending: number; readonly suspended: number };

/** Tallies rows into the buckets the Overview shows. */
export function countStates(rows: readonly FluxRow[]): Counts {
  const count = (...states: FluxState[]) => rows.filter((row) => states.includes(row.state)).length;
  return { total: rows.length, ready: count('ready'), failing: count('failed', 'stalled'), pending: count('reconciling', 'unknown'), suspended: count('suspended') };
}

export type ControllerRow = {
  readonly key: string;
  readonly name: string;
  readonly namespace: string;
  readonly version: string;
  readonly fluxVersion: string;
  readonly replicas: number;
  readonly readyReplicas: number;
  readonly ready: boolean;
};

const CONTROLLER_ORDER = ['source-controller', 'kustomize-controller', 'helm-controller', 'notification-controller', 'image-reflector-controller', 'image-automation-controller'];

/** The Flux controllers, in the order Flux lists them. */
export function controllersOf(records: readonly HostRecord[]): readonly ControllerRow[] {
  const rank = (name: string) => {
    const index = CONTROLLER_ORDER.indexOf(name);
    return index < 0 ? CONTROLLER_ORDER.length : index;
  };
  return records
    .map((record): ControllerRow => {
      const object = objectOf(record);
      const summary: Partial<ControllerSummary> = (object as { omniview?: Partial<ControllerSummary> }).omniview ?? {};
      return {
        key: record.key,
        name: object.metadata?.name ?? '',
        namespace: object.metadata?.namespace ?? '',
        version: summary.version ?? '',
        fluxVersion: summary.fluxVersion ?? '',
        replicas: summary.replicas ?? 0,
        readyReplicas: summary.readyReplicas ?? 0,
        ready: summary.ready ?? false,
      };
    })
    .sort((a, b) => rank(a.name) - rank(b.name) || a.name.localeCompare(b.name));
}
