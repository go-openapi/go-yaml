# Playground back end

`yamlplay` runs one Go file against go-yaml with the [ixgo](https://github.com/goplus/ixgo) interpreter, and writes
the result as one JSON object on standard output. Built for `wasip1`, it is the back end of the doc site's playground.

This is its own module, so ixgo never enters go-yaml's dependencies.

```sh
export GOWORK=off
go test ./run/
GOOS=wasip1 GOARCH=wasm go build -ldflags=-s -o yamlplay.wasm ./cmd/yamlplay
wasmtime run --dir "$PWD/src::/src" --dir /tmp::/tmp yamlplay.wasm /src/example_test.go
```

## What a file may hold

- **Example functions.** Each runs in a fresh interpreter and is checked against its `// Output:` comment, as
  `go test` does. A file needs no `main`.
- **`func main` in package `main`.** It runs once, and its output comes back as `stdout`.

The file may import every exported go-yaml package, and the 23 standard-library packages listed in `stdlib/`. It
may not call generic go-yaml functions: `qexp` skips them, so `codec.CustomUnmarshaler`, `CustomMarshaler`,
`RegisterCustomMarshaler`, `RegisterCustomUnmarshaler`, `token.MeasureOrigin` and `token.TrailingBreaksIn` are
missing. The `selfdecode` recipe fails to load for that reason.

## Layout

| Path | Content |
|---|---|
| `exports/` | `qexp` output for go-yaml's 9 public packages; `go generate -tags tools ./...` rewrites it |
| `stdlib/` | the standard-library packages registered with ixgo |
| `run/` | parses the file, picks examples or main, runs them, draws its YAML documents and builds the JSON |
| `cmd/yamlplay/` | the command: reads the file named on its command line |

## The result

```json
{
  "mode": "examples",
  "error": {"message": "...", "line": 4, "col": 14},
  "examples": [{"name": "Example", "got": "...", "want": "...", "hasOutput": true, "passed": true, "ms": 2.2}],
  "stdout": "...",
  "documents": [{"name": "src", "line": 17, "from": 412, "tokens": [], "tree": {}, "json": "...", "spans": []}],
  "timings": [{"name": "load", "ms": 106.5}, {"name": "run", "ms": 7.8}],
  "runtime": {"sys": 15073280, "heapAlloc": 10455528, "totalAlloc": 13667184, "collections": 2}
}
```

`timings` and `runtime` come from `envelope.Base` of
[github.com/go-openapi/playground](https://github.com/go-openapi/playground): `load` covers parsing, type-checking
and building SSA, `run` covers running `main` or every example. The page's status bar shows both.

`error` holds the first problem that stopped the file: a syntax or type error with its position, a panic, or a
non-zero exit from `main`. An example that fails keeps its own `error`. The command exits 0 whenever it wrote the
JSON.

## YAML documents

Every top-level `const` or `var` set to a raw string literal is a YAML document. The host draws each one with
compiled go-yaml, not through ixgo, so the documents come back whenever the file parses, even with a type error:

- `tokens`: the tokens from `parser.WithTokens`, with their positions;
- `tree`: the nodes `parser.ParseBytes` builds, with their paths;
- `json`: `codec.ToJSON` of the stream's first document, or `jsonError`;
- `spans`: the class `transform/colorize` gives each stretch of source;
- `error`: the parse error, with the window `errors.FormatError` draws.

Offsets count UTF-16 code units, as JavaScript strings do, from the document's first character; `from` places the
document in the Go file. An interpreted string (`"a: 1\n"`) is not a document, because its escapes would break the
offsets.

## Temporary files

The output goes through a file in `os.TempDir`, because WebAssembly has no `os.Pipe`. The host must provide a
writable `/tmp`.

## Size and speed

Measured 2027-01-01, Go 1.27.5, ixgo v1.3.1 with its `stack` backend: `yamlplay.wasm` is 30.0 MB, 5.9 MB gzipped.
Under wasmtime, the `anchors` recipe loads (parse, type-check, SSA) in 107 ms and runs its four examples in 7 ms. Go
and ixgo start in about 10 ms per instance, so the browser runs each file in a fresh instance.
