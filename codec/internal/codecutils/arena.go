// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

import (
	"strings"
	"unsafe"

	"github.com/go-openapi/go-yaml/internal/nocopy"
)

// Arena copies decoded strings out of the document, and boxes them, in bulk.
//
// The parse does not copy: each token's Value is a slice of the document.
// A decoded string that pointed into it would hold the whole document in memory:
// one key kept out of a 100 MB file would hold all 100 MB.
// Clone returns memory that does not belong to the document.
//
// Copying each string on its own would cost two allocations: the bytes, then the interface header.
// The Arena allocates both in chunks, so its strings cost fewer allocations than slices of the document would.
// A live string holds its chunk, 8 KB at most, and not the document.
// A string longer than 2 KB gets an allocation of its own.
type Arena struct {
	text []byte
	strs []string

	// shared holds the copy made of each long string since Share(true), by the address of its text.
	// The addresses keep the text alive, so no other string can have the same address.
	// It is nil while the arena shares nothing.
	shared map[*byte]string
}

const (
	// arenaChunk sets the size of one text allocation: 8 KB.
	arenaChunk = 8 << 10
	// arenaBig sets the length above which a string gets an allocation of its own: 2 KB.
	// A longer string would leave little of a chunk free.
	arenaBig = arenaChunk / 4
	// arenaSlab is the largest number of string headers in one allocation,
	// and arenaFirstSlab the number in the first one.
	// Each slab holds twice as many as the one before.
	arenaSlab      = 256
	arenaFirstSlab = 16
	// arenaShared sets the length from which a string is shared. A map lookup costs more than copying a shorter one.
	arenaShared = 64
)

// Share starts or stops sharing. While the arena shares, [Arena.Clone] copies a string of 64 bytes or more once,
// and returns the same copy each time it receives that string again.
//
// Use it to read an aliased node again: Go strings do not change, so every alias can hold the same copy.
// Share(false) drops the copies.
// Do not change the text of the strings while the arena shares.
func (a *Arena) Share(on bool) {
	switch {
	case !on:
		a.shared = nil
	case a.shared == nil:
		a.shared = make(map[*byte]string)
	}
}

// NextDocument prepares a for the strings of another document. It stops sharing, and drops the slab of headers.
//
// The documents share the text chunk only: a string the caller keeps then holds at most 8 KB of text from others.
// A header slab would hold every string it points to, long ones included.
func (a *Arena) NextDocument() {
	a.strs, a.shared = nil, nil
}

// ShareWith makes a use the shared copies of b, or stop sharing when b does not share.
func (a *Arena) ShareWith(b *Arena) { a.shared = b.shared }

// Clone returns a copy of s in the arena's memory.
// See [Arena.Share].
func (a *Arena) Clone(s string) string {
	if a.shared == nil || len(s) < arenaShared {
		return a.clone(s)
	}
	at := unsafe.StringData(s)
	if held := a.shared[at]; len(held) == len(s) {
		return held
	}
	held := a.clone(s)
	a.shared[at] = held

	return held
}

// stringProto is an any holding a string.
// Box copies its type word.
var stringProto any = "proto"

// eface mirrors the layout of an empty interface value: a pointer to the type of the held value,
// then a pointer to the value.
type eface struct {
	typ  unsafe.Pointer
	data unsafe.Pointer
}

// Box returns s as an any.
//
// Writing "any(s)" calls runtime.convTstring, which allocates 16 bytes for the string header every time:
// 31,458 times for citm_catalog.
// Box appends the header to a slab and points the interface at it, so one allocation boxes up to 256 strings.
// The result is an ordinary interface value, for type assertions, comparisons and reflection.
//
// The interfaces that point into a slab keep it alive.
// It is collected once all its strings are dropped.
func (a *Arena) Box(s string) any {
	if len(a.strs) == cap(a.strs) {
		a.strs = make([]string, 0, min(max(2*cap(a.strs), arenaFirstSlab), arenaSlab))
	}
	a.strs = append(a.strs, s)

	v := stringProto
	(*eface)(unsafe.Pointer(&v)).data = unsafe.Pointer(&a.strs[len(a.strs)-1])

	return v
}

// Value returns a copy of s, as an any.
func (a *Arena) Value(s string) any {
	return a.Box(a.Clone(s))
}

// clone copies s into the current chunk, or into an allocation of its own for a long string.
func (a *Arena) clone(s string) string {
	switch {
	case len(s) == 0:
		return ""
	case len(s) > arenaBig:
		return strings.Clone(s)
	}

	if cap(a.text)-len(a.text) < len(s) {
		a.text = make([]byte, 0, arenaChunk)
	}
	at := len(a.text)
	a.text = append(a.text, s...)

	// Nothing appends to the chunk past its capacity, so the bytes of the string never move.
	return nocopy.String(a.text[at:len(a.text)])
}
