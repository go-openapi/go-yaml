---
name: playground
description: Maintain the documentation site's playground (yamlplay, ixgo exports, Svelte front end). Use when changing the exported API, docs/examples, hack/playground or hack/doc-site/playground, or when bumping ixgo or go-openapi/playground.
---

# Playground

The playground runs Go files against go-yaml in the browser: https://go-openapi.github.io/go-yaml/playground/.

| Part | Path |
|------|------|
| Back end: `yamlplay`, a Go module that interprets a file with ixgo, built to WebAssembly | `hack/playground/` |
| Front end: Svelte and CodeMirror app that drives `yamlplay.wasm` | `hack/doc-site/playground/` |
| Page and its list of limits | `docs/doc-site/playground.md` |
| Shortcode, fetched at build time and not committed | `hack/doc-site/hugo/fetch-playground.sh` |
| Examples offered in the menu | `docs/examples/` |

The code shared with other go-openapi playgrounds lives in `github.com/go-openapi/playground`. Change it there.

Read `hack/playground/README.md` for the JSON that `yamlplay` writes, and `hack/doc-site/playground/README.md` for
how the front end runs a file.

## After a change to the exported API

ixgo only sees the symbols listed in `hack/playground/exports/`. Regenerate them when you add, rename or remove an
exported symbol, or a snippet that uses it fails to compile in the playground:

```sh
cd hack/playground
export GOWORK=off
go generate -tags tools ./...
go fix ./exports/...
golangci-lint fmt ./exports/...
go test ./run/
```

`go generate` alone rewrites every file: `go fix` and `golangci-lint fmt` put them back in the committed form.

For a new public package, add its path to the `go:generate` line of `tools.go`, and import its exports in
`hack/playground/run/run.go`.

`qexp` skips generic functions. List a new one in `tools.go`, `hack/playground/README.md` and
`docs/doc-site/playground.md`.

## After a change to a recipe or the tutorial

The front end reads `docs/examples` at build time. `TestEveryRecipeRuns`, in `hack/playground/run`, runs every recipe
under ixgo, and `examples.test.ts` in the front end counts the menu entries. Run both, and update the
counts when you add a recipe or a tutorial section.

A recipe that ixgo cannot run goes in three lists:

- `hack/playground/run/run_test.go`, with the missing symbol;
- `unsupported` in `hack/doc-site/playground/src/lib/examples.ts`;
- `params.playground.unsupported` in `hack/doc-site/hugo/hugo.yaml`.

A recipe that imports another standard-library package needs it in `hack/playground/stdlib/stdlib.go` and in
`docs/doc-site/playground.md`. Each package makes the `.wasm` larger.

## Front end

```sh
cd hack/doc-site/playground
npm ci
npm run check     # svelte-check
npm test          # unit tests
npm run wasm      # build yamlplay.wasm, needed by "npm run dev"
npm run dev       # http://localhost:5175
npm run dist      # build everything and copy it into the Hugo static tree
```

To see it in the site, run `npm run dist` and `hack/doc-site/hugo/fetch-playground.sh`, then start the site
(see the `doc-site` skill). Without the files from `dist`, the page shows a "not built" notice.

## Bumping versions

- **`@go-openapi/playground`**: change `package.json` and its lock file, and `version` and `sha256` in
  `fetch-playground.sh`, together. Take the hash from the release's `.sha256` file.
- **`github.com/go-openapi/playground`** (Go) and **`ixgo`**: change `hack/playground/go.mod`. After an ixgo bump,
  regenerate the exports and run `go test ./run/` as above, then build the `.wasm`. `run/run.go` imports the ixgo
  backend that runs the snippets.

## CI

- `go-test.yml` runs the tests of `hack/playground`, like those of every other module.
- `front-end-test.yml` runs `check`, `test` and `build` on the front end.
- `update-doc.yml` runs `go test ./run/` and `npm run dist`, then builds the site. No test opens the page in a
  browser: check it by hand after a change to the front end or to the JSON.
