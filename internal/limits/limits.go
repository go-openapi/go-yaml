// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package limits bounds what the aliases and the merges of a document may expand to.
//
// An alias builds or writes again everything its anchor names, and a "<<" reads again every entry of its sources.
// A chain of either multiplies the work at each link: 423 bytes of YAML can name 387 million values.
//
// Every limit grows with the size of the document, so a document twice as long may cost twice as much.
// The size is the length of the source in bytes, or the number of nodes of a tree passed without its source.
// A limit holds for a whole stream.
package limits

import "math"

const (
	floor   = 1024
	perUnit = 32

	// ceiling caps a count that nothing stops, so that adding two of them does not overflow.
	ceiling = math.MaxInt / 2
)

// Values returns the number of values that aliases may build from a document of size n.
//
// Each scalar, sequence and mapping built or written for an alias counts for one, and the keys of a mapping do not.
// A document without an alias counts nothing.
//
// The widest workload measured holds 0.19 value for each byte, so 32 leaves a factor of 160 for honest aliases.
func Values(n int) int {
	return floor + perUnit*n
}

// Merges returns the number of entries that "<<" keys may read from a document of size n.
//
// Each source counts for one, plus one for each entry written in it, plus the merges the source itself holds.
// A source counts every time a merge or an alias reads it again.
func Merges(n int) int {
	return floor + perUnit*n
}

// Add returns a + b, capped well under the largest int. Both must be positive.
func Add(a, b int) int {
	return min(min(a, ceiling)+min(b, ceiling), ceiling)
}
