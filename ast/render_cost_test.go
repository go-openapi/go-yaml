// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// TestRenderAllocatesInProportionToTheSource bounds what Renderer.Render allocates on a deeply nested document.
//
// Renderer.String once built each child's text in full and indented it line by line, so every byte was copied once
// per level above it: a document nested 1280 deep, 1.6 MB of YAML, rendered in 0.98 s and allocated 2.9 GB (1757x its
// size). It renders in about 6 ms and allocates about 1.7x its size since afcd8843. The ceiling of 8x leaves room for
// noise and fails long before the quadratic shape comes back.
func TestRenderAllocatesInProportionToTheSource(t *testing.T) {
	const (
		depth   = 1280
		ceiling = 8.0
	)

	var b strings.Builder
	for i := range depth {
		b.WriteString(strings.Repeat("  ", i))
		fmt.Fprintf(&b, "k%d:\n", i)
	}
	b.WriteString(strings.Repeat("  ", depth))
	b.WriteString("v\n")
	src := []byte(b.String())

	f, err := parser.ParseBytes(src)
	require.NoError(t, err)

	r := ast.NewRenderer()

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	for _, doc := range f.Docs {
		require.NoError(t, r.Render(io.Discard, doc))
	}

	runtime.ReadMemStats(&after)

	allocated := after.TotalAlloc - before.TotalAlloc
	ratio := float64(allocated) / float64(len(src))
	t.Logf("depth %d, %d bytes of YAML, %d bytes allocated (%.1fx)", depth, len(src), allocated, ratio)

	require.LessOrEqualf(t, ratio, ceiling,
		"rendering %d bytes nested %d deep allocated %d bytes, %.1fx its size", len(src), depth, allocated, ratio)
}

// TestRenderVisitsNestedNodesOnce bounds what Renderer.String allocates for the shapes that once rendered a child
// twice, first to look at it and then to write it. Each level of nesting doubled the cost.
//
// The depth is low enough for the old cost to fail the test instead of blocking it.
func TestRenderVisitsNestedNodesOnce(t *testing.T) {
	const (
		depth    = 14
		maxBytes = 2 << 20
	)
	lines := func(indent, level, last string) string {
		var b strings.Builder
		for i := range depth {
			pad := strings.Repeat(indent, i)
			b.WriteString(pad + strings.ReplaceAll(level, "\n", "\n"+pad) + "\n")
		}

		return b.String() + strings.Repeat(indent, depth) + last
	}

	for _, tc := range []struct{ name, src string }{
		{"explicit key", strings.Repeat("{? ", depth) + "1" + strings.Repeat(" : 1}", depth)},
		{"anchored key", strings.Repeat("{&a {", depth) + "1: 1" + strings.Repeat("} : 1}", depth)},
		{"tagged key", strings.Repeat("{!!map {", depth) + "1: 1" + strings.Repeat("} : 1}", depth)},
		{"anchored and tagged key", strings.Repeat("{&a !!map {", depth) + "1: 1" + strings.Repeat("} : 1}", depth)},
		{"explicit key with a comment", lines("  ", "? # c", "a")},
		{"sequence with comments", lines("  ", "- # c\n  # d", "- 1")},
		{"mapping and sequence with comments", lines("    ", "a: # c\n  # d\n  -", "a: 1 # x")},
	} {
		f, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
		require.NoErrorf(t, err, "%s", tc.name)

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_ = ast.NewRenderer().File(f)
		runtime.ReadMemStats(&after)

		allocated := after.TotalAlloc - before.TotalAlloc
		t.Logf("%s: %d bytes of YAML, %d bytes allocated", tc.name, len(tc.src), allocated)
		assert.LessOrEqualf(t, allocated, uint64(maxBytes), "%s: rendering allocated %d bytes", tc.name, allocated)
	}
}
