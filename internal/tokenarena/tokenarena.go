// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package tokenarena stores the tokens of a parse in chunks that it can reuse.
//
// The parser keeps its tokens in a [TokenArena].
// Without reuse, every token scanned would stay in memory until the parse ends,
// which was 34% of the memory a parse of azure_swagger retained.
//
// # The tape
//
// The arena holds tokens in chunks of a fixed size, in a list read front to back.
// The parser calls [TokenArena.SetTail] to record how far it has finished reading: this position is the tail.
// Every chunk entirely behind the tail goes on the free list, to be filled again.
// The arena keeps its chunks until [TokenArena.Discard],
// so a parse of any length allocates only the chunks needed at its widest moment.
//
// # What a pointer means here
//
// [TokenArena.Add] returns the address of a token inside a chunk, which stays valid as long as the arena does.
// Its content does not: once the chunk is recycled, the address holds the token written there next.
// A caller must not read a token the parse has finished with, and this package does not detect it.
// Use [TokenArena.Generation] to check whether a chunk was refilled.
//
// # Two ways to hold what the tail has passed
//
// [TokenArena.Pin] applies to the whole arena, and [TokenArena.Save] to some chunks.
//
// [TokenArena.Pin] stops all recycling until the matching [TokenArena.Unpin].
// The parser can still set the tail, and Unpin recycles every chunk the tail has passed in the meantime.
// A parse that pins before it starts and never unpins holds every token, as a full scan does.
// A parse that pins when a path search first matches keeps the tokens from there on.
//
// [TokenArena.Save] keeps the chunks of one run of tokens, wherever the tail is, until [TokenArena.Release].
// A node that spans several chunks saves all of them.
// Each chunk counts its saves, so two nodes that share a chunk must both release it.
// Anchors use this, and so does a parent held while its children are read:
// each child is recycled as it ends, and the parent is released after the last of them.
//
// Save and Release look their chunks up in an index, so they cost only the chunks the run covers.
package tokenarena

import (
	"iter"
	"unsafe"
)

// Chunk sizes, in tokens.
const (
	// MinChunk is small, so that a document of a few lines pays little for its only chunk.
	MinChunk = 32
	// MaxChunk limits a chunk to 18 kB of the parser's tokens, which take 72 bytes each.
	// A document's first allocation is then never large, and the tail frees memory in small steps.
	MaxChunk = 256
	// bytesPerToken is the approximate length of a token in the source.
	// The corpus runs from 6.0 to 15.3 and the stress documents from 1.0 to 194.3,
	// so this value fits the common case and is wrong for the extremes.
	bytesPerToken = 8
)

// SizeFor returns the chunk size to use for a document of n bytes.
//
// A chunk holds a quarter of the estimated number of tokens, between [MinChunk] and [MaxChunk].
// A short document does not pay for a chunk it would use a tenth of,
// and a long one takes more chunks instead of one large one.
func SizeFor(n int) int {
	return min(max(n/bytesPerToken/4, MinChunk), MaxChunk)
}

// Chunk holds consecutive tokens at addresses that do not move.
type Chunk[T any] struct {
	next, prev *Chunk[T]

	// base is the sequence number of buf[0].
	base int
	// pos is the number of tokens in buf.
	pos int
	// saves counts the saved runs that cover this chunk.
	// Above zero, the chunk is never recycled, wherever the tail is.
	saves int
	// onSaved records that the chunk is on the saved list, so that Release can tell without a search.
	onSaved bool
	// generation counts how many times this chunk has been refilled.
	// Use it to detect a token read after its chunk was reused.
	generation int

	// buf is allocated once and written by index.
	// It never grows, so the addresses [TokenArena.Add] returned stay valid.
	buf []T
}

// Base returns the sequence number of this chunk's first token.
func (c *Chunk[T]) Base() int { return c.base }

// Len returns the number of tokens in this chunk.
func (c *Chunk[T]) Len() int { return c.pos }

// Generation returns how many times this chunk has been refilled.
func (c *Chunk[T]) Generation() int { return c.generation }

// list is a doubly linked list of chunks.
//
// It is doubly linked because Release removes a chunk from the middle of the saved list.
// A singly linked list would have to be walked up to that chunk.
type list[T any] struct {
	head, tail *Chunk[T]
	n          int
}

func (l *list[T]) len() int { return l.n }

func (l *list[T]) pushBack(c *Chunk[T]) {
	c.next, c.prev = nil, l.tail
	if l.tail != nil {
		l.tail.next = c
	} else {
		l.head = c
	}
	l.tail = c
	l.n++
}

