// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

func sorted(t *testing.T, doc string, opts ...parser.Option) string {
	t.Helper()
	file, err := parser.ParseBytes([]byte(doc), append(opts, parser.WithComments())...)
	require.NoError(t, err)
	for _, d := range file.Docs {
		ast.SortKeys(d)
	}

	return file.String()
}

func TestSortKeysOrdersEveryMapping(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{"block", "c: 3\nb: 2\na: 1\n", "a: 1\nb: 2\nc: 3\n"},
		{"flow", "{c: 3, a: 1}\n", "{a: 1, c: 3}\n"},
		{
			"nested",
			"z:\n  y: 1\n  x: [{q: 1, p: 2}]\na: 0\n",
			"a: 0\nz:\n  x: [{p: 2, q: 1}]\n  y: 1\n",
		},
		{"in a sequence", "- b: 1\n  a: 2\n- d: 1\n  c: 2\n", "- a: 2\n  b: 1\n- c: 2\n  d: 1\n"},
		{"a sequence keeps its order", "s: [3, 1, 2]\n", "s: [3, 1, 2]\n"},
		{"by key name, as strings", "10: a\n9: b\n!!float 1: c\n\"1\": d\n", "\"1\": d\n!!float 1: c\n10: a\n9: b\n"},
		{"merge key", "b: 1\n<<: {z: 1}\na: 2\n", "<<: {z: 1}\na: 2\nb: 1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sorted(t, tc.doc))
		})
	}
}

func TestSortKeysIsStable(t *testing.T) {
	got := sorted(t, "b: 1\na: first\nc: 2\na: second\n", parser.WithAllowDuplicateMapKey())

	assert.Equal(t, "a: first\na: second\nb: 1\nc: 2\n", got)
}

func TestSortKeysMovesCommentsWithTheirEntry(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{
			"head and line comments travel, the foot stays last",
			"# head c\nc: 3 # line c\n# head b\nb: 2\n# head a\na: 1\n# foot\n",
			"# head a\na: 1\n# head b\nb: 2\n# head c\nc: 3 # line c\n# foot\n",
		},
		{
			"a comment above a blank line stays at the top",
			"# doc\n\n# head c\nc: 3\na: 1\n",
			"# doc\n\na: 1\n# head c\nc: 3\n",
		},
		{
			"in a nested mapping",
			"x:\n  # section\n\n  c: 3\n  a: 1\n  # end x\ny: 0\n",
			"x:\n  # section\n\n  a: 1\n  c: 3\n  # end x\ny: 0\n",
		},
		{
			"a nested foot stays last",
			"c:\n  z: 1\n  y: 2\n  # foot inner\na: 0\n",
			"a: 0\nc:\n  y: 2\n  z: 1\n  # foot inner\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sorted(t, tc.doc))
		})
	}
}

func TestSortKeysKeepsEveryAnchorAboveItsAliases(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{"a scalar", "b: &x 1\na: *x\n", "a: &x 1\nb: *x\n"},
		{"nested under the entry", "b: {k: &x 1}\na: *x\n", "a: &x 1\nb: {k: *x}\n"},
		{
			"a block mapping, aliased twice",
			"b:\n  k: &x\n    z: 1\na: *x\nc: *x\n",
			"a: &x\n  z: 1\nb:\n  k: *x\nc: *x\n",
		},
		{"a tag outside the anchor", "b: !t &x 1\na: *x\n", "a: !t &x 1\nb: *x\n"},
		{"a tag inside the anchor", "b: &x !t 1\na: *x\n", "a: &x !t 1\nb: *x\n"},
		{"an anchored key", "&k b: 1\na: *k\n", "a: &k b\n*k : 1\n"},
		{"into a key that needs '?'", "b: &x\n  - 1\na:\n  *x : 1\n", "a:\n  ? &x\n    - 1\n  : 1\nb: *x\n"},
		{"a merge", "z: &m {p: 1}\na:\n  <<: *m\n  q: 2\n", "a:\n  <<: &m {p: 1}\n  q: 2\nz: *m\n"},
		{
			"an alias inside the moved node",
			"b: &y\n  q: &x 1\n  p: *y\na: *x\n",
			"a: &x 1\nb: &y\n  p: *y\n  q: *x\n",
		},
		{"one name, two anchors", "d: &x 1\nc: *x\nb: &x 2\na: *x\n", "a: &x 2\nb: *x\nc: &x 1\nd: *x\n"},
		{
			"one name, two anchors, renamed",
			"c: &x 1\nb: &x 2\na: *x\nd: [*x]\n",
			"a: &x 2\nb: *x\nc: &x-2 1\nd: [*x]\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sorted(t, tc.doc, parser.WithMergeKeys())
			require.Equal(t, tc.want, got)

			want, err := codec.ToJSON([]byte(tc.doc), parser.WithMergeKeys())
			if err != nil {
				// A sequence key or a cycle has no JSON form to compare.
				return
			}
			value, err := codec.ToJSON([]byte(got), parser.WithMergeKeys())
			require.NoError(t, err)
			assert.JSONEq(t, string(want), string(value))
		})
	}
}

func TestSortKeysAndVerbatim(t *testing.T) {
	for _, tc := range []struct {
		name, doc string
		want      error
	}{
		{"a moved block entry", "b: 1\na: 2\n", ast.ErrMove},
		{"a moved nested entry", "x:\n  b: 1\n  a: 2\ny: 0\n", ast.ErrMove},
		{"a moved flow entry", "{b: 1, a: 2}\n", ast.ErrRemove},
		{"nothing moved", "# doc\n\n# head a\na: 1 # one\nb: {c: 1, d: 2}\n# foot\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.doc), parser.WithComments())
			require.NoError(t, err)
			ast.SortKeys(file.Docs[0])

			var out bytes.Buffer
			err = ast.NewRenderer(ast.WithSource([]byte(tc.doc))).VerbatimFile(&out, file)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.doc, out.String())
		})
	}
}

// TestFixedSortKeysKeepsTheBlankLineUnderATopComment checks that the blank line under a top comment stays under it.
// If it moved with the entry below, the comment would read back as the comment of the new first entry,
// and a later sort would move it.
func TestFixedSortKeysKeepsTheBlankLineUnderATopComment(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{
			"the blank is above a head comment",
			"# top\n\n# v\nversion: 2\nbackup: 1\n",
			"# top\n\nbackup: 1\n# v\nversion: 2\n",
		},
		{
			"the blank is above a key",
			"# top\n\nversion: 2\nbackup: 1\n",
			"# top\n\nbackup: 1\nversion: 2\n",
		},
		{
			"the new first entry has a head comment",
			"# top\n\nversion: 2\n# b\nbackup: 1\n",
			"# top\n\n# b\nbackup: 1\nversion: 2\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sorted(t, tc.doc)
			require.Equal(t, tc.want, got)

			// Read back and sorted again with a key that now sorts first, the top comment stays at the top.
			again := sorted(t, got+"aaa: 0\n")
			assert.True(t, strings.HasPrefix(again, "# top\n\n"), again)
		})
	}
}
