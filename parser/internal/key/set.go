// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package key

import (
	"math"

	"github.com/go-openapi/go-yaml/token"
)

// spillAt is the number of keys from which Set uses a hash index for a mapping instead of a scan.
//
// It guards against a document built to be slow, such as one with ten thousand keys in one mapping.
// It is not a crossover to tune: any value from 32 to 256 performs the same on a real document.
// In the workload corpus the median mapping has two keys and the 99th percentile nine.
// Of its 35,144 mappings, five have more than 64.
const spillAt = 64

// mapKeyRef identifies one key of one mapping in Set.index.
//
// base is the index in Set.entries of the mapping's first key, and text is the key's name.
//
// YAML 1.2.2 section 3.2.1.1 makes two keys equal when they resolve to the same node,
// so the kind is part of the identity:
// "7" and "007" are one integer written twice, "1" and "1.0" are an integer and a float,
// and "1" and "\"1\"" are a number and a string.
//
// base is a uint32, so a ref takes 24 bytes and an index slot 40.
// A mapping whose keys start past math.MaxUint32 is scanned: see Set.indexed.
type mapKeyRef struct {
	base uint32
	kind token.KeyKind
	text string
}

// refAt returns the index ref of the key named text, of type kind, in the mapping that starts at base.
//
// Call it only when Set.indexed returns true, which bounds base.
func refAt(base int, kind token.KeyKind, text string) mapKeyRef {
	return mapKeyRef{base: uint32(base), kind: kind, text: text}
}

// keyEntry is one key on the stack, with its name and the position where it was written.
type keyEntry struct {
	text string
	at   token.Position
}

// anyKind replaces the kind in an index ref that matches a key by name alone.
// token.KeyKind runs from KeyOther to KeyBinary, so no key has type 255.
const anyKind = token.KeyKind(255)

// Set finds a key that a mapping has already used.
//
// entries holds the keys of every open mapping, innermost last.
// Mappings nest, so a mapping records keys only while it is the innermost one,
// and its keys run from its base to the end.
// Set therefore finds a repeat by scanning them, without a map shared by every open mapping.
// The "mapkey.stackTailIsOneMapping" probe checks this invariant, and found no failure over 180,000 recordings.
//
// The scan reads filter, and reads entries only where a filter matches.
// A filter takes 4 bytes and an entry 32, so scanning forty keys reads three cache lines instead of twenty.
//
// index holds the keys of a mapping that reaches spillAt.
//
// jsonNames matches two keys by name as well as by node: "1: a" and "\"1\": b" are two YAML keys with one name.
// [Ledger.UseJSONNames] always turns it on.
// The scan compares names from the filter.
// The index takes a second entry per key, under anyKind.
type Set struct {
	filter    []uint32
	entries   []keyEntry
	index     map[mapKeyRef]token.Position
	jsonNames bool
}

// keyFilter packs the kind, the length, and the first and last byte of a key into one word, in constant time.
//
// Do not replace it with a hash of the whole string.
// A map hashes every key three times, at the lookup, the insert and the delete, and the scan avoids that cost.
// A collision costs one string compare and nothing else, so the filter only has to be cheap and tell most keys apart.
//
// The kind takes the whole low byte, so two equal filters have the same kind, and only the text is left to compare.
func keyFilter(text string, kind token.KeyKind) uint32 {
	// From the low byte up, the word holds the kind, the length, the first byte and the last.
	const lenShift, firstShift, lastShift = 8, 16, 24

	f := uint32(kind) | uint32(len(text))<<lenShift
	if len(text) > 0 {
		f |= uint32(text[0])<<firstShift | uint32(text[len(text)-1])<<lastShift
	}

	return f
}

// Base returns the index of the first key of the mapping now opening.
func (k *Set) Base() int { return len(k.entries) }

// UseJSONNames makes the Set compare keys by name as well as by node.
//
// Call it before the first Record: keys already in the index have no entry under their name alone.
func (k *Set) UseJSONNames(on bool) { k.jsonNames = on }

// Record records text, written at pos, as a key of the mapping starting at base.
//
// For a repeat, it returns the position where text was first written,
// whether the two keys share only their name and not their node, and true.
// It returns false last when the mapping had not used the key.
//
// Under UseJSONNames, a key that matches an earlier one by name alone is a distinct key, and Record still records it.
// In "{1: a, \"1\": b, \"1\": c}" the third entry repeats the string "1", and must find the second.
// An exact match takes precedence over a match by name.
func (k *Set) Record(base int, text string, kind token.KeyKind, pos token.Position) (token.Position, bool, bool) {
	f := keyFilter(text, kind)
	if k.indexed(base) {
		return k.recordIndexed(base, text, kind, pos, f)
	}

	if k.jsonNames {
		return k.recordByName(base, text, pos, f)
	}
	for i := base; i < len(k.entries); i++ {
		if k.filter[i] == f && k.entries[i].text == text {
			return k.entries[i].at, false, true
		}
	}
	k.push(text, pos, f)

	return token.Position{}, false, false
}

