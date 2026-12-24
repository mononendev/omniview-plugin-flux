import { expect, test } from 'vitest';

import { emptyWords, PARTIAL_WORDS } from './overview';

test('the partial-load notice names what was not read', () => {
  expect(PARTIAL_WORDS(['HelmRelease', 'Bucket'])).toBe('Some Flux resources could not be loaded: HelmRelease, Bucket. Counts are partial.');
});

test('an empty or healthy cluster is said as the previous page said it', () => {
  expect(emptyWords(0, false)).toBe('No Flux resources found.');
  expect(emptyWords(0, true)).toBe('No readable Flux resources found.');
  expect(emptyWords(12, false)).toBe('All 12 Flux resources are ready.');
  expect(emptyWords(12, true)).toBe('All 12 readable Flux resources are ready.');
});
