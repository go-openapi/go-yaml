// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// TestFixedABlockScalarEndingOnALineOfSpacesHasNoBlankLineBelow checks the entry after a block scalar whose last line
// of content holds only spaces.
//
// "|2-" over "  x" over "   " has the value "x\n ": the third line is content. The scalar's token ended on the line
// above it, because its trailing run of blanks took that line in, and the Lookback counted the line as a gap the
// author left. The next entry got a blank line above it on every render.
func TestFixedABlockScalarEndingOnALineOfSpacesHasNoBlankLineBelow(t *testing.T) {
	for name, src := range map[string]string{
		"literal":                    "a: |2-\n  x\n   \nb: 1\n",
		"folded":                     "a: >-\n  x\n   \nb: 1\n",
		"folded, after a blank line": "a: >2-\n  x\n\n   \nb: 1\n",
		"content of spaces only":     "a: |2-\n   \nb: 1\n",
		"in a sequence":              "- |2-\n  x\n   \n- 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(src))
			require.NoError(t, err)
			assert.Equal(t, src, file.String())

			var next ast.Node
			switch body := file.Docs[0].Body.(type) {
			case *ast.MappingNode:
				next = body.Values[1].Key
			case *ast.SequenceNode:
				next = body.Values[1]
			}
			assert.False(t, next.GetToken().BlankLineAbove())
		})
	}

	// A blank line the author did leave is still one.
	file, err := parser.ParseBytes([]byte("a: |2-\n  x\n   \n\nb: 1\n"))
	require.NoError(t, err)
	assert.True(t, file.Docs[0].Body.(*ast.MappingNode).Values[1].Key.GetToken().BlankLineAbove())
}

// TestFixedNoBlankLineOpensARender checks a render whose first node has a blank line above it in the source.
//
// "# c" over a blank over "a: 1", read without comments, has a blank line above "a" and nothing written above it. The
// renderer wrote the blank line anyway, as "\na: 1", and that read back with nothing above "a" and rendered "a: 1".
// File, String and Render all start on the node now. A blank line after a "---" is kept.
func TestFixedNoBlankLineOpensARender(t *testing.T) {
	for name, tc := range map[string]struct{ src, want, body string }{
		"a mapping":                  {"# c\n\na: 1\n", "a: 1\n", "a: 1"},
		"a sequence":                 {"# c\n\n- a\n", "- a\n", "- a"},
		"after a document start":     {"---\n# c\n\na: 1\n", "---\n\na: 1\n", "a: 1"},
		"the second document stands": {"# c\n\na: 1\n---\n# d\n\nb: 2\n", "a: 1\n---\n\nb: 2\n", "a: 1"},
	} {
		t.Run(name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src))
			require.NoError(t, err)
			assert.Equal(t, tc.want, file.String())

			body := file.Docs[0].Body
			assert.Equal(t, tc.body, body.String())

			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer().Render(&out, body))
			assert.Equal(t, body.String(), out.String())
		})
	}
}

// TestFixedABlankLineUnderAHeadCommentIsKept pins correctness defect 237 in the renderer: a blank line inside a head
// comment, or between a head comment and its key or '-', was dropped. Only a blank above the whole comment was
// written, so "# c" over a blank over "b: 2" rendered as "# c" over "b: 2", and the comment read back as b's.
func TestFixedABlankLineUnderAHeadCommentIsKept(t *testing.T) {
	t.Parallel()

	for _, doc := range []string{
		"a: 1\n# c\n\nb: 2\n",
		"a: 1\n# c\n\n# d\nb: 2\n",
		"# top\n\nversion: 2\n",
		"# top\n\n# v\nversion: 2\n",
		"- x\n# c\n\n- a\n",
		"- x\n# c\n\n# d\n- a\n",
		"k:\n  # c\n\n  # d\n  a: 1\n",
	} {
		t.Run(doc, func(t *testing.T) {
			t.Parallel()

			file, err := parser.ParseBytes([]byte(doc), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, doc, file.String())
		})
	}
}