func (l *list[T]) remove(c *Chunk[T]) {
	switch {
	case c.prev != nil:
		c.prev.next = c.next
	default:
		l.head = c.next
	}

	switch {
	case c.next != nil:
		c.next.prev = c.prev
	default:
		l.tail = c.prev
	}

	c.next, c.prev = nil, nil
	l.n--
}

// popFront removes the first chunk of the list and returns it, or returns nil if the list is empty.
func (l *list[T]) popFront() *Chunk[T] {
	c := l.head
	if c == nil {
		return nil
	}
	l.remove(c)

	return c
}

// TokenArena holds the tokens of one parse.
//
// The zero value is not usable.
// Call [New].
type TokenArena[T any] struct {
	chunkSize int

	// live holds the chunks the parse is reading and writing, oldest first.
	// free holds the chunks entirely behind the tail, ready to be refilled.
	// saved holds the chunks the tail has passed and a Save keeps.
	//
	// saved is a separate list and not a mark on live,
	// because sweep walks live from the front and stops at the first chunk it cannot take.
	// Saved chunks left in live would lengthen every walk, and anchors_many holds four thousand anchors.
	live, free, saved list[T]

	// head is the chunk that Add writes to.
	head *Chunk[T]
	// next is the sequence number of the next token to add.
	next int
	// tail is the sequence number below which the parse has finished reading.
	// SetTail updates it even when frozen is above zero, which only stops sweep.
	tail int
	// frozen counts the pins in place.
	// Above zero, nothing is recycled.
	frozen int

	stats Stats
	// released counts the chunks put on the free list over the whole life of the arena.
	released int

	// byIndex finds the chunk that holds a sequence number without walking the lists.
	// Add calls grow only when the current chunk is full,
	// so every other chunk holds exactly chunkSize tokens and the base of a chunk is always a multiple of chunkSize.
	// The chunk that holds seq is then byIndex[seq/chunkSize].
	//
	// grow sets an entry, and freeChunk clears it when the chunk joins the free list,
	// so chunkOf finds only the chunks that are live or saved.
	// The index costs one pointer per chunk of the document: 3 kB for citm_catalog.
	byIndex []*Chunk[T]
}

// New returns an arena whose chunks hold size tokens each.
func New[T any](size int) *TokenArena[T] {
	return &TokenArena[T]{chunkSize: max(size, 1)}
}

// Add copies v into the arena, and returns its address there and its sequence number.
//
// The address is valid for the life of the arena.
// Its content is valid until the chunk is recycled,
// which happens once the tail has passed it and no Pin or Save keeps it.
func (a *TokenArena[T]) Add(v T) (*T, int) {
	if a.head == nil || a.head.pos == len(a.head.buf) {
		a.grow()
	}

	held := &a.head.buf[a.head.pos]
	*held = v
	a.head.pos++

	seq := a.next
	a.next++
	a.stats.Tokens++

	return held, seq
}

// grow adds an empty chunk to the end of the live list.
// It takes one from the free list, or allocates one.
func (a *TokenArena[T]) grow() {
	c := a.free.popFront()
	switch c {
	case nil:
		c = &Chunk[T]{buf: make([]T, a.chunkSize)}
		a.stats.Allocated++
	default:
		clear(c.buf)
		c.generation++
		a.stats.Recycled++
	}

	c.base, c.pos, c.saves, c.onSaved = a.next, 0, 0, false
	a.index(c)
	a.live.pushBack(c)
	a.head = c

	observe(&a.stats, a)
}

// SetTail records that the parse has finished reading every token below seq, and recycles the chunks this frees.
//
// Only the parser can tell which tokens it has finished reading.
// SetTail records the tail even under a pin, so that Unpin recycles every chunk the tail passed in the meantime.
func (a *TokenArena[T]) SetTail(seq int) {
	if seq > a.tail {
		a.tail = seq
	}
	a.sweep()
}

// sweep moves the chunks the tail has passed from the live list to the free list,
// or to the saved list if a Save keeps them.
func (a *TokenArena[T]) sweep() {
	if a.frozen > 0 {
		return
	}

	for c := a.live.head; c != nil; {
		next := c.next
		// Keep the chunk that Add writes to, wherever the tail is.
		// Also keep a chunk with a token at or above the tail, because the parse is still reading it.
		if c == a.head || c.base+c.pos > a.tail {
			break
		}

		a.live.remove(c)
		switch {
		case c.saves > 0:
			a.saved.pushBack(c)
			c.onSaved = true
		default:
			a.freeChunk(c)
		}
		c = next
	}

	observe(&a.stats, a)
}

