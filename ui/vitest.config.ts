import { createHash } from 'node:crypto';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

// Keep test transforms outside dependency trees owned by the workspace supervisor.
const testCacheDirectory =
  process.env.OMNIVIEW_TEST_CACHE_DIRECTORY ||
  join(tmpdir(), 'omniview-vitest', createHash('sha256').update(fileURLToPath(import.meta.url)).digest('hex').slice(0, 16));

// The linked host can resolve a different physical React than Testing Library's renderer.
const testRequire = createRequire(createRequire(import.meta.url).resolve('@testing-library/react'));
const renderRequire = createRequire(testRequire.resolve('react-dom/client'));

export default defineConfig({
  cacheDir: join(testCacheDirectory, 'vite'),
  resolve: {
    alias: {
      react: dirname(renderRequire.resolve('react/package.json')),
      'react-dom': dirname(testRequire.resolve('react-dom/package.json')),
    },
  },
  plugins: [
    react({
      exclude: [/\/node_modules\//, /\.(?:test|spec)\.[jt]sx?$/],
      babel: { plugins: [['babel-plugin-react-compiler', { target: '19' }]] },
    }),
  ],
  test: {
    fsModuleCachePath: join(testCacheDirectory, 'transforms'),
    globals: true,
    pool: 'vmForks',
    css: false,
    projects: [
      {
        extends: true,
        test: { name: 'node', environment: 'node', include: ['src/**/*.{test,spec}.ts'] },
      },
      {
        extends: true,
        test: {
          name: 'dom',
          environment: 'jsdom',
          include: ['src/**/*.{test,spec}.tsx'],
          setupFiles: ['./src/test-setup.ts'],
        },
      },
    ],
  },
});
