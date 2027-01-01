// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package testscanner

import (
	"testing"

	"github.com/go-openapi/go-yaml/internal/testcorpus"
)

// WorkloadDoc is a workload document.
// Name is the name of its file.
//
// Benchmarks report that name and not an index, so a number quoted in a commit identifies the document measured.
type WorkloadDoc struct {
	Name string
	Text string
}

func (w WorkloadDoc) Bytes() []byte {
	return []byte(w.Text)
}

// WorkloadDocs returns the workload documents.
// They are large enough to hold constructs that handwritten cases miss.
//
// It calls [testcorpus.Docs], and converts each document to a string for the scanner's tests.
func WorkloadDocs(t testing.TB) []WorkloadDoc {
	t.Helper()

	docs := testcorpus.Docs(t, testcorpus.Dir())

	out := make([]WorkloadDoc, 0, len(docs))
	for _, d := range docs {
		out = append(out, WorkloadDoc{Name: d.Name, Text: d.Text()})
	}

	return out
}
