import { expect, test } from 'vitest';

import { formatBytes, isStatic, shortRevision, timeAgo } from './flux';

test('a revision is cut to twelve characters of its hash', () => {
  expect(shortRevision('main@sha1:0123456789abcdef0123')).toBe('main@sha1:0123456789ab');
  expect(shortRevision('v1.2.3')).toBe('v1.2.3');
  expect(shortRevision('0123456789abcdef')).toBe('0123456789ab');
});

test('an age is one unit', () => {
  const now = Date.parse('2026-01-01T12:00:00Z');
  expect(timeAgo('2026-01-01T11:59:30Z', now)).toBe('30s ago');
  expect(timeAgo('2026-01-01T11:00:00Z', now)).toBe('1h ago');
  expect(timeAgo('2025-12-30T12:00:00Z', now)).toBe('2d ago');
  expect(timeAgo(undefined, now)).toBe('');
});

test('sizes are in binary units', () => {
  expect(formatBytes(512)).toBe('512 B');
  expect(formatBytes(2048)).toBe('2.0 KiB');
  expect(formatBytes(undefined)).toBeUndefined();
});

test('only configuration objects with no conditions are static', () => {
  expect(isStatic({ kind: 'Alert' })).toBe(true);
  expect(isStatic({ kind: 'HelmRepository', spec: { type: 'oci' } })).toBe(true);
  expect(isStatic({ kind: 'HelmRepository', spec: { type: 'default' } })).toBe(false);
  expect(isStatic({ kind: 'Provider', status: { conditions: [{ type: 'Ready', status: 'True' }] } })).toBe(false);
});
