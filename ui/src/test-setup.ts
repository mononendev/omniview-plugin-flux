import { webcrypto } from 'node:crypto';

import * as matchers from '@testing-library/jest-dom/matchers';
import { cleanup } from '@testing-library/react';
import { afterEach, expect, vi } from 'vitest';

// Register on the same Vitest instance as the tests, including peer-scoped installs.
expect.extend(matchers);

afterEach(cleanup);

// JSDOM has no `crypto.subtle`, which the filter evidence digests the identity of a read with in a browser.
vi.stubGlobal('crypto', webcrypto);

// matchMedia is not implemented by JSDOM.
Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  }),
});
