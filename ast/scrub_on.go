// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build yamlprobe

package ast

// scrub clears every cell a rewind makes available again, from (fromChunk, fromCell) up to (toChunk, toCell).
//
// A walk rewinds past the nodes it has finished with, and nothing may read them again.
// Without scrub, a late read gets the data the parse left there, which usually looks right.
// After scrub it gets an empty node, so the tests catch it.
// The yamlprobe tag guards scrub because it costs a write per reclaimed node.
func scrub[T any](chunks [][]T, fromChunk, fromCell, toChunk, toCell int) {
	var zero T
	for c := fromChunk; c <= toChunk && c < len(chunks); c++ {
		lo, hi := 0, len(chunks[c])
		if c == fromChunk {
			lo = fromCell
		}
		if c == toChunk {
			hi = toCell
		}
		for i := lo; i < hi; i++ {
			chunks[c][i] = zero
		}
	}
}
