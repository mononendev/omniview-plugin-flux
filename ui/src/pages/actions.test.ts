import type { HostRecord } from '@omniviewdev/runtime/ui/v2';
import { expect, test, vi } from 'vitest';

import { rowOf } from '../data/rows';
import { kindByName } from '../kinds';
import { answerOf, menuItemsOf, offersFor } from './actions';

const row = (kind: string, spec: Record<string, unknown> = {}) =>
  rowOf(kindByName(kind)!, {
    key: 'k',
    addressKey: 'k',
    targetId: 't',
    route: { connection: 'c' },
    record: { reference: { address: { provider: 'flux', authority: 'a', type: `flux::v1::${kind}`, scope: [], id: 'apps/web' } }, body: { metadata: { namespace: 'apps', name: 'web' }, spec } },
  } as unknown as HostRecord);

const summary = (kind: string, spec?: Record<string, unknown>) => offersFor(row(kind, spec)).map((offer) => `${offer.id}${offer.disabled === undefined ? '' : ' (off)'}`);

// What a row is offered is what the backend's descriptors say (`actionsOf`, pkg/flux/actions.go).
test('a Kustomization is offered all four, by whether it is suspended', () => {
  expect(summary('Kustomization')).toEqual(['reconcile', 'reconcile-with-source', 'suspend', 'resume (off)']);
  expect(summary('Kustomization', { suspend: true })).toEqual(['reconcile (off)', 'reconcile-with-source (off)', 'suspend (off)', 'resume']);
});

test('a kind with no source has no reconcile with source', () => {
  expect(summary('GitRepository')).toEqual(['reconcile', 'suspend', 'resume (off)']);
});

test('an ImagePolicy cannot be suspended and an Alert has no action', () => {
  expect(summary('ImagePolicy')).toEqual(['reconcile']);
  expect(summary('Alert')).toEqual([]);
});

test('an unavailable action says why', () => {
  const resume = offersFor(row('Kustomization')).find((offer) => offer.id === 'resume');
  expect(resume?.disabled).toBe('The object is not suspended.');
  const reconcile = offersFor(row('Kustomization', { suspend: true })).find((offer) => offer.id === 'reconcile');
  expect(reconcile?.disabled).toBe('The object is suspended.');
});

test('choosing an item runs the action on the row and tells what came of it', async () => {
  const run = vi.fn().mockResolvedValue({ status: 'error', code: 'FORBIDDEN', message: 'This kubeconfig context may not do that on the cluster.' });
  const done = vi.fn();
  const target = row('Kustomization');
  const items = menuItemsOf('flux', target, done, run);
  const suspend = items.find((item) => item.id === 'suspend');
  expect(suspend?.kind === 'action' && suspend.disabled).toBeFalsy();
  if (suspend?.kind !== 'action') throw new Error('not an action');
  suspend.onSelect();
  await vi.waitFor(() => expect(done).toHaveBeenCalled());
  expect(run).toHaveBeenCalledWith('flux', target, 'suspend');
  expect(done).toHaveBeenCalledWith({ tone: 'error', text: 'Suspend failed for web: This kubeconfig context may not do that on the cluster.' });
});

test('a success is told, a declined confirmation is not', () => {
  const offer = { label: 'Reconcile', past: 'Reconcile requested for' };
  expect(answerOf(offer, { name: 'web' }, { status: 'ok', value: { kind: 'null' } } as never)).toEqual({ tone: 'success', text: 'Reconcile requested for web.' });
  expect(answerOf(offer, { name: 'web' }, { status: 'denied' })).toBeUndefined();
});
