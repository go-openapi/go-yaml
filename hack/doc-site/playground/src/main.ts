import { mount } from 'svelte';
import './styles/tokens.css';
import './styles/base.css';
import App from './App.svelte';

// Mounts a playground into every element that asks for one. The page owns the element, its size and
// its place, and names the .wasm:
//
//   <div data-yamlplay data-wasm="/go-yaml/playground/yamlplay.wasm"></div>
//
// Without data-wasm, the app looks for yamlplay.wasm under the site base, beside index.html: the
// layout of `npm run dev`.
function artifactURL(host: HTMLElement): string | undefined {
  const named = host.dataset.wasm;

  return named ? new URL(named, location.href).href : undefined;
}

for (const host of document.querySelectorAll<HTMLElement>('[data-yamlplay]')) {
  mount(App, { target: host, props: { wasmUrl: artifactURL(host) } });
}
