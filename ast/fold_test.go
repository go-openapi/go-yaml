// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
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

func TestFoldMergesComparesKeysByTypeAndValue(t *testing.T) {
	const deep = "&a [x]\nb: &b [*a, *a]\n"
	for _, tc := range []struct{ name, doc, want string }{
		{"integer and string", "<<: {1: a}\n'1': b\n", "'1': b\n1: a\n"},
		{"integer and !!str", "<<: {1: a}\n!!str 1: b\n", "!!str 1: b\n1: a\n"},
		{"boolean and string", "<<: {true: a}\n'true': b\n", "'true': b\ntrue: a\n"},
		{"integer and float", "<<: {1: a}\n1.0: b\n", "1.0: b\n1: a\n"},
		{"two sources", "<<: [{1: a}, {'1': b}, {1: c}]\n", "1: a\n'1': b\n"},
		{"two spellings of an integer", "<<: {1: a}\n0x1: b\n", "0x1: b\n"},
		{"two spellings of null", "<<: {~: a}\nnull: b\n", "null: b\n"},
		{"two spellings of a string", "<<: {x: a}\n\"\\x78\": b\n", "\"x\": b\n"},
		{"an unknown tag", "<<: {x: a}\n!foo x: b\n", "!foo x: b\n"},
		{"an alias", "k: &k x\n<<: {x: a}\n*k : b\n", "k: &k x\n*k : b\n"},
		{"a collection in the source", "<<: {[a]: 1}\nb: 2\n", "b: 2\n[a]: 1\n"},
		{"a collection in the mapping", "<<: {a: 1}\n[b]: 2\n", "[b]: 2\na: 1\n"},
		{"two spellings of a sequence", "<<: {[a, 1]: 1}\n['a', 0x1]: 2\n", "['a', 0x1]: 2\n"},
		{"two sequences", "<<: {[a]: 1}\n[b]: 2\n", "[b]: 2\n[a]: 1\n"},
		{"two mappings", "<<: {{a: 1}: 1, {a: 2}: 2}\n{a: 1}: 3\n", "{a: 1}: 3\n{a: 2}: 2\n"},
		{"an alias to a sequence", "k: &k [a]\n<<: {[a]: 1}\n*k : 2\n", "k: &k [a]\n*k : 2\n"},
		{
			"an alias in a sequence",
			"a: " + deep + "<<: {[[x], [x]]: 1, [*b]: 2}\n*b : 3\n",
			"a: " + deep + "*b : 3\n[*b]: 2\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.doc), parser.WithMergeKeys())
			require.NoError(t, err)
			require.NoError(t, foldAll(t, file))

			assert.Equal(t, tc.want, file.String())
		})
	}
}

// TestFoldMergesNamesAliasesOnce checks that a key naming a graph of aliases does not expand it.
func TestFoldMergesNamesAliasesOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("a0: &a0 [x]\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 9), ", "))
	}
	b.WriteString("m: {<<: {k: 1}, *a30 : 2}\n")

	file, err := parser.ParseBytes([]byte(b.String()), parser.WithMergeKeys())
	require.NoError(t, err)
	require.NoError(t, foldAll(t, file))

	assert.StringContainsT(t, file.String(), "m: {*a30 : 2, k: 1}\n")
}

// TestFoldMergesLongKeys checks that a long key is compared, and that the keys naming it in a sequence do not copy it.
func TestFoldMergesLongKeys(t *testing.T) {
	const keys = 1000
	long := strings.Repeat("z", 100_000)

	file, err := parser.ParseBytes([]byte("k: &k "+long+"\n<<: {*k : 1}\n"+long+": 2\n"), parser.WithMergeKeys())
	require.NoError(t, err)
	require.NoError(t, foldAll(t, file))
	body, ok := file.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)
	assert.Len(t, body.Values, 2)

	var b strings.Builder
	b.WriteString("k: &k " + long + "\nm:\n  <<: {a: 1}\n")
	for i := range keys {
		fmt.Fprintf(&b, "  ? [*k, %d]\n  : 1\n", i)
	}
	file, err = parser.ParseBytes([]byte(b.String()), parser.WithMergeKeys())
	require.NoError(t, err)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	require.NoError(t, foldAll(t, file))
	runtime.ReadMemStats(&after)
	assert.LessT(t, after.TotalAlloc-before.TotalAlloc, uint64(20<<20)) // a copy per key allocates 100 MB
}

// TestKYAMLMergeComparesKeysByText checks that KYAML does not write one key twice.
func TestKYAMLMergeComparesKeysByText(t *testing.T) {
	got, err := renderKYAML(t, "<<: {1: a}\n'1': b\n", ast.LayoutKYAMLCompact, parser.WithMergeKeys())
	require.NoError(t, err)
	assert.Equal(t, "---\n{\"1\": \"b\"}\n", got)
}

// TestFoldMergesBoundsTheNodesItCopies checks that a large value merged many times is rejected: 7 kB of source would
// add a million nodes to the tree. A small value merged as often folds.
func TestFoldMergesBoundsTheNodesItCopies(t *testing.T) {
	t.Parallel()

	fold := func(size int) error {
		var b strings.Builder
		b.WriteString("a: &a {k: [" + strings.Repeat("1,", size) + "]}\n")
		for i := range 500 {
			b.WriteString("b" + strconv.Itoa(i) + ": {<<: *a}\n")
		}
		file, err := parser.ParseBytes([]byte(b.String()), parser.WithMergeKeys())
		require.NoError(t, err)

		return ast.FoldMerges(file.Docs[0].Body)
	}

	require.NoError(t, fold(20))
	require.ErrorIs(t, fold(2000), ast.ErrAliasBudget)
}