// Pin stops all recycling until the matching Unpin.
//
// The parser can still set the tail.
// Pins are counted: recycling resumes when the last one is removed.
//
// A parse that pins before reading anything and never unpins holds the whole document, as a full scan does.
func (a *TokenArena[T]) Pin() {
	a.frozen++
	a.stats.Pins++
}

// Unpin removes one Pin.
// When none is left, it recycles the chunks the tail has passed.
func (a *TokenArena[T]) Unpin() {
	if a.frozen == 0 {
		return
	}
	a.frozen--
	a.sweep()
}

// Frozen reports whether a pin stops recycling.
func (a *TokenArena[T]) Frozen() bool { return a.frozen > 0 }

// Save keeps every chunk that holds a token in [from, to] until Release, and returns the number of these chunks.
//
// Each chunk counts its saves, so a chunk that holds two saved runs is kept until both are released.
//
// Save a node's run while the tail has not yet passed its start.
// To save a node once it is complete, call Pin before reading it, then Save and Unpin at its end.
func (a *TokenArena[T]) Save(from, to int) int {
	var n int
	a.eachChunkIn(from, to, func(c *Chunk[T]) {
		c.saves++
		n++
	})
	a.stats.Saves++
	observe(&a.stats, a)

	return n
}

// Release undoes one Save of the chunks that hold [from, to], and returns the number of chunks it put on the free list.
//
// A chunk saved twice is kept until the second release.
// If the tail has already passed a chunk, its last release puts it on the free list.
func (a *TokenArena[T]) Release(from, to int) int {
	var n int
	a.eachChunkIn(from, to, func(c *Chunk[T]) {
		if c.saves == 0 {
			return
		}
		c.saves--
		if c.saves > 0 {
			return
		}
		if c.onSaved {
			a.saved.remove(c)
			c.onSaved = false
			a.freeChunk(c)
			n++
		}
	})

	return n
}

// ReleaseAll undoes every Save.
//
// Call it at the end of a document:
// an alias refers to an anchor of its own document, so the tokens saved for anchors are no longer needed.
// Call it only when nothing holds those tokens any more.
func (a *TokenArena[T]) ReleaseAll() {
	for c := a.saved.popFront(); c != nil; c = a.saved.popFront() {
		c.saves, c.onSaved = 0, false
		a.freeChunk(c)
	}
	for c := a.live.head; c != nil; c = c.next {
		c.saves = 0
	}
}

// eachChunkIn calls do for every live or saved chunk that holds a token in [from, to].
//
// It looks the chunks up in byIndex, so it costs only the chunks the run covers.
// Do not walk the lists instead: that costs every chunk the arena holds, and a pin keeps them all.
// holdRun saves one token for each collection,
// so a walk under an anchor or a kept node would be quadratic in the node's size.
func (a *TokenArena[T]) eachChunkIn(from, to int, do func(*Chunk[T])) {
	from = max(from, 0)
	last := min(to/a.chunkSize, len(a.byIndex)-1)
	for at := from / a.chunkSize; at <= last; at++ {
		c := a.byIndex[at]
		a.stats.Visited++
		if c != nil && c.pos > 0 && from < c.base+c.pos && to >= c.base {
			do(c)
		}
	}
}

// chunkOf returns the live or saved chunk that holds seq, or nil if there is none.
func (a *TokenArena[T]) chunkOf(seq int) *Chunk[T] {
	at := seq / a.chunkSize
	if seq < 0 || at >= len(a.byIndex) {
		return nil
	}

	c := a.byIndex[at]
	if c == nil || seq < c.base || seq >= c.base+c.pos {
		return nil
	}

	return c
}

// index adds c to byIndex, at the entry of its sequence numbers.
func (a *TokenArena[T]) index(c *Chunk[T]) {
	at := c.base / a.chunkSize
	for len(a.byIndex) <= at {
		a.byIndex = append(a.byIndex, nil)
	}
	a.byIndex[at] = c
}

// freeChunk puts c on the free list and counts it in released.
//
// It also removes c from byIndex at once, and not when the chunk is refilled,
// so that a lookup finds only the tokens the arena still holds.
func (a *TokenArena[T]) freeChunk(c *Chunk[T]) {
	if at := c.base / a.chunkSize; at < len(a.byIndex) && a.byIndex[at] == c {
		a.byIndex[at] = nil
	}
	a.free.pushBack(c)
	a.released++
}

// Released returns the number of chunks the arena has put on the free list over its whole life.
// A caller that keeps state for the tokens compares it with the last value it read.
// If it has not changed, no token was recycled, and the caller does not need to check its state.
func (a *TokenArena[T]) Released() int { return a.released }

