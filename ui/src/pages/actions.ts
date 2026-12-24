import type { IconName, MenuItem } from '@omniviewdev/kit';
import { jsonToValue, runAction, type ActionOutcome } from '@omniviewdev/runtime/ui/v2';

import type { FluxRow } from '../data/rows';

/** The actions the backend declares on the Flux types (`actionsOf` in `pkg/flux/actions.go`), with no parameters. */
export type FluxActionId = 'reconcile' | 'reconcile-with-source' | 'suspend' | 'resume';

type Offer = { readonly id: FluxActionId; readonly label: string; readonly icon: IconName; readonly past: string };

const OFFERS: readonly Offer[] = [
  { id: 'reconcile', label: 'Reconcile', icon: 'rotate-cw', past: 'Reconcile requested for' },
  { id: 'reconcile-with-source', label: 'Reconcile with source', icon: 'refresh', past: 'Reconcile with source requested for' },
  { id: 'suspend', label: 'Suspend', icon: 'pause', past: 'Suspended' },
  { id: 'resume', label: 'Resume', icon: 'play', past: 'Resumed' },
];

/**
 * What a row is offered, as the backend's descriptors say it: which actions the kind has, and the availability of each by `spec.suspend` (reconcile and reconcile with source need the object not suspended, suspend too,
 * resume needs it suspended). An action that exists for the kind and is not available now is offered with the reason.
 */
export function offersFor(row: FluxRow): ReadonlyArray<Offer & { readonly disabled: string | undefined }> {
  const { kind } = row;
  const suspended = row.object.spec?.suspend === true;
  const has: Record<FluxActionId, boolean> = {
    reconcile: kind.reconcilable,
    'reconcile-with-source': kind.withSource,
    suspend: kind.suspendable,
    resume: kind.suspendable,
  };
  return OFFERS.filter((offer) => has[offer.id]).map((offer) => ({
    ...offer,
    disabled: offer.id === 'resume' ? (suspended ? undefined : 'The object is not suspended.') : suspended ? 'The object is suspended.' : undefined,
  }));
}

/** What the page says of an action's outcome: nothing when the person said no, the host's sentence for a failure. */
export type ActionAnswer = { readonly tone: 'success' | 'error'; readonly text: string };

export function answerOf(offer: Pick<Offer, 'label' | 'past'>, row: Pick<FluxRow, 'name'>, outcome: ActionOutcome): ActionAnswer | undefined {
  switch (outcome.status) {
    case 'ok':
      return { tone: 'success', text: `${offer.past} ${row.name}.` };
    case 'error':
      return { tone: 'error', text: `${offer.label} failed for ${row.name}: ${outcome.message}` };
    default:
      return undefined;
  }
}

/** Runs an action of the page's own plugin on a row's object. The host asks the person when the action needs it; it answers an outcome and never rejects. */
export function runOnRow(plugin: string, row: FluxRow, id: FluxActionId): Promise<ActionOutcome> {
  return runAction({ pluginID: plugin, request: { route: row.record.route, reference: row.reference, action: id, input: jsonToValue({}) } });
}

/** The items of a row's menu. `done` is told what came of an action. */
export function menuItemsOf(plugin: string, row: FluxRow, done: (answer: ActionAnswer | undefined) => void, run: typeof runOnRow = runOnRow): readonly MenuItem[] {
  return offersFor(row).map(
    (offer): MenuItem => ({
      kind: 'action',
      id: offer.id,
      label: offer.label,
      icon: offer.icon,
      ...(offer.disabled === undefined ? {} : { disabled: offer.disabled }),
      onSelect: () => {
        void run(plugin, row, offer.id).then((outcome) => done(answerOf(offer, row, outcome)));
      },
    }),
  );
}
