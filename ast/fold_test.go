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

func foldAll(t *testing.T, file *ast.File) error {
	t.Helper()
	for _, doc := range file.Docs {
		if err := ast.FoldMerges(doc); err != nil {
			return err
		}
	}

	return nil
}

func TestFoldMergesBringsInTheMergedEntries(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{
			"own keys first",
			"base: &b {a: 1, b: 2}\nx:\n  b: 9\n  <<: *b\n  c: 3\n",
			"base: &b {a: 1, b: 2}\nx:\n  b: 9\n  c: 3\n  a: 1\n",
		},
		{
			"earlier source wins",
			"x:\n  !!merge <<: [{a: 1}, {a: 2, b: 2}]\n  c: 3\n",
			"x:\n  c: 3\n  a: 1\n  b: 2\n",
		},
		{
			"a source's own merge",
			"a: &a {k: 1}\nb: &b {<<: *a, l: 2}\nc:\n  <<: *b\n",
			"a: &a {k: 1}\nb: &b {l: 2, k: 1}\nc:\n  l: 2\n  k: 1\n",
		},
		{
			"flow mapping",
			"a: &a {k: 1}\nb: {<<: *a, l: 2}\n",
			"a: &a {k: 1}\nb: {l: 2, k: 1}\n",
		},
		{
			"block source into a flow mapping",
			"b: &b\n  k: 1\n  l:\n    - 1\n    - 2\nc: [{<<: *b}]\n",
			"b: &b\n  k: 1\n  l:\n  - 1\n  - 2\nc: [{k: 1, l: [1, 2]}]\n",
		},
		{
			"an anchor on the source, named later",
			"x:\n  <<: &m\n    a: 1\n  b: 2\ny: *m\n",
			"x:\n  b: 2\n  a: 1\ny:\n  a: 1\n",
		},
		{
			"bare << without the option",
			"<<: {a: 1}\nb: 2\n",
			"<<: {a: 1}\nb: 2\n",
		},
		{
			"no merge",
			"a: 1 # c\nb: 2\n",
			"a: 1 # c\nb: 2\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []parser.Option{parser.WithComments()}
			if tc.name != "bare << without the option" {
				opts = append(opts, parser.WithMergeKeys())
			}
			file, err := parser.ParseBytes([]byte(tc.doc), opts...)
			require.NoError(t, err)
			require.NoError(t, foldAll(t, file))

			assert.Equal(t, tc.want, file.String())
		})
	}
}

func TestFoldMergesLeavesTheSourceComments(t *testing.T) {
	const doc = "base: &b\n  # about a\n  a: 1 # one\nx: # own\n  <<: *b\n"
	file, err := parser.ParseBytes([]byte(doc), parser.WithComments(), parser.WithMergeKeys())
	require.NoError(t, err)
	require.NoError(t, foldAll(t, file))

	assert.Equal(t, "base: &b\n  # about a\n  a: 1 # one\nx: # own\n  a: 1\n", file.String())
}

func TestFoldMergesCopiesEachMergedEntry(t *testing.T) {
	file, err := parser.ParseBytes([]byte("a: &a {k: 1}\nb:\n  <<: *a\n"), parser.WithMergeKeys())
	require.NoError(t, err)
	require.NoError(t, foldAll(t, file))

	body, ok := file.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)
	a, ok := ast.Unwrap(body.Values[0].Value).(*ast.MappingNode)
	require.True(t, ok)
	b, ok := body.Values[1].Value.(*ast.MappingNode)
	require.True(t, ok)
	require.Len(t, b.Values, 1)
	assert.NotSame(t, a.Values[0], b.Values[0])
}

func TestFoldMergesRejectsAMergeIntoItself(t *testing.T) {
	file, err := parser.ParseBytes([]byte("a: &a\n  b: 1\n  !!merge <<: *a\n"))
	require.NoError(t, err)

	require.ErrorIs(t, foldAll(t, file), ast.ErrAliasCycle)
}
