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

// TestKeepingASubtreeCostsTheSubtree holds a walk that keeps one small subtree to the memory of one that
// skips it.
//
// The tape is pinned while the kept node is read and let go once its Leave returns. Left pinned, the walk
// would hold every token after the kept node. Measured, keeping the subtree costs five allocations more
// than skipping it, on 5,000 keys as on 20,000.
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

// TestAWalkReceivingNothingStillReleasesTheTape holds a walk whose visitor skips the root, or stops at once,
// to the memory of one that takes every node.
//
// The parse reads the rest of the stream either way. The tape's tail moved only when a node was handed over,
// so such a walk held every token it read: on 5,000 flat keys, several times the allocations of a full walk.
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
