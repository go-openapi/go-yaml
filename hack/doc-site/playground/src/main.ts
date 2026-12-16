import '@go-openapi/playground/styles/tokens.css';
import '@go-openapi/playground/styles/base.css';
import { mountAll } from '@go-openapi/playground/svelte';
import App from './App.svelte';

// Mounts a playground into every element that asks for one. The page owns the element, its size and
// its place, and names the .wasm:
//
//   <div data-yamlplay data-wasm="/go-yaml/playground/yamlplay.wasm"></div>
//
// Without data-wasm, the app looks for yamlplay.wasm under the site base, beside index.html: the
// layout of `npm run dev`.
mountAll(App, { selector: '[data-yamlplay]' });
