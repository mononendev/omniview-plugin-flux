import { expect, test, vi } from 'vitest';

import { cluster, open, openCommand } from './features.js';

test('the cluster overview says Flux is installed', () => {
  expect(cluster({} as never)).toEqual({ label: 'Flux', value: 'Installed' });
});

test('the status bar item says Flux', () => {
  const emit = vi.fn();
  open({ connection: 'c' } as never, emit);
  expect(emit).toHaveBeenCalledWith({ text: 'Flux', icon: 'git-branch' });
});

test('a press opens the Overview in the cluster that is open', async () => {
  const openPage = vi.fn();
  const result = await openCommand({ connection: 'kind-1a2b3c4d5e' } as never, { openPage } as never);
  expect(result).toEqual({ ok: true });
  expect(openPage).toHaveBeenCalledWith('overview', {}, 'kind-1a2b3c4d5e');
});

test('a press with no cluster says so and opens nothing', async () => {
  const openPage = vi.fn();
  expect(await openCommand({} as never, { openPage } as never)).toEqual({ ok: false, reason: 'No cluster is open.' });
  expect(openPage).not.toHaveBeenCalled();
});
