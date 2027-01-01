// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package arena

import "github.com/go-openapi/go-yaml/parser/internal/probe"

const (
	MinGroupBlock = 16
	MaxGroupBlock = 256
)

// Run allocates cells of one type in chunks, and reuses a chunk once nothing reads the tokens of its cells.
//
// The grouper takes a cell per mapping entry for the leaf that keyBefore displaces,
// and another for the group built over it.
// It needs one or two of them at once: on citm_catalog it takes 25,869 of each and never uses more than two at a time.
// Allocating them without reuse costs 4.75 bytes per byte of source,
// three quarters of all the memory a conversion allocates.
//
// Take receives the sequence of the cell's token.
// Sequences only increase, so a chunk covers a run of the stream and is released whole.
// Run keeps released chunks and fills them again instead of freeing them.
// A cell never moves, so pointers to it stay valid until its chunk is released.
//
// Call Release on a walk only.
// A parse that builds a tree keeps every node, and a key node built through keyBefore points into a cell.
type Run[T any] struct {
	// filling is the chunk that Take allocates from.
	// full holds the earlier chunks in the order they were filled, and free the chunks that Release took back.
	filling *runChunk[T]
	full    []*runChunk[T]
	free    []*runChunk[T]
	Size    int
}

// runChunk is one allocation of cells, with the sequence of the token each cell belongs to.
type runChunk[T any] struct {
	cells []T
	used  int
	// seqs holds the sequence of each cell's token.
	// checked counts the cells, from the first, known to be dead.
	// Every cell must be dead before the chunk is filled again, and cells do not die in the order they were taken:
	// an outer mapping's first key is read for the length of the mapping,
	// long after the inner keys that filled the rest of the chunk.
	// Testing only the newest cell releases the chunk while the outer mapping still reads the oldest.
	// Testing the oldest and the newest together still did so, 2,990 times over the workloads.
	//
	// checked only moves forward, so each cell is found dead once, whatever the number of calls to Release.
	seqs    []int
	checked int
	// unknown is true when a cell was taken with sequence 0.
	// TapeToken.Seq returns 0 both for the first token of a document and for a token that was never given a sequence,
	// so Release cannot tell when such a cell is dead, and keeps its chunk.
	unknown bool
}

// Take returns a zeroed cell for the token at sequence seq.
func (a *Run[T]) Take(seq int) *T {
	if a.filling == nil || a.filling.used == len(a.filling.cells) {
		a.advance()
	}

	c := a.filling
	v := &c.cells[c.used]
	c.seqs[c.used] = seq
	c.used++
	if seq == 0 {
		c.unknown = true
	}

	var zero T
	*v = zero

	return v
}

// advance moves the current chunk to full and takes the next, from free if it holds one, or newly allocated.
func (a *Run[T]) advance() {
	if a.filling != nil {
		a.full = append(a.full, a.filling)
	}
	// probe.ReuseReleased is a constant.
	// It is true in a normal build, so a released chunk is filled again.
	// It is false under yamlprobe, where a released chunk is set aside,
	// so that a cell read after its release still carries the stamp written by poisonLeaves.
	// parser/internal/probe defines both values,
	// and parser/internal/probe/poison_test.go and poison_on_test.go check them.
	if n := len(a.free); n > 0 && probe.ReuseReleased {
		a.filling = a.free[n-1]
		a.free = a.free[:n-1]
		a.filling.used, a.filling.checked, a.filling.unknown = 0, 0, false

		return
	}

	a.filling = &runChunk[T]{
		cells: make([]T, a.blockSize()),
		seqs:  make([]int, a.blockSize()),
	}
}

func (a *Run[T]) blockSize() int {
	if a.Size <= 0 {
		return MinGroupBlock
	}

	return a.Size
}

// Release takes back every full chunk whose cells are all dead, as reported by dead for the sequence of each cell.
//
// It calls poison, unless nil, on the used cells of each chunk it takes back.
//
// Release tests every full chunk and not only the oldest:
// a chunk holding a cell of unknown sequence is never released, and would otherwise keep every chunk behind it.
// The list stays short because chunks are released as the walk goes.
func (a *Run[T]) Release(dead func(seq int) bool, poison func([]T)) {
	var kept int
	for _, c := range a.full {
		if c.unknown || !c.finished(dead) {
			a.full[kept] = c
			kept++

			continue
		}
		if poison != nil {
			poison(c.cells[:c.used])
		}
		c.used, c.checked = 0, 0
		a.free = append(a.free, c)
	}
	a.full = a.full[:kept]
}

// Reset takes back every chunk, the one being filled included, as [Run.ResetWithPoison] does with a nil poison.
func (a *Run[T]) Reset() {
	a.ResetWithPoison(nil)
}

// ResetWithPoison takes back every chunk, the one being filled included, and poisons its cells as Release does.
//
// Every cell that Take returned before the reset is invalid afterwards.
// Under yamlprobe a chunk taken back is set aside and never filled again, as with Release.
func (a *Run[T]) ResetWithPoison(poison func([]T)) {
	if a.filling != nil {
		a.full = append(a.full, a.filling)
		a.filling = nil
	}
	for _, c := range a.full {
		if poison != nil {
			poison(c.cells[:c.used])
		}
		c.used, c.checked, c.unknown = 0, 0, false
		a.free = append(a.free, c)
	}
	clear(a.full)
	a.full = a.full[:0]
}

// finished reports whether every cell of the chunk is dead, and moves checked past the dead ones.
func (c *runChunk[T]) finished(dead func(seq int) bool) bool {
	for c.checked < c.used && dead(c.seqs[c.checked]) {
		c.checked++
	}

	return c.checked == c.used
}
