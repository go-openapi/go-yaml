// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/parser"
)

// TestADirectiveNeedsTheDocumentAboveItEnded holds the rule of l-yaml-stream (section 9.2): once a "---" opens a
// document, a directive may stand only after the "..." that ends it. The reference parser gives the same verdicts.
func TestADirectiveNeedsTheDocumentAboveItEnded(t *testing.T) {
	const message = "a '...' line must end the document above a directive"

	for _, tc := range []struct{ name, src, at string }{
		{name: "under a bare marker", src: "---\n%YAML 1.2\n---\na\n", at: "[2:1]"},
		{name: "a TAG under a prelude", src: "%YAML 1.2\n---\n%TAG ! x\n---\na\n", at: "[3:1]"},
		{name: "a reserved directive", src: "---\n%FOO\n---\na\n", at: "[2:1]"},
		{name: "under a marker with a comment", src: "--- # c\n%YAML 1.2\n---\na\n", at: "[2:1]"},
		{name: "under a comment line", src: "---\n# c\n\n%YAML 1.2\n---\na\n", at: "[4:1]"},
		{name: "under an anchor on nothing", src: "--- &a\n%YAML 1.2\n---\nb\n", at: "[2:1]"},
		{name: "under a second marker", src: "---\n---\n%YAML 1.2\n---\na\n", at: "[3:1]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, opts := range [][]parser.Option{nil, {parser.WithComments()}} {
				_, err := parser.ParseBytes([]byte(tc.src), opts...)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.at+" "+message)
			}
		})
	}

	for _, tc := range []struct {
		name, src string
		docs      int
	}{
		{name: "after an ended empty document", src: "---\n...\n%YAML 1.2\n---\na\n", docs: 3},
		{name: "after an ended document", src: "--- a\n...\n# c\n%YAML 1.2\n---\nb\n", docs: 3},
		{name: "two directives", src: "%YAML 1.2\n%TAG ! x\n---\na\n", docs: 3},
		{name: "a percent sign in a plain scalar", src: "--- a\n%YAML 1.2\n---\nb\n", docs: 2},
		{name: "a percent sign in a block scalar", src: "--- |\n%YAML 1.2\n---\nb\n", docs: 2},
		{name: "documents with no end marker", src: "--- a\n---\n--- b\n", docs: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src))
			require.NoError(t, err)
			assert.Len(t, file.Docs, tc.docs)
		})
	}
}