// Holds reports whether the mapping starting at base has a key named text, of any kind.
//
// For Record, "1: a" and "\"1\": b" are two keys.
// For Holds, both are named "1".
//
// Use it to write JSON, where "1" and "\"1\"" are the same member.
// The scan shifts the kind out of the filter to compare the rest.
//
// Holds reads the index only under UseJSONNames, which adds the second entry per key.
// Otherwise it scans entries, which holds every key even when the mapping is indexed.
func (k *Set) Holds(base int, text string) bool {
	// Record copies the keys of a mapping into the index when it records key spillAt+1.
	// A mapping of exactly spillAt keys is not in the index yet, so scan it.
	if k.jsonNames && k.indexed(base) && len(k.entries)-base > spillAt {
		_, held := k.index[refAt(base, anyKind, text)]

		return held
	}

	name := keyFilter(text, 0) >> 8
	for i := base; i < len(k.entries); i++ {
		if k.filter[i]>>8 == name && k.entries[i].text == text {
			return true
		}
	}

	return false
}

// Close drops the keys of the mapping that started at base.
//
// An inner mapping closes before its outer one, so the keys from base on are those of the closing mapping.
// Close truncates the stacks, and deletes index entries only for a mapping that has some.
func (k *Set) Close(base int) {
	if k.indexed(base) {
		for i := base; i < len(k.entries); i++ {
			delete(k.index, refAt(base, token.KeyKind(k.filter[i]), k.entries[i].text))
			if k.jsonNames {
				delete(k.index, refAt(base, anyKind, k.entries[i].text))
			}
		}
	}
	k.filter = k.filter[:base]
	k.entries = k.entries[:base]
}

// Reset drops every key and turns UseJSONNames off, and keeps the Set's capacity.
func (k *Set) Reset() {
	clear(k.entries[:cap(k.entries)])
	clear(k.index)
	k.filter = k.filter[:0]
	k.entries = k.entries[:0]
	k.jsonNames = false
}

// recordByName records a key of a scanned mapping under UseJSONNames.
//
// The kind takes the whole low byte of a filter.
// Shifting it out compares the names alone, and comparing the full filters then tells whether the kinds match too.
func (k *Set) recordByName(base int, text string, pos token.Position, f uint32) (token.Position, bool, bool) {
	var nameAt token.Position
	named := false
	for i := base; i < len(k.entries); i++ {
		if k.filter[i]>>8 != f>>8 || k.entries[i].text != text {
			continue
		}
		if k.filter[i] == f {
			return k.entries[i].at, false, true
		}
		if !named {
			nameAt, named = k.entries[i].at, true
		}
	}
	k.push(text, pos, f)
	if named {
		return nameAt, true, true
	}

	return token.Position{}, false, false
}

// indexed reports whether the mapping that starts at base uses the index:
// it holds spillAt keys or more, and base fits mapKeyRef.base.
//
// A mapping whose keys start past math.MaxUint32 is scanned.
// That takes four billion open keys below it, whose entries alone need 128 GiB.
func (k *Set) indexed(base int) bool {
	return len(k.entries)-base >= spillAt && uint(base) <= math.MaxUint32
}

// push adds one key to the stack.
func (k *Set) push(text string, pos token.Position, f uint32) {
	k.filter = append(k.filter, f)
	k.entries = append(k.entries, keyEntry{text: text, at: pos})
}

// recordIndexed records a key of a mapping that holds spillAt keys or more,
// and calls spill when it holds exactly spillAt.
func (k *Set) recordIndexed(base int, text string, kind token.KeyKind, pos token.Position, f uint32) (token.Position, bool, bool) {
	if len(k.entries)-base == spillAt {
		k.spill(base)
	}

	ref := refAt(base, kind, text)
	if prev, defined := k.index[ref]; defined {
		return prev, false, true
	}
	var nameAt token.Position
	named := false
	if k.jsonNames {
		name := refAt(base, anyKind, text)
		if prev, defined := k.index[name]; defined {
			nameAt, named = prev, true
		} else {
			k.index[name] = pos
		}
	}
	k.index[ref] = pos
	k.push(text, pos, f)
	if named {
		return nameAt, true, true
	}

	return token.Position{}, false, false
}

// spill copies the keys of the mapping starting at base into the index, when the mapping reaches spillAt.
func (k *Set) spill(base int) {
	if k.index == nil {
		k.index = make(map[mapKeyRef]token.Position, spillAt*2)
	}
	for i := base; i < len(k.entries); i++ {
		ref := refAt(base, token.KeyKind(k.filter[i]), k.entries[i].text)
		if _, defined := k.index[ref]; !defined {
			k.index[ref] = k.entries[i].at
		}
		if !k.jsonNames {
			continue
		}
		name := refAt(base, anyKind, k.entries[i].text)
		if _, defined := k.index[name]; !defined {
			k.index[name] = k.entries[i].at
		}
	}
}
