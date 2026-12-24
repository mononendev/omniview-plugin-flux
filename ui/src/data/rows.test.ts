import type { HostRecord } from '@omniviewdev/runtime/ui/v2';
import { expect, test } from 'vitest';

import { kindByName } from '../kinds';
import { byAttention, controllersOf, countStates, rowOf } from './rows';

function record(id: string, body: unknown): HostRecord {
  return { key: id, addressKey: id, targetId: 't', route: { connection: 'c' }, record: { reference: { address: { provider: 'flux', authority: 'a', type: 'flux::v1::Kustomization', scope: [], id } }, body } } as unknown as HostRecord;
}

const kustomization = kindByName('Kustomization')!;
const body = (state: string, extra: Record<string, unknown> = {}) => ({
  metadata: { namespace: 'apps', name: 'web', creationTimestamp: '2026-01-01T00:00:00Z' },
  status: { conditions: [{ type: 'Ready', status: 'False', lastTransitionTime: '2026-01-02T00:00:00Z', message: 'build failed' }] },
  omniview: { state, ready: false, message: 'build failed', revision: 'main@sha1:abc', source: null, suspended: false },
  ...extra,
});

test('a row says what the backend wrote of the object', () => {
  const row = rowOf(kustomization, record('apps/web', body('failed')));
  expect(row).toMatchObject({ id: 'apps/web', namespace: 'apps', name: 'web', state: 'failed', ready: false, message: 'build failed', revision: 'main@sha1:abc', since: '2026-01-02T00:00:00Z' });
  expect(row.createdAt).toBe(Date.parse('2026-01-01T00:00:00Z'));
});

test('a body with no summary is unknown, not ready', () => {
  expect(rowOf(kustomization, record('apps/web', { metadata: { namespace: 'apps', name: 'web' } })).state).toBe('unknown');
  expect(rowOf(kustomization, record('apps/web', { omniview: { state: 'bogus' } })).state).toBe('unknown');
  expect(rowOf(kustomization, record('apps/web', 'not an object')).state).toBe('unknown');
});

test('worst state sorts first, then kind, namespace and name', () => {
  const rows = [
    rowOf(kustomization, record('a/ready', body('ready', { metadata: { namespace: 'a', name: 'ready' } }))),
    rowOf(kustomization, record('a/suspended', body('suspended', { metadata: { namespace: 'a', name: 'suspended' } }))),
    rowOf(kustomization, record('b/failed', body('failed', { metadata: { namespace: 'b', name: 'failed' } }))),
    rowOf(kustomization, record('a/failed', body('failed', { metadata: { namespace: 'a', name: 'failed' } }))),
    rowOf(kustomization, record('a/stalled', body('stalled', { metadata: { namespace: 'a', name: 'stalled' } }))),
  ].sort(byAttention);
  expect(rows.map((row) => row.id)).toEqual(['a/failed', 'b/failed', 'a/stalled', 'a/suspended', 'a/ready']);
});

test('counts put stalled with failing and unknown with reconciling', () => {
  const rows = ['ready', 'ready', 'failed', 'stalled', 'reconciling', 'unknown', 'suspended'].map((state, i) => rowOf(kustomization, record(`a/${i}`, body(state))));
  expect(countStates(rows)).toEqual({ total: 7, ready: 2, failing: 2, pending: 2, suspended: 1 });
});

test('controllers come in the order Flux lists them, with the version of their image', () => {
  const controller = (name: string, ready: boolean) =>
    record(`flux-system/${name}`, { metadata: { namespace: 'flux-system', name }, omniview: { state: ready ? 'ready' : 'failed', ready, replicas: 1, readyReplicas: ready ? 1 : 0, version: 'v1.4.1', fluxVersion: 'v2.4.0' } });
  const rows = controllersOf([controller('helm-controller', true), controller('source-controller', false), controller('extra', true)]);
  expect(rows.map((row) => row.name)).toEqual(['source-controller', 'helm-controller', 'extra']);
  expect(rows[0]).toMatchObject({ ready: false, readyReplicas: 0, replicas: 1, version: 'v1.4.1', fluxVersion: 'v2.4.0' });
});
