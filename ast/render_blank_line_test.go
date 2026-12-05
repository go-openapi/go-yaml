// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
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
