// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package testcorpus reads the workload documents that the tests and benchmarks of this repository run on.
//
// The documents are gzipped files in internal/analysis/workloads/testdata.
// The tests of token, parser, ast, internal/yamlpath and internal/scanner read them through this package.
//
// internal/analysis is a separate module with its own reader:
// it embeds the files with go:embed, and an embed pattern cannot leave the package directory.
package testcorpus

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// suffix is the extension of a workload document.
// gen writes them gzipped: a checkout carries about 860 KB for 11 MB of documents.
const suffix = ".yaml.gz"

// Doc is one workload document, with the name of the file it was read from.
//
// Benchmarks report that name and not an index, so a number quoted in a commit identifies its document.
type Doc struct {
	Name string
	Data []byte
}

// Text returns the document as a string.
func (d Doc) Text() string { return string(d.Data) }

// Dir returns the directory holding the workloads.
//
// It is computed from the compiled-in path of this file,
// so a caller does not count directories up to the repository root.
// To read a subdirectory, such as the stress documents, pass its path to [Docs].
func Dir() string {
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}

	return filepath.Join(filepath.Dir(self), "..", "analysis", "workloads", "testdata")
}

// Docs returns every workload document directly under dir.
// It skips t when the directory is unreadable or holds no document.
//
// The documents are large, so a checkout without them is not a failure.
func Docs(t testing.TB, dir string) []Doc {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("the workloads are not readable from here: %v", err)
	}

	var docs []Doc
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		docs = append(docs, Doc{
			Name: strings.TrimSuffix(e.Name(), suffix),
			Data: ReadGzipped(t, filepath.Join(dir, e.Name())),
		})
	}
	if len(docs) == 0 {
		t.Skipf("no documents under %s", dir)
	}

	return docs
}

// ReadGzipped returns the decompressed contents of path.
func ReadGzipped(t testing.TB, path string) []byte {
	t.Helper()

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()

	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip %s: %v", path, err)
	}
	b, err := io.ReadAll(z)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return b
}
