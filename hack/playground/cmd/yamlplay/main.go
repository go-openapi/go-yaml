// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Command yamlplay runs one Go file against go-yaml with the ixgo interpreter,
// and writes the result as one JSON object on standard output.
//
// It is the doc-site playground's back end, built for WebAssembly:
//
//	GOOS=wasip1 GOARCH=wasm go build -o yamlplay.wasm ./cmd/yamlplay
//	wasmtime run --dir /path/to/src::/src --dir /tmp::/tmp yamlplay.wasm /src/main.go
//
// A file with Example functions runs each one and checks its "// Output:"
// comment. A file in package main runs main. The program's output is
// captured through a file in os.TempDir, so the host must provide a writable
// /tmp. The exit status is 0 whenever the JSON was written, including when the
// file failed to compile or run: the JSON carries the error.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-openapi/playground/envelope"

	"github.com/go-openapi/go-yaml/hack/playground/run"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: yamlplay file.go")
		os.Exit(2)
	}

	path := os.Args[1]
	src, err := os.ReadFile(path) //nolint:gosec // the path is this command's only argument, and WASI confines it to the host's preopens
	if err != nil {
		os.Exit(envelope.Fail(os.Stderr, fmt.Errorf("yamlplay: %w", err)))
	}

	env := run.File(filepath.Base(path), src)

	if err := envelope.Write(os.Stdout, env); err != nil {
		os.Exit(envelope.Fail(os.Stderr, fmt.Errorf("yamlplay: %w", err)))
	}
}