// Len returns the number of tokens added.
func (a *TokenArena[T]) Len() int { return a.stats.Tokens }

// All yields every token of the live chunks, in the order they were added.
//
// It skips the tokens that were recycled, and those in a chunk that the tail has passed and a Save keeps.
// Under a pin held for the whole parse, every chunk stays live and All yields the whole stream.
func (a *TokenArena[T]) All() iter.Seq[*T] {
	return func(yield func(*T) bool) {
		for c := a.live.head; c != nil; c = c.next {
			for i := range c.pos {
				if !yield(&c.buf[i]) {
					return
				}
			}
		}
	}
}

// At returns the token with sequence number seq, or nil if its chunk has been recycled.
//
// Reading through the address that [TokenArena.Add] returned does not detect a recycled chunk.
// At does.
func (a *TokenArena[T]) At(seq int) *T {
	c := a.chunkOf(seq)
	if c == nil {
		return nil
	}

	return &c.buf[seq-c.base]
}

// Generation returns how many times the chunk that holds seq has been refilled,
// and false if no live or saved chunk holds it.
//
// A caller can compare it with an earlier result to check that its token was not overwritten.
// The parser only reads the second result, to check that the arena still holds a token.
func (a *TokenArena[T]) Generation(seq int) (int, bool) {
	c := a.chunkOf(seq)
	if c == nil {
		return 0, false
	}

	return c.generation, true
}

// Discard empties the arena and drops every chunk, so that the garbage collector can free them.
//
// It is the only method that frees memory: [TokenArena.Reset] and [TokenArena.SetTail] keep the chunks for reuse.
func (a *TokenArena[T]) Discard() {
	*a = TokenArena[T]{chunkSize: a.chunkSize}
}

// Reset empties the arena for another stream and puts every chunk on the free list, for the next tokens to fill.
// Sequence numbers start again at 0.
//
// Do not use a token that Add returned before Reset: its chunk will be refilled.
func (a *TokenArena[T]) Reset() {
	for _, l := range []*list[T]{&a.live, &a.saved} {
		for c := l.popFront(); c != nil; c = l.popFront() {
			c.onSaved = false
			a.free.pushBack(c)
		}
	}
	clear(a.byIndex)
	*a = TokenArena[T]{chunkSize: a.chunkSize, free: a.free, byIndex: a.byIndex[:0]}
}

// Stats returns the counters of this arena.
func (a *TokenArena[T]) Stats() Stats {
	out := a.stats
	out.ChunkSize = a.chunkSize
	out.Live, out.Free, out.Saved = a.live.len(), a.free.len(), a.saved.len()
	out.Frozen = a.frozen > 0
	for c := a.live.head; c != nil; c = c.next {
		if c.saves > 0 {
			out.Saved++
		}
	}
	out.Bytes = out.Allocated * a.chunkSize * int(unsafe.Sizeof(*new(T)))

	return out
}

// Stats holds the counters of an arena: its tokens, its chunks and their memory.
type Stats struct {
	// Tokens is the number of tokens added.
	Tokens int
	// ChunkSize is the number of tokens in a full chunk.
	ChunkSize int
	// Allocated counts the chunks allocated, and Recycled the chunks refilled from the free list.
	// The share of Recycled in their sum measures how well the arena reuses its chunks.
	Allocated int
	Recycled  int
	// Bytes is the size of the allocated chunks.
	// Recycling a chunk does not add to it.
	Bytes int
	// Live, Free and Saved are the current numbers of chunks.
	// Saved counts the chunks that a Save keeps, on the live list or on the saved list.
	Live, Free, Saved int
	// LiveHigh, FreeHigh and SavedHigh are the longest each list has been.
	// LiveHigh measures how much the parse needed to read at once, and SavedHigh the cost of its saves.
	LiveHigh, FreeHigh, SavedHigh int
	// Pins counts the calls to Pin, and Saves the calls to Save.
	Pins, Saves int
	// Visited counts the chunks Save and Release looked up, which are the chunks their runs cover.
	Visited int
	// Frozen reports whether a pin currently stops recycling.
	Frozen bool
}

// observe updates LiveHigh, FreeHigh and SavedHigh.
func observe[T any](s *Stats, a *TokenArena[T]) {
	s.LiveHigh = max(s.LiveHigh, a.live.len())
	s.FreeHigh = max(s.FreeHigh, a.free.len())
	s.SavedHigh = max(s.SavedHigh, a.saved.len())
}
