// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package astutils

import (
	"testing"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

func TestAliasMeterMergeCost(t *testing.T) {
	const base = "b: &b {x: 1, y: 2}\n"

	for _, tc := range []struct {
		name, src string
		held      int
	}{
		{"no merge", base + "c: *b\n", 0},
		{"one source", base + "c: {<<: *b}\n", 3},
		{"the same source twice", base + "c: {<<: [*b, *b]}\n", 6},
		{"a source written in place", "c: {<<: {x: 1}}\n", 2},
		{"a sequence behind an alias", base + "s: &s [*b, *b]\nc: {<<: *s}\n", 6},
		{"a key not merged", base + "c: {'<<': *b}\n", 0},
		// The anchor m costs 3, then its merge 2 for its one entry and 3 again.
		{"a source that merges", base + "m: &m {<<: *b}\nc: {<<: *m}\n", 3 + 2 + 3},
		{"an alias of a mapping that merges", base + "m: &m {<<: *b}\nc: *m\n", 3 + 3},
		{"an alias inside its own anchor", "a: &a [*a]\n", 0},
		{"under a tag and an anchor", base + "c: {<<: &n !!map {<<: *b}}\n", 2 + 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithMergeKeys())
			require.NoError(t, err)

			meter := NewAliasMeter(func(n *ast.AliasNode) ast.Node { return n.Target })
			assert.Equal(t, tc.held, meter.MergeCost(file.Docs[0].Body).Held)
			meter.Reset()
			assert.Equal(t, tc.held, meter.MergeCost(file.Docs[0].Body).Held)
		})
	}
}

func TestAliasMeterAliasValues(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want int
	}{
		{"a: [1, 2]\n", 0},
		{"a: &a [1, 2]\nb: *a\n", 3},
		{"a: &a [1, 2]\nb: &b [*a, *a]\n", 6},
		{"a: &a [1, 2]\nb: &b [*a, *a]\nc: *b\n", 6 + 1 + 6},
		{"a: &a [*a]\n", 1},
	} {
		meter := NewAliasMeter(func(n *ast.AliasNode) ast.Node { return n.Target })
		assert.Equalf(t, tc.want, meter.AliasValues(bodyOf(t, tc.src)), "%q", tc.src)
	}
}

func TestCountValues(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want int
	}{
		{"1\n", 1},
		{"{a: 1, b: [x, y]}\n", 5},
		{"&a !!map {a: !!str 1}\n", 2},
		{"{a: &a [1, 2], b: *a}\n", 4},
		{"k: |\n  text\n", 2},
	} {
		assert.Equalf(t, tc.want, CountValues(bodyOf(t, tc.src)), "%q", tc.src)
	}
}
