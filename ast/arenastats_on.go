// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build yamlprobe

package ast

import "unsafe"

// These figures are for maintainers:
// they measure what the node blocks cost a parse, and a caller of this package can do nothing with them.
// Build with -tags yamlprobe to read them.
//
// The arena updates the counters in every build.
// They cost an increment per node, whether or not the build can report them.

// TypeStats records what the nodes of one type cost an arena.
type TypeStats struct {
	// Type is the node type, or "mapping runs" for the entry lists that back a mapping's Values.
	Type string
	// Nodes counts the nodes taken from the arena.
	// For mapping runs it counts lists.
	Nodes int
	// Blocks counts the allocations that hold them.
	Blocks int
	// Bytes counts the bytes of those allocations, used or not.
	Bytes int
	// Unused is the part of Bytes left in the current block,
	// because the last allocation held more than the document needed.
	Unused int
}

// ArenaStats records what an arena allocated, by node type and in total.
//
// The arena counts as it allocates, so the figures are exact and given per node type,
// which a heap profile does not give.
// Read them with [Arena.Stats].
type ArenaStats struct {
	// ByType holds one row per node type, in the order the arena declares them,
	// and only for the types a parse used.
	ByType []TypeStats
	// Total sums ByType. Its Type is "total".
	Total TypeStats
	// BlockSize is the number of nodes of one type in a block.
	BlockSize int
}

// Stats reports what this arena has allocated.
//
// Bytes counts the memory allocated in blocks, and Nodes the nodes taken from them.
// The two differ by Unused, the tail of each type's last block.
func (a *Arena) Stats() ArenaStats {
	rows := []TypeStats{
		a.strings.stats("StringNode"),
		a.integers.stats("IntegerNode"),
		a.floats.stats("FloatNode"),
		a.bools.stats("BoolNode"),
		a.nulls.stats("NullNode"),
		a.mappingValues.stats("MappingValueNode"),
		a.mappings.stats("MappingNode"),
		a.sequences.stats("SequenceNode"),
		a.sequenceEntry.stats("SequenceEntryNode"),
		a.mappingRuns.stats("mapping runs"),
	}

	out := ArenaStats{Total: TypeStats{Type: "total"}, BlockSize: a.blockSize()}
	for _, row := range rows {
		if row.Blocks == 0 {
			continue
		}
		out.ByType = append(out.ByType, row)
		out.Total.Nodes += row.Nodes
		out.Total.Blocks += row.Blocks
		out.Total.Bytes += row.Bytes
		out.Total.Unused += row.Unused
	}

	return out
}

// stats reports what this block allocated.
// It computes the width from the type, so the figure costs nothing until Stats is called.
func (b *block[T]) stats(name string) TypeStats {
	width := int(unsafe.Sizeof(*new(T)))

	return TypeStats{
		Type:   name,
		Nodes:  b.nodes,
		Blocks: b.blocks,
		Bytes:  b.cells * width,
		Unused: len(b.free) * width,
	}
}

// stats reports what this slab allocated.
func (s *slab[T]) stats(name string) TypeStats {
	width := int(unsafe.Sizeof(*new(T)))

	return TypeStats{
		Type:   name,
		Nodes:  s.runs,
		Blocks: s.blocks,
		Bytes:  s.cells * width,
		Unused: len(s.free) * width,
	}
}
