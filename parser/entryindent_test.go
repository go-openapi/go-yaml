// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// TestAnEntrysPropertiesTakeANodeIndentedPastItsDash checks that properties ending a sequence entry's line take no
// node from the column of the '-'.
//
// As for a key, the node is a block node and needs s-indent(n+1). "- &a" over "1" was refused and "- !!int" over "1"
// read as [1]. The grammar, yaml/yaml-reference-parser and go.yaml.in/yaml/v3 refuse it; libfyaml reads it.
func TestAnEntrysPropertiesTakeANodeIndentedPastItsDash(t *testing.T) {
	t.Run("a node at the column of the '-' is refused", func(t *testing.T) {
		for _, src := range []string{"- !!int\n1\n", "- &1 !!int\n1\n", "- !!str # c\nx\n", "a:\n  - !!int\n  1\n"} {
			_, err := parser.ParseBytes([]byte(src))
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), "value is not indented past its '-'", "%q", src)
		}
	})

	t.Run("the properties name the empty node before the next entry", func(t *testing.T) {
		for _, src := range []string{
			"- !!str\n- x\n",
			"k:\n- !!str\nj: 1\n",
			"- !!str\n...\n",
			"- !!str\n 1\n",
			"- &a\n- *a\n",
			"- !!str # c\n  x\n",
		} {
			_, err := parser.ParseBytes([]byte(src))
			assert.NoErrorf(t, err, "%q", src)
		}
	})
}

// TestFixedATagBelowAnEmptyEntryOpensTheNextNode reads a tag or an anchor on the line after an empty entry, at or
// before the column of the '-', as the start of the node after the entry.
//
// "a:" over " -" over "!!str b: 1" is {a: [null], b: 1} with the key b tagged !!str, as the reference parser reads it. The parser refused it
// with "tag is not indented past its '-'": the tag stands outside the entry, which ends there, and the mapping
// around the entry reads it as its next key. The collection around the entry refuses what does not fit there:
// a tag past the root sequence is a second root node, and an anchor alone on its line is no key of the mapping.
func TestFixedATagBelowAnEmptyEntryOpensTheNextNode(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{"a:\n -\n!!str b: 1\n", map[string]any{"a": []any{nil}, "b": uint64(1)}},
		{"a:\n-\n!!str b: 1\n", map[string]any{"a": []any{nil}, "b": uint64(1)}},
		{"- a:\n   -\n  !!str b: 1\n", []any{map[string]any{"a": []any{nil}, "b": uint64(1)}}},
		{"a:\n -\n&x b: 1\n", map[string]any{"a": []any{nil}, "b": uint64(1)}},
	} {
		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}

	for _, tc := range []struct{ src, want string }{
		{"- a\n-\n!!str b\n", "a document holds one root node"},
		{"a:\n -\n&x\nb: 1\n", "a line at the column of a mapping must open an entry"},
	} {
		_, err := parser.ParseBytes([]byte(tc.src))
		require.Errorf(t, err, "%q", tc.src)
		assert.Containsf(t, err.Error(), tc.want, "%q", tc.src)
	}
}
