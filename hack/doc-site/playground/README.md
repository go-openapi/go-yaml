# Playground front end

The doc site's playground: a Svelte 5 + Vite + CodeMirror app that runs Go files against go-yaml in the browser.
It drives `yamlplay.wasm`, built from [`hack/playground`](../../playground/README.md). Nothing goes to a server.

The shared parts come from [`@go-openapi/playground`](https://github.com/go-openapi/playground): the worker's run
code, the run loop, the toolbar, editor, split pane, tabs, examples menu, status bar, styles and theme. This app keeps
what is go-yaml's own: the examples, the output pane and the YAML views (tokens, AST, JSON, colorized).

```sh
npm install
npm run wasm      # builds hack/playground/cmd/yamlplay into public/yamlplay.wasm
npm run dev       # http://localhost:5175
npm test          # unit tests for src/lib
npm run check     # svelte-check
npm run dist      # wasm + build + playground-pack into ../hugo/themes/goyaml-static/playground
```

`node_modules/`, `dist/` and `public/yamlplay.wasm` are generated and not committed.

## How a run works

1. `src/lib/store.svelte.ts` holds the file and a `WasiSession`. An edit starts a run 0.7 s after the last keystroke;
   an edit during a run starts one more run when it ends.
2. `src/worker/run-worker.ts` is a `serve()` handler. The library compiles the `.wasm` once per worker and keeps the
   module.
3. Each run gets a fresh instance: the file under a `/src` preopen, an empty in-memory `/tmp` for yamlplay's output
   capture, and `yamlplay /src/<name>` as its command line. Go and ixgo start in about 10 ms.
4. yamlplay writes one JSON object on stdout. The output pane draws each example, pass or fail, with got and want
   side by side on a failure; or `main`'s output; or the compile error, which also marks the gutter.

## The examples

`src/lib/examples.ts` reads the recipes under `docs/examples` at build time with `import.meta.glob`, drops their SPDX
header and `// snippet:` markers, and leaves out `selfdecode`, which calls a generic function ixgo cannot reach.

## Measured

2026-12-16, headless Chrome 152, the built site on localhost: the first run takes 0.7 s from navigation, fetch and
compile included. Each of the 110 entries of the Examples menu (recipes and tutorial) then runs in 94-150 ms, and all
151 of their examples pass. The `.wasm` is 27.1 MB, 5.6 MB gzipped; the app is 170 KB gzipped, recipes included.

## Embedding

The `playground` shortcode comes from the library's release: `../hugo/fetch-playground.sh` fetches it into
`../hugo/themes/playground-hugo` (not committed), checks its SHA-256, and `hugo.yaml` mounts it on `layouts/`. Run
the script once before `hugo server`. `params.playground` in `hugo.yaml` points it at `data-yamlplay`,
`yamlplay.wasm` and `themes/goyaml-static`. The app's styles sit in the `pg.*` cascade layers, so a host page can
override any `--pg-*` value.
