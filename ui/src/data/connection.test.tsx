import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';

const readiness = { phase: 'disconnected' as string, message: undefined as string | undefined, connection: { name: 'kind-1' }, connect: vi.fn(), retry: vi.fn() };
vi.mock('@omniviewdev/runtime/ui/v2', () => ({
  useConnectionReadiness: () => ({ ...readiness }),
  useResourceTypes: () => ({ resourceTypes: { data: [{ type: 'flux::v1::Kustomization' }], error: null, refetch: vi.fn() } }),
  useConnectionMetadata: () => ({ snapshot: undefined }),
}));

const { useFluxConnection } = await import('./connection');

beforeEach(() => {
  readiness.phase = 'disconnected';
  readiness.connect = vi.fn().mockResolvedValue(undefined);
  readiness.retry = vi.fn();
});

test('a page that finds its connection stopped starts it once, and then says it is not connected', async () => {
  const { result, rerender } = renderHook(() => useFluxConnection('flux', 'kind-1'));
  await waitFor(() => expect(readiness.connect).toHaveBeenCalledTimes(1));
  // The host connects, and the person disconnects it again: the page does not start it a second time.
  readiness.phase = 'connected';
  rerender();
  expect(result.current.status).toBe('ready');
  readiness.phase = 'disconnected';
  rerender();
  await waitFor(() => expect(result.current).toMatchObject({ status: 'failed', message: 'The connection is not connected.' }));
  expect(readiness.connect).toHaveBeenCalledTimes(1);
});

test('Retry connects', async () => {
  const { result } = renderHook(() => useFluxConnection('flux', 'kind-1'));
  await waitFor(() => expect(result.current.status).toBe('failed'));
  act(() => result.current.retry());
  expect(readiness.connect).toHaveBeenCalledTimes(2);
});

test('while the host answers the first start the page waits', async () => {
  let release: () => void = () => {};
  readiness.connect = vi.fn(() => new Promise<void>((resolve) => { release = resolve; }));
  const { result } = renderHook(() => useFluxConnection('flux', 'kind-1'));
  await waitFor(() => expect(readiness.connect).toHaveBeenCalled());
  expect(result.current.status).toBe('loading');
  await act(async () => release());
});
