import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { playgroundConfig } from '@go-openapi/playground/vite';

// The playground is an app embedded in a Hugo page: playgroundConfig builds it with a relative base
// and fixed names for the entry pair (assets/playground.js and assets/playground.css), which the
// shortcode links. yamlplay.wasm lives in public/, not in the bundle.
export default defineConfig(playgroundConfig({
  port: 5175,
  // src/lib/examples.ts reads the recipes from docs/examples, at the repository root.
  fsAllow: ['../../..'],
  plugins: [svelte()],
}));
