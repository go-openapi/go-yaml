// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// blockValue parses "v:" over src and returns the block node v holds.
func blockValue(t *testing.T, src string) ast.Node {
	t.Helper()
	file, err := parser.ParseBytes([]byte("v:\n"+src), parser.WithComments())
	require.NoError(t, err)
	body, ok := file.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)

	return body.Values[0].Value
}

// valueJSON returns the JSON of the node "v:" over src holds.
func valueJSON(t *testing.T, src string) string {
	t.Helper()
	out, err := codec.ToJSON([]byte("v:\n" + src))
	require.NoError(t, err)

	return string(out[len(`{"v":`) : len(out)-1])
}

// A block node put into a flow collection by an edit is written so that it parses back to the same value: the
// renderer used to write its block text with the line breaks replaced by spaces.
func TestABlockNodeInAFlowCollectionKeepsItsValue(t *testing.T) {
	blocks := []struct{ name, src string }{
		{"one-entry mapping", "  a: 1\n"},
		{"mapping", "  a: 1\n  b: 2\n"},
		{"one-item sequence", "  - 1\n"},
		{"sequence", "  - 1\n  - 2\n"},
		{"nested", "  a:\n    - 1\n    - 2\n  b: {c: 3}\n"},
		{"sequence of mappings", "  - a: 1\n    b: 2\n  - c: 3\n"},
		{"literal", "  |\n    x\n    y\n"},
		{"folded", "  >\n    x\n    y\n"},
		{"commented", "  a: 1 # c\n  b: 2\n"},
		{"anchored", "  &x\n  a: 1\n  b: 2\n"},
		{"tagged", "  !!map\n  a: 1\n  b: 2\n"},
	}
	hosts := []struct {
		name, src string
		put       func(t *testing.T, body ast.Node, block ast.Node)
		want      func(value string) string
	}{
		{
			"flow sequence", "[0, 9]\n",
			func(t *testing.T, body, block ast.Node) {
				t.Helper()
				seq, ok := body.(*ast.SequenceNode)
				require.True(t, ok)
				require.NoError(t, seq.Replace(0, block))
			},
			func(v string) string { return "[" + v + ",9]" },
		},
		{
			"flow mapping", "{k: 0, j: 9}\n",
			func(t *testing.T, body, block ast.Node) {
				t.Helper()
				mapping, ok := body.(*ast.MappingNode)
				require.True(t, ok)
				mapping.Values[0].Value = block
			},
			func(v string) string { return `{"k":` + v + `,"j":9}` },
		},
		{
			"flow sequence in a block mapping", "x: [0]\n",
			func(t *testing.T, body, block ast.Node) {
				t.Helper()
				mapping, ok := body.(*ast.MappingNode)
				require.True(t, ok)
				seq, ok := mapping.Values[0].Value.(*ast.SequenceNode)
				require.True(t, ok)
				require.NoError(t, seq.Replace(0, block))
			},
			func(v string) string { return `{"x":[` + v + `]}` },
		},
	}

	for _, block := range blocks {
		for _, host := range hosts {
			t.Run(block.name+" in a "+host.name, func(t *testing.T) {
				file, err := parser.ParseBytes([]byte(host.src), parser.WithComments())
				require.NoError(t, err)
				host.put(t, file.Docs[0].Body, blockValue(t, block.src))

				rendered := file.String()
				got, err := codec.ToJSON([]byte(rendered))
				require.NoErrorf(t, err, "rendered\n%s", rendered)
				assert.JSONEqf(t, host.want(valueJSON(t, block.src)), string(got), "rendered\n%s", rendered)
			})
		}
	}
}

func TestABlockNodeInAFlowCollectionIsWrittenInFlow(t *testing.T) {
	for _, tc := range []struct{ name, block, want string }{
		{"a mapping", "  a: 1\n  b: 2\n", "[{a: 1, b: 2}, 9]\n"},
		{"a mapping of one entry stays a pair", "  a: 1\n", "[a: 1, 9]\n"},
		{"a pair's value", "  a:\n    - 1\n    - 2\n", "[a: [1, 2], 9]\n"},
		{"a sequence", "  - 1\n  - 2\n", "[[1, 2], 9]\n"},
		{"a literal is double-quoted", "  |\n    x\n    y\n", "[\"x\\ny\\n\", 9]\n"},
		{"a comment is dropped", "  a: 1 # c\n  b: 2\n", "[{a: 1, b: 2}, 9]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte("[0, 9]\n"), parser.WithComments())
			require.NoError(t, err)
			seq, ok := file.Docs[0].Body.(*ast.SequenceNode)
			require.True(t, ok)
			require.NoError(t, seq.Replace(0, blockValue(t, tc.block)))

			assert.Equal(t, tc.want, file.String())
		})
	}
}
