// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { configDefaults, defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

// This frontend is built to static assets and embedded into the SoundTap Go
// binary (see internal/web). In production SoundTap serves both this bundle and
// the whole /api/* surface (including the /api/tunein and /api/logo proxies)
// from the same origin, so no proxy rewriting is needed at runtime.
//
// For local `vite dev`, point every /api call at a running SoundTap instance: `make dev`
// sets SOUNDTAP_URL to its soundtapd -dev. The browser's Host header is kept (no
// changeOrigin): soundtapd refuses a write whose Origin names another host than the one it
// was reached under, and accepts localhost (internal/web/guard.go).
const SOUNDTAP_TARGET = process.env.SOUNDTAP_URL || 'http://localhost';
const webOutDir = process.env.SOUNDTAP_WEB_OUT_DIR || '../internal/web/dist';

// `--mode desktop` builds the desktop app (app/desktop, Tauri): the web page's drawing with
// the phone app's ways in, as a `.desktop.ts` beside a module gives them. It goes to the
// desktop app's own folder, never into the speaker's embed dir.
const VITE_EXTENSIONS = ['.mjs', '.js', '.mts', '.ts', '.jsx', '.tsx', '.json'];
const DESKTOP_EXTENSIONS = ['.desktop.ts', '.desktop.tsx', ...VITE_EXTENSIONS];

export default defineConfig(({ mode }) => ({
  plugins: [react()],
  base: './',
  // Shared React Native components draw on the web through react-native-web.
  resolve: {
    alias: { 'react-native': 'react-native-web' },
    ...(mode === 'desktop' ? { extensions: DESKTOP_EXTENSIONS } : {}),
  },
  define: {
    __DEV__: JSON.stringify(process.env.NODE_ENV !== 'production'),
    // react-native-web's Animated reads Node's `global` (requestAnimationFrame, performance);
    // a browser has only globalThis.
    global: 'globalThis',
  },
  build: {
    // Build straight into the Go embed dir (internal/web/dist) so `go build`
    // always bundles the latest UI.
    outDir: mode === 'desktop' ? '../desktop/dist' : webOutDir,
    emptyOutDir: true,
    assetsDir: 'assets',
    // React and react-native-web change only with a dependency bump: kept apart from the app's
    // own code, an app update leaves them in the browser's cache. scripts/bundle-budget.mjs
    // holds every chunk, and what the first page loads, to a size (npm run build).
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'react', test: /node_modules[\\/](?:react|react-dom|scheduler)[\\/]/u },
            {
              name: 'rnw',
              test: /node_modules[\\/](?:react-native-web|@react-native[\\/]normalize-colors|inline-style-prefixer|css-in-js-utils|hyphenate-style-name|styleq|postcss-value-parser|fbjs|memoize-one|nullthrows)[\\/]/u,
            },
            // What the first page and the pages after it share, in one script: a script for
            // every combination of pages compresses worse, and there are many.
            {
              name: 'shared',
              tags: ['$initial'],
              test: /src[\\/](?:ui|lib|hooks|components[\\/](?:atoms|molecules|organisms|templates))[\\/]/u,
            },
          ],
        },
      },
    },
  },
  server: {
    proxy: {
      '/api': { target: SOUNDTAP_TARGET, changeOrigin: false },
    },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: './src/test/setup.ts',
    // e2e/ runs in Playwright against the demo speaker (make test-e2e), not here.
    exclude: [...configDefaults.exclude, 'e2e/**'],
    environmentOptions: { jsdom: { url: 'http://localhost/' } },
    css: true,
    // The integration tests render the whole app; on a busy CI runner one can pass 15 s.
    testTimeout: 30000,
  },
}));
