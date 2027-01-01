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

// TestRenderResolvesAnAliasFromTheTree renders an alias that is missing from the map given to WithAliasTargets.
//
// A caller that holds one node may not have the anchors of the whole file.
// The renderer then reads AliasNode.Target, which the parser fills.
// Without it, the alias would render as "*x", a reference that a custom UnmarshalYAML cannot look up.
func TestRenderResolvesAnAliasFromTheTree(t *testing.T) {
	f, err := parser.ParseBytes([]byte("anchored: &x\n  a: 1\nelsewhere: *x\n"))
	require.NoError(t, err)

	body, ok := f.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)
	require.Len(t, body.Values, 2)

	// An empty table, which is what a caller holding one node has.
	renderer := ast.NewRenderer(ast.WithAliasTargets(map[string]ast.Node{}))
	assert.Equal(t, "a: 1", renderer.String(body.Values[1].Value))

	// Without the option an alias still renders as it was written.
	assert.Equal(t, "*x", ast.NewRenderer().String(body.Values[1].Value))
}

// TestRenderStopsOnACycle renders an alias whose target holds that alias.
//
// The renderer expands the alias once and then writes the reference, because it is already rendering that name:
// "&x [ *x ]" gives "&x [[*x]]".
// The output differs from the source, as it does for any resolved alias.
func TestRenderStopsOnACycle(t *testing.T) {
	f, err := parser.ParseBytes([]byte("a: &x [ *x ]\n"))
	require.NoError(t, err)

	anchored := f.Docs[0].Body.(*ast.MappingNode).Values[0].Value

	renderer := ast.NewRenderer(ast.WithAliasTargets(map[string]ast.Node{}))
	assert.Equal(t, "&x [[*x]]", renderer.String(anchored))

	// Without the option, the alias stays an alias.
	assert.Equal(t, "&x [*x]", ast.NewRenderer().String(anchored))
}
