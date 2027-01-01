// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner_test

import (
	"testing"

	"github.com/go-openapi/go-yaml/codec"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestATabInADoubleQuotedScalarLeavesTheNextLineWhereItIs covers a tab inside a double-quoted scalar with something
// written after it.
//
// The tab must move the cursor and the column once.
// A second step would carry the scan over the line break without counting the line,
// and put the x of "foo: \"a\tb\"" over "x: 1" on line 1.
func TestATabInADoubleQuotedScalarLeavesTheNextLineWhereItIs(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		value string
	}{
		{"tab-between-two-letters", "a\tb"},
		{"tab-then-a-space", "a\t "},
		{"tab-then-a-space-alone", "\t "},
		{"tab-between-spaces", "a \t b"},
		{"two-tabs", "\t\t"},
		{"tab-before-the-closing-quote", "a\t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			src := "foo: \"" + tc.value + "\"\nx: 1\n"

			var got map[string]any
			require.NoError(t, codec.Unmarshal([]byte(src), &got))
			assert.Equal(t, map[string]any{"foo": tc.value, "x": uint64(1)}, got)

			file, err := parser.ParseBytes([]byte(src))
			require.NoError(t, err)
			next := file.Docs[0].Body.(*ast.MappingNode).Values[1].Key.GetToken()
			assert.Equal(t, 2, int(next.Position.Line), "the key after the scalar stands on line 2")
			assert.Equal(t, 1, int(next.Position.Column), "the key after the scalar stands at column 1")
		})
	}
}

// TestATabAfterAFlowContinuationsIndentationSeparates covers a quoted scalar inside a flow collection that runs onto a
// line opening with a tab.
//
// s-flow-line-prefix(n) is the enclosing block's indentation and then any white space,
// so a tab past that indentation separates.
// Inside a flow collection, the column of the last '{' or ':' sets no indentation,
// so "{k: \"a\" over \"\tb\"}" is valid.
// checkContinuationIndent holds the line to the block's indentation, so it rejects "k: {j: \"a\" over \"\tb\"}".
// yaml/yaml-reference-parser and libfyaml agree on every document here.
func TestATabAfterAFlowContinuationsIndentationSeparates(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]any{
		"{k: \"a\n\tb\"}\n":      map[string]any{"k": "a b"},
		"{k: 'a\n\tb'}\n":        map[string]any{"k": "a b"},
		"{k: \"a\n\t b\"}\n":     map[string]any{"k": "a b"},
		"[{k: \"a\n\tb\"}]\n":    []any{map[string]any{"k": "a b"}},
		"k: {j: \"a\n \tb\"}\n":  map[string]any{"k": map[string]any{"j": "a b"}},
		"k:\n  {j: 'a\n \tb'}\n": map[string]any{"k": map[string]any{"j": "a b"}},
		"- [\"a\n \tb\"]\n":      []any{[]any{"a b"}},
	} {
		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &got), "%q", src)
		assert.Equalf(t, want, got, "%q", src)
	}

	for _, src := range []string{"k: {j: \"a\n\tb\"}\n", "k: {j: 'a\n\tb'}\n", "- [\"a\n\tb\"]\n"} {
		_, err := parser.ParseBytes([]byte(src))
		require.Errorf(t, err, "%q", src)
		assert.Containsf(t, err.Error(), "not indented past", "%q", src)
	}
}
