// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package parser_test

import (
	"testing"

	"github.com/go-openapi/go-yaml/internal/corpus"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// The tests of this file count allocations. The race detector makes sync.Pool drop objects at random, and allocates on
// its own, so the counts hold only without it.

// TestKeepingASubtreeCostsTheSubtree checks that a walk
// that keeps one small subtree allocates about as much as one that skips it.
//
// The walk pins the tape while it reads the kept node, and releases it once Leave returns.
// Left pinned, the tape would hold every token after the kept node.
// Keeping the subtree costs five allocations more than skipping it, for any number of keys after it.
func TestKeepingASubtreeCostsTheSubtree(t *testing.T) {
	src := []byte("first:\n  a: [1, 2]\n  b: {c: d}\n" + corpus.FlatMap(5000))

	allocs := func(skipOnly bool) float64 {
		return testing.AllocsPerRun(3, func() {
			_, err := parser.New(parser.WithOmitNodePaths()).Walk(src, &keepFirst{skipOnly: skipOnly})
			require.NoError(t, err)
		})
	}

	assert.LessOrEqual(t, allocs(false), allocs(true)+16)
}

// TestAWalkReceivingNothingStillReleasesTheTape checks that a walk whose visitor skips the root,
// or stops at once, allocates no more than one that takes every node.
//
// The parse reads the rest of the stream either way,
// so it must release the tokens of the nodes it does not pass to the visitor.
func TestAWalkReceivingNothingStillReleasesTheTape(t *testing.T) {
	src := []byte(corpus.FlatMap(5000))
	allocs := func(first error) float64 {
		return testing.AllocsPerRun(3, func() {
			_, err := parser.New(parser.WithOmitNodePaths()).Walk(src, &firstAnswer{first: first})
			require.NoError(t, err)
		})
	}

	full := allocs(nil)
	assert.LessOrEqual(t, allocs(parser.ErrSkipNode), full, "skipping the root")
	assert.LessOrEqual(t, allocs(parser.ErrStopWalk), full, "stopping at the root")
}
