// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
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

// TestLayoutBlock renders parsed flow collections with LayoutBlock and requires every one with entries in block
// style, the comments kept, and the result to parse.
func TestLayoutBlock(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ src, want string }{
		"nested":                         {"a: {b: 1, c: [1, 2, {d: e}]}\n", "a:\n  b: 1\n  c:\n  - 1\n  - 2\n  - d: e\n"},
		"sequence entries":               {"- [a, b]\n- {x: 1}\n", "- - a\n  - b\n- x: 1\n"},
		"empty collections stay in flow": {"a: []\nb: {}\nc: [[], {}]\n", "a: []\nb: {}\nc:\n- []\n- {}\n"},
		"a flow pair":                    {"a: [b: c, d]\n", "a:\n- b: c\n- d\n"},
		"an explicit key in flow":        {"{? a: b}\n", "? a\n: b\n"},
		"a scalar over two lines": {
			"a: [\"x\n  y\", 'p q', plain\n  scalar]\n", "a:\n- \"x y\"\n- 'p q'\n- plain scalar\n",
		},
		"properties":                    {"a: &x {b: 1}\nc: *x\nd: !!map {e: [f]}\n", "a: &x\n  b: 1\nc: *x\nd: !!map\n  e:\n  - f\n"},
		"an implicit key stays in flow": {"[a, b]: {c: [d]}\n{[a]: 1}: 2\n", "[a, b]:\n  c:\n  - d\n{[a]: 1}: 2\n"},
		"an explicit key turns block":   {"? [a, b]\n: v\n", "? - a\n  - b\n: v\n"},
		"comments in source order": {
			"# head\na: [ # c4\n  x, # c5\n  y # c6\n  # foot\n  ] # c7\n",
			"# head\na: # c4\n# c7\n- x # c5\n- y # c6\n# foot\n",
		},
		"a comment after an opening brace": {"m: { # s\n  k: v # c\n  }\n", "m: # s\n  k: v # c\n"},
		"a comment after a closing bracket goes on the key line": {
			"a: [\n  x,\n  y\n  ] # c7\nb: [x] # c9\n", "a: # c7\n- x\n- y\nb: # c9\n- x\n",
		},
		"a comment after a closing brace goes on the dash line": {"- {\n  k: v\n  } # c8\n", "- # c8\n  k: v\n"},
		"a root collection keeps its comment above":             {"{a: 1, b: [x]} # c\n", "# c\na: 1\nb:\n- x\n"},
		"block stays block": {"a:\n  b: [1]\n  # c\n  d: 2\n", "a:\n  b:\n  - 1\n  # c\n  d: 2\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoError(t, err)

			got := ast.NewRenderer(ast.WithLayout(ast.LayoutBlock)).File(file)
			assert.Equal(t, tc.want, got)
			_, err = parser.ParseBytes([]byte(got))
			require.NoError(t, err)
		})
	}
}

// TestLayoutBlockRenders requires Render and RenderFile to write the block layout, as File and String do.
func TestLayoutBlockRenders(t *testing.T) {
	t.Parallel()

	file, err := parser.ParseBytes([]byte("{a: [1]}\n"))
	require.NoError(t, err)
	r := ast.NewRenderer(ast.WithLayout(ast.LayoutBlock))

	var whole bytes.Buffer
	require.NoError(t, r.RenderFile(&whole, file))
	assert.Equal(t, "a:\n- 1\n", whole.String())

	var node bytes.Buffer
	require.NoError(t, r.Render(&node, file.Docs[0].Body))
	assert.Equal(t, "a:\n- 1", node.String())
	assert.Equal(t, "a:\n- 1", r.String(file.Docs[0].Body))
}
