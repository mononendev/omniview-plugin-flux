import type { StatusRole } from '@omniviewdev/kit';

/** The state words the backend writes into `omniview.state` of every Flux record. */
export type FluxState = 'ready' | 'failed' | 'stalled' | 'reconciling' | 'suspended' | 'unknown';

export const STATE_LABEL: Record<FluxState, string> = {
  ready: 'Ready',
  failed: 'Failed',
  stalled: 'Stalled',
  reconciling: 'Reconciling',
  suspended: 'Suspended',
  unknown: 'Unknown',
};

/** The kit's role of each state: its glyph and colour. The word beside it is the state's own. */
export const STATE_ROLE: Record<FluxState, StatusRole> = {
  ready: 'healthy',
  failed: 'error',
  stalled: 'error',
  reconciling: 'progress',
  suspended: 'attention',
  unknown: 'info',
};

/** Worst first, so what needs attention sits at the top. */
export const STATE_ORDER: readonly FluxState[] = ['failed', 'stalled', 'reconciling', 'unknown', 'suspended', 'ready'];

export type FluxCondition = {
  type: string;
  status: string;
  reason?: string;
  message?: string;
  lastTransitionTime?: string;
};

export type SourceRef = { kind: string; name: string; namespace: string };

/** What the backend adds to the body of every Flux record (`withOmniview` in `pkg/flux/kinds.go`). */
export type FluxSummary = {
  state: FluxState;
  ready: boolean | null;
  message: string;
  revision: string;
  source: SourceRef | null;
  suspended: boolean;
};

/** What the backend adds to the body of a Flux controller Deployment (`withControllerOmniview`). */
export type ControllerSummary = {
  state: 'ready' | 'failed';
  ready: boolean;
  replicas: number;
  readyReplicas: number;
  version: string;
  fluxVersion: string;
};

export type FluxObject = {
  apiVersion?: string;
  kind?: string;
  metadata?: {
    name?: string;
    namespace?: string;
    uid?: string;
    creationTimestamp?: string;
    labels?: Record<string, string>;
    annotations?: Record<string, string>;
  };
  spec?: Record<string, any>;
  status?: Record<string, any> & { conditions?: FluxCondition[] };
  omniview?: FluxSummary;
};

export const readyCondition = (obj: FluxObject): FluxCondition | undefined =>
  obj.status?.conditions?.find((c) => c.type === 'Ready');

/** Whether the object is one no controller reports status for (an Alert, a Provider, an OCI HelmRepository). */
export const isStatic = (obj: FluxObject): boolean =>
  !obj.status?.conditions?.length &&
  (obj.kind === 'Alert' || obj.kind === 'Provider' || (obj.kind === 'HelmRepository' && obj.spec?.type === 'oci'));

export const shortRevision = (rev: string): string => {
  const at = rev.lastIndexOf(':');
  const prefix = at >= 0 ? rev.slice(0, at + 1) : '';
  const hash = at >= 0 ? rev.slice(at + 1) : rev;
  return hash.length > 12 ? `${prefix}${hash.slice(0, 12)}` : rev;
};

export const formatBytes = (bytes?: number): string | undefined => {
  if (bytes === undefined) return undefined;
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
};

export const timeAgo = (iso?: string, now: number = Date.now()): string => {
  if (!iso) return '';
  const seconds = Math.max(0, Math.round((now - new Date(iso).getTime()) / 1000));
  if (seconds < 60) return `${seconds}s ago`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
};
