import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// The playground is an app embedded in a Hugo page, so it builds with a relative base.
//
// yamlplay.wasm lives in public/, not in the bundle: Vite has nothing to do to it, and Hugo serves it
// from static/ beside the app.
export default defineConfig({
  base: './',
  plugins: [svelte()],
  server: {
    port: 5175,
    open: false,
    // src/lib/examples.ts reads the recipes from docs/examples, at the repository root.
    fs: { allow: ['../../..'] },
  },
  build: {
    target: 'es2022',
    assetsDir: 'assets',
    rollupOptions: {
      output: {
        // Fixed names for the entry pair, so the Hugo shortcode can write a <script> and a <link>
        // without reading a manifest. The worker chunk keeps its hash.
        entryFileNames: 'assets/playground.js',
        assetFileNames: (info) =>
          info.names?.includes('index.css') ? 'assets/playground.css' : 'assets/[name]-[hash][extname]',
      },
    },
  },
  worker: { format: 'es' },
});
