import type { ItemCommandV1, ItemWatchV1, OfferInput, OfferResult } from '@omniviewdev/runtime/ui/extensions/v2';

import type plugin from './extension.js';

type Offers = typeof plugin.offers;

export const open: ItemWatchV1<Offers['open']> = (_input, emit) => {
  emit({ text: 'Flux', icon: 'git-branch' });
};

/** A press on the item opens Flux's Overview of the cluster the status bar is in. */
export const openCommand: ItemCommandV1<Offers['open']> = async (input, context) => {
  if (input.connection === undefined || input.connection === '') {
    return { ok: false, reason: 'No cluster is open.' };
  }
  context.openPage('overview', {}, input.connection);
  return { ok: true };
};

export function cluster(_input: OfferInput<Offers['cluster']>): OfferResult<Offers['cluster']> {
  return { label: 'Flux', value: 'Installed' };
}
