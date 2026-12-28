import { expect, test } from 'vitest';

import { emptyWords, NO_CONTROLLERS_WORDS, partialWords } from './overview';

test('the partial-load notice names each failed kind with its cause, and each unread kind', () => {
  expect(partialWords([{ kind: 'Bucket', message: 'You may not list buckets.' }], ['HelmRelease'])).toBe(
    'Some Flux resources could not be loaded: Bucket: You may not list buckets.; HelmRelease: the cluster did not answer. Counts are partial.',
  );
  expect(partialWords([{ kind: 'Bucket', message: 'denied' }], ['Bucket'])).toBe('Some Flux resources could not be loaded: Bucket: denied. Counts are partial.');
  expect(partialWords([], [])).toBeUndefined();
});

test('an empty or healthy cluster is said as the previous page said it', () => {
  expect(emptyWords(0, false)).toBe('No Flux resources found.');
  expect(emptyWords(0, true)).toBe('No readable Flux resources found.');
  expect(emptyWords(12, false)).toBe('All 12 Flux resources are ready.');
  expect(emptyWords(12, true)).toBe('All 12 readable Flux resources are ready.');
});

test('the controllers warning says where the backend looked and promises nothing about reconciling', () => {
  expect(NO_CONTROLLERS_WORDS).toBe('No Flux controllers were found in the flux-system namespace.');
});
