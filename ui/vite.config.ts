import { omniviewBundleV1 } from '@omniviewdev/vite-plugin';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

// The page is one host-loaded entry, `assets/entry.js`, built by the host's helper (`omniviewBundleV1`): it refuses what the host would refuse, folds the CSS into the
// entry, compiles the extension descriptor if the plugin ever has one (`src/extension.ts`) and serves a plugin that a development server links.
// https://vitejs.dev/config/
export default defineConfig({
  cacheDir: process.env.OMNIVIEW_VITE_CACHE_DIRECTORY,
  plugins: [
    react({ babel: { plugins: [['babel-plugin-react-compiler', { target: '19' }]] } }),
    omniviewBundleV1({ pluginId: process.env.OMNIVIEW_PLUGIN_ID?.trim() || undefined }),
  ],
  server: {
    host: '127.0.0.1',
    cors: true,
    hmr: {
      protocol: 'ws',
      host: '127.0.0.1',
    },
  },
  build: {
    outDir: process.env.OMNIVIEW_BUILD_OUTPUT_DIRECTORY || 'dist',
    sourcemap: true,
  },
});
