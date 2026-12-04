# Playground front end

The doc site's playground: a Svelte 5 + Vite + CodeMirror app that runs Go files against go-yaml in the browser.
It drives `yamlplay.wasm`, built from [`hack/playground`](../../playground/README.md). Nothing goes to a server.

The app is adapted from go-openapi/codescan's `hack/doc-site/genspec-wasi`: the same worker, CSS tokens, split pane,
editor, toolbar and status bar, and the same Hugo packing.

```sh
npm install
npm run wasm      # builds hack/playground/cmd/yamlplay into public/yamlplay.wasm
npm run dev       # http://localhost:5175
npm test          # unit tests for src/lib
npm run check     # svelte-check
npm run dist      # wasm + build + copy into ../hugo/themes/goyaml-static/playground
```

`node_modules/`, `dist/` and `public/yamlplay.wasm` are generated and not committed.

## How a run works

1. `src/lib/store.svelte.ts` holds the file. An edit starts a run 0.7 s after the last keystroke.
2. `src/worker/run-worker.ts` compiles the `.wasm` once, with `compileStreaming`, and keeps the module.
3. Each run gets a fresh instance through `@bjorn3/browser_wasi_shim`: the file under a `/src` preopen, an empty
   in-memory `/tmp` for yamlplay's output capture, and `yamlplay /src/<name>` as its command line. Go and ixgo
   start in about 10 ms.
4. yamlplay writes one JSON object on stdout. The output pane draws each example, pass or fail, with got and want
   side by side on a failure; or `main`'s output; or the compile error, which also marks the gutter.

## The examples

`src/lib/examples.ts` reads the recipes under `docs/examples` at build time with `import.meta.glob`, drops their SPDX
header and `// snippet:` markers, and leaves out `selfdecode`, which calls a generic function ixgo cannot reach.

## Measured

2026-12-04, headless Chromium 159, localhost: the first run takes 0.5 s, compile included. Each of the 16 recipes
then runs in 117-181 ms, and all 54 of their examples pass. The `.wasm` is 26.5 MB, 5.6 MB gzipped; the app is
153 KB gzipped, recipes included.

## Embedding

The `playground` shortcode in `../hugo/layouts/shortcodes` links `assets/playground.js` and
`assets/playground.css` and mounts the app on `<div data-yamlplay data-wasm="...">`. The CSS tokens sit in
`@layer yp.tokens`, so a host page can override any `--yp-*` value. The control styles are unlayered, because the
Relearn theme's unlayered `button` rule would otherwise strip their padding.
