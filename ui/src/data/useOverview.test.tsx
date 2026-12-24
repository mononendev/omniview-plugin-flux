import { renderHook } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

import type { RecordsRead } from './useRecords';

const failed = (message: string): RecordsRead => ({ served: true, records: [], state: { kind: 'failed', message, retry: vi.fn() }, complete: false, refreshing: false, refresh: async () => {} });
const ready = (name: string, type: string): RecordsRead => ({
  served: true,
  records: [{ key: name, addressKey: name, targetId: 't', route: { connection: 'c' }, record: { reference: { address: { provider: 'flux', authority: 'a', type, scope: [], id: `apps/${name}` } }, body: { metadata: { namespace: 'apps', name }, omniview: { state: 'ready' } } } }] as never,
  state: { kind: 'ready' },
  complete: true,
  refreshing: false,
  refresh: async () => {},
});

let reads: (type: string) => RecordsRead;
const types = new Set(['flux::v1::Kustomization', 'flux::v1::HelmRelease', 'flux::v1::GitRepository', 'flux::v1::OCIRepository', 'flux::v1::HelmRepository', 'flux::v1::HelmChart', 'flux::v1::Bucket', 'flux::v1::Controller']);
vi.mock('./connection', async (original) => ({
  ...(await original<typeof import('./connection')>()),
  useFluxConnection: () => ({ plugin: 'flux', connection: 'c', name: 'kind', status: 'ready', message: undefined, retry: vi.fn(), types }),
  useUnreadKinds: () => [],
}));
vi.mock('./useRecords', () => ({ useRecords: (_connection: unknown, type: string) => reads(type) }));

const { useOverview } = await import('./useOverview');

test('one kind that cannot be read does not take the page down: it is named, and the rest is drawn', () => {
  reads = (type) => (type === 'flux::v1::Bucket' ? failed('You may not list buckets.') : ready(type.split('::')[2]!.toLowerCase(), type));
  const { result } = renderHook(() => useOverview('flux', 'c'));
  expect(result.current.failure).toBeUndefined();
  expect(result.current.failures).toEqual([{ kind: 'Bucket', message: 'You may not list buckets.' }]);
  expect(result.current.rows).toHaveLength(6);
});

test('the page fails only when every served kind fails', () => {
  reads = () => failed('The cluster could not be read.');
  const { result } = renderHook(() => useOverview('flux', 'c'));
  expect(result.current.failure).toBe('The cluster could not be read.');
  expect(result.current.rows).toHaveLength(0);
});
