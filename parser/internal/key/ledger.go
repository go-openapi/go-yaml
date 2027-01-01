// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package key finds a mapping key that a document has already used.
//
// [Set] holds the keys of every mapping open at one point in a parse,
// and finds a repeat by scanning the keys of the innermost mapping.
// [Ledger] combines a Set with the mapping nodes being built,
// and records a repeat on its mapping as an [ast.DuplicateKey].
//
// The caller names the keys: it passes a name and a [token.KeyKind].
// YAML 1.2.2 section 3.2.1.1 makes two keys equal when they resolve to the same node,
// so the kind is part of the identity.
package key

import (
	"fmt"
	"slices"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/internal/probe"
	"github.com/go-openapi/go-yaml/token"
)

// Ledger finds a key that a mapping has already used, and records the repeat on that mapping.
//
// One Ledger serves the whole parse.
// A mapping adds its keys as it is read and drops them when it closes,
// so the Ledger grows to the largest number of keys open at once, and then allocates nothing more for them.
//
// The parser names the keys, in parser/keys.go.
// Its mapKeyIdentity and builtKeyIdentity read the anchor table, and name an alias key from the identity of its anchor.
// The Ledger receives a name and finds whether the mapping has used it.
//
// Edit parser/keys.go and the Ledger together.
// A fix to the naming that is not carried over to the Ledger silently drops a value.
type Ledger struct {
	// keys records the position where each key was first written, and not its node.
	// A node holds its token, so keeping the node would keep a token
	// for every key of every open mapping until the mapping closes.
	// A mapping of 5,000 keys costs 5,000 positions of 16 bytes here, and no token.
	keys Set

	// probeBases holds the base each key of keys.entries was recorded under.
	// checkStackTail uses it to check that a scan from base reads the keys of one mapping only.
	// It is filled only under probe.Enabled, a constant that is false in a normal build.
	probeBases []int

	// openMaps holds every open mapping, innermost last,
	// so that a repeated key is recorded on its mapping as it is read.
	// Its length follows the document's nesting and not its width.
	openMaps []openMap
	// builtKeys maps, for each open mapping, the identity of every key not named by a single token
	// to the position where it was first written.
	// It is pushed and popped together with openMaps.
	builtKeys []map[string]token.Position

	// allowRepeats marks each repeat [ast.DuplicateKey.Allowed]. The parser
	// sets it from its WithAllowDuplicateMapKey option.
	allowRepeats bool
	// jsonNames marks each repeat by name alone [ast.DuplicateKey.JSONNameOnly]
	// as well as NameOnly. The parser sets it from its WithJSONCompatible
	// option. See UseJSONNames.
	jsonNames bool

	// orderedMaps holds one key set for each "!!omap" being read, innermost last, with the tagged sequence.
	// Each entry of an ordered map is a mapping with one key.
	// Every entry's key is also recorded here, and a repeat across entries is recorded on the sequence.
	orderedMaps []orderedMapScope
	// pending is one plus the index in orderedMaps of the "!!omap" whose entry is about to be read, and 0 for none.
	// pendingIndex is the index of that entry in the sequence.
	// The next mapping to open takes both.
	pending      int
	pendingIndex int
	// pendingMerge is true when a "<<" in that entry set the mark.
	// The value of the "<<" is then one more source of the entry's key.
	// If that value is a sequence, each of its mappings receives the mark.
	// See RecordMergeOnce.
	pendingMerge bool
	// expectOrderedMap marks the next sequence to open as tagged "!!omap".
	// A mapping that opens first clears it, so in "!!omap {a: [1]}" the "[1]" is not an ordered map.
	expectOrderedMap bool
}

// ExpectOrderedMap marks the next sequence to open as tagged "!!omap".
//
// An anchor may come between the tag and the sequence, as in "!!omap &a [{x: 1}]".
func (l *Ledger) ExpectOrderedMap() { l.expectOrderedMap = true }

// TakeOrderedMap reports whether the sequence now opening is tagged "!!omap", and clears the mark.
func (l *Ledger) TakeOrderedMap() bool {
	expected := l.expectOrderedMap
	l.expectOrderedMap = false

	return expected
}

// openMap is one mapping being read.
//
// When the mapping is a direct entry of an "!!omap",
// entryOf is the index of the "!!omap" in orderedMaps and entryIndex the index of the entry in the sequence.
// Otherwise entryOf is -1.
type openMap struct {
	node       *ast.MappingNode
	entryOf    int
	entryIndex int
}

// orderedMapScope is one "!!omap" being read,
// with the keys of its entries so far and the sequence to record a repeat on.
type orderedMapScope struct {
	keys *Set
	seq  *ast.SequenceNode
	// entry is the index of the current entry, and entryKeys the keys it has recorded.
	// An entry may write its one key more than once: its own and a merged one, or from two mappings of a "<<" sequence.
	// This is not a repeat across entries.
	entry     int
	entryKeys []entryKey
}

type entryKey struct {
	text string
	kind token.KeyKind
}

// Mark identifies the "!!omap" entry that holds a "<<".
//
// [Ledger.MergeSequence] returns it for the sequence under the "<<",
// and [Ledger.Remark] applies it to each of its mappings.
type Mark struct {
	scope, index int
}

// OpenOrderedMap starts the key set of the "!!omap" sequence seq, and returns a func that ends it.
//
// Call it before reading the entries.
//
// YAML 1.2.2 section 3.2.1.1 requires the keys of an ordered map to be unique, like those of a mapping.
// The keys are in separate entries,
// so a repeat across them is recorded on the sequence, in [ast.SequenceNode.Duplicates],
// with the index of the entry that repeats the key.
// Every load reads that record.
func (l *Ledger) OpenOrderedMap(seq *ast.SequenceNode) func() {
	keys := &Set{}
	keys.UseJSONNames(l.keys.jsonNames)
	l.orderedMaps = append(l.orderedMaps, orderedMapScope{keys: keys, seq: seq, entry: -1})

	return func() {
		l.orderedMaps = l.orderedMaps[:len(l.orderedMaps)-1]
		l.pending = 0
	}
}

// MarkEntry marks the next mapping to open as the entry at index of the innermost "!!omap".
func (l *Ledger) MarkEntry(index int) {
	l.pending, l.pendingIndex, l.pendingMerge = len(l.orderedMaps), index, false
}

// UnmarkEntry clears a mark that no mapping took, because the entry is not a mapping or a sequence opens inside it.
func (l *Ledger) UnmarkEntry() { l.pending, l.pendingMerge = 0, false }

// MergeSequence returns the mark set by a "<<" when the sequence now opening is its value, and false otherwise.
//
// Each mapping of the sequence is one more source of the entry's key.
// Pass the mark to [Ledger.Remark] before each element.
func (l *Ledger) MergeSequence() (Mark, bool) {
	if l.pending == 0 || !l.pendingMerge {
		return Mark{}, false
	}

	return Mark{scope: l.pending, index: l.pendingIndex}, true
}

// Remark marks the next mapping to open as a source of the key of entry m.
func (l *Ledger) Remark(m Mark) { l.pending, l.pendingIndex, l.pendingMerge = m.scope, m.index, true }

// RecordEntry records text as the key of the "!!omap" entry marked by [Ledger.MarkEntry].
//
// Use it for an entry written as an alias to a one-entry mapping, which opens no mapping of its own.
// The parser names the key from the identity recorded for the anchor.
func (l *Ledger) RecordEntry(text string, kind token.KeyKind, pos token.Position) {
	if l.pending > 0 {
		l.recordInOrderedMap(&l.orderedMaps[l.pending-1], text, kind, pos, l.pendingIndex)
	}
}

// AllowRepeats marks every repeat recorded from now on as allowed,
// so a load keeps one of the entries instead of rejecting the document.
func (l *Ledger) AllowRepeats(on bool) { l.allowRepeats = on }

// Base returns the index of the first key of the mapping now opening.
func (l *Ledger) Base() int { return l.keys.Base() }

// Holds reports whether the mapping starting at base has written a key named text.
//
// It compares names and not kinds: see [Set.Holds].
func (l *Ledger) Holds(base int, text string) bool { return l.keys.Holds(base, text) }

// UseJSONNames makes the Ledger compare keys by name as well as by node.
//
// It records two keys that differ as nodes but share a name with [ast.DuplicateKey.NameOnly]:
// "1: a" and "\"1\": b" are two YAML keys with one name, and a reader that keys its entries by name holds only one.
// The Ledger compares by name whatever the value of on.
// When on is true, it also sets [ast.DuplicateKey.JSONNameOnly] on such a repeat, which every reader rejects.
// The parser passes the value of its WithJSONCompatible option.
func (l *Ledger) UseJSONNames(on bool) {
	l.jsonNames = on
	l.keys.UseJSONNames(true)
}

// InMapping reports whether a mapping is being read.
func (l *Ledger) InMapping() bool { return len(l.builtKeys) > 0 }

// Record records text, written at pos, as a key of the mapping starting at base.
//
// For a repeat, it returns the position where text was first written,
// whether the two keys share only their name and not their node, and true.
// It returns false last when the mapping had not used the key.
func (l *Ledger) Record(base int, text string, kind token.KeyKind, pos token.Position) (token.Position, bool, bool) {
	if probe.Enabled {
		l.checkStackTail(base)
	}

	return l.keys.Record(base, text, kind, pos)
}

// RecordOnce records text as a key of the mapping starting at base, and a repeat on the node of the innermost mapping.
func (l *Ledger) RecordOnce(base int, text string, kind token.KeyKind, pos token.Position) {
	first, nameOnly, defined := l.Record(base, text, kind, pos)
	if defined {
		l.noteDuplicate(l.repeat(text, pos, first, nameOnly))
		if !nameOnly {
			return
		}
		// A repeat by name alone is still a distinct key, so record it for the "!!omap" entry too.
	}

	n := len(l.openMaps)
	if n == 0 || l.openMaps[n-1].entryOf < 0 {
		return
	}
	top := l.openMaps[n-1]
	l.recordInOrderedMap(&l.orderedMaps[top.entryOf], text, kind, pos, top.entryIndex)
}

// RecordMergeOnce records a "<<" as a key of the mapping starting at base, and a repeat as RecordOnce does.
//
// A "<<" is not the key of an "!!omap" entry: the entry's key comes from the mapping that the "<<" merges.
// So when the mapping is an entry, RecordMergeOnce does not record the "<<" among the ordered map's keys,
// and marks the next mapping to open as one more source of the entry's key.
// If the value of the "<<" is an alias, the parser records it through [Ledger.RecordEntry].
// It calls [Ledger.UnmarkEntry] once the value is read.
func (l *Ledger) RecordMergeOnce(base int, text string, kind token.KeyKind, pos token.Position) {
	first, nameOnly, defined := l.Record(base, text, kind, pos)
	if defined {
		l.noteDuplicate(l.repeat(text, pos, first, nameOnly))

		return
	}

	n := len(l.openMaps)
	if n == 0 || l.openMaps[n-1].entryOf < 0 {
		return
	}
	top := l.openMaps[n-1]
	l.pending, l.pendingIndex, l.pendingMerge = top.entryOf+1, top.entryIndex, true
}

// RecordBuilt records identity as a key of the innermost mapping, and a repeat under the name that display returns.
//
// It calls display for a repeat only, because the cost of rendering a key grows with its length.
// For keys nested in one another, rendering each of them reads the innermost one once per level.
//
// Call it only when InMapping returns true: it writes to the innermost mapping's map.
func (l *Ledger) RecordBuilt(identity string, display func() string, pos token.Position) {
	top := len(l.builtKeys) - 1
	if first, repeated := l.builtKeys[top][identity]; repeated {
		l.noteDuplicate(ast.DuplicateKey{Name: display(), At: pos, FirstAt: first})

		return
	}

	if l.builtKeys[top] == nil {
		l.builtKeys[top] = make(map[string]token.Position, 4)
	}
	l.builtKeys[top][identity] = pos
}

// Close drops the keys of the mapping that started at base.
func (l *Ledger) Close(base int) {
	if probe.Enabled {
		l.probeBases = l.probeBases[:min(base, len(l.probeBases))]
	}
	l.keys.Close(base)
}

// Open records node as the innermost mapping, and returns a func that removes it.
func (l *Ledger) Open(node *ast.MappingNode) func() {
	l.openMaps = append(l.openMaps, openMap{node: node, entryOf: l.pending - 1, entryIndex: l.pendingIndex})
	l.builtKeys = append(l.builtKeys, nil)
	l.pending, l.pendingMerge = 0, false
	l.expectOrderedMap = false

	return func() {
		l.openMaps = l.openMaps[:len(l.openMaps)-1]
		l.builtKeys = l.builtKeys[:len(l.builtKeys)-1]
	}
}

// Reset drops every key and every open mapping, and keeps the Ledger's capacity.
//
// A parse that stops on an error leaves mappings open, so call Reset before the Ledger reads another stream.
func (l *Ledger) Reset() {
	l.keys.Reset()
	clear(l.openMaps[:cap(l.openMaps)])
	clear(l.builtKeys[:cap(l.builtKeys)])
	l.probeBases = l.probeBases[:0]
	l.openMaps = l.openMaps[:0]
	l.builtKeys = l.builtKeys[:0]
	clear(l.orderedMaps[:cap(l.orderedMaps)])
	l.orderedMaps = l.orderedMaps[:0]
	l.pending, l.pendingMerge = 0, false
	l.expectOrderedMap = false
}

// recordInOrderedMap records a key of the entry at index of scope, and a repeat on the sequence of scope.
func (l *Ledger) recordInOrderedMap(scope *orderedMapScope, text string, kind token.KeyKind, pos token.Position, index int) {
	if index != scope.entry {
		scope.entry, scope.entryKeys = index, scope.entryKeys[:0]
	}
	written := entryKey{text: text, kind: kind}
	if slices.Contains(scope.entryKeys, written) {
		return
	}
	scope.entryKeys = append(scope.entryKeys, written)

	first, nameOnly, defined := scope.keys.Record(0, text, kind, pos)
	if !defined || scope.seq == nil {
		return
	}
	dup := l.repeat(text, pos, first, nameOnly)
	dup.Index, dup.Allowed = index, l.allowRepeats
	scope.seq.Duplicates = append(scope.seq.Duplicates, dup)
}

// repeat returns the record of a key named text, repeated at pos and first written at first.
func (l *Ledger) repeat(text string, pos, first token.Position, nameOnly bool) ast.DuplicateKey {
	return ast.DuplicateKey{
		Name: text, At: pos, FirstAt: first, NameOnly: nameOnly, JSONNameOnly: nameOnly && l.jsonNames,
	}
}

// noteDuplicate records dup on the innermost open mapping.
func (l *Ledger) noteDuplicate(dup ast.DuplicateKey) {
	dup.Allowed = l.allowRepeats
	if n := len(l.openMaps); n > 0 {
		l.openMaps[n-1].node.Duplicates = append(l.openMaps[n-1].node.Duplicates, dup)
	}
}

// checkStackTail checks that the keys from base on all belong to the mapping that starts at base.
//
// Mappings nest, so a mapping records keys only while it is the innermost one:
// an outer mapping's next key comes after the inner mapping closes.
// The keys from base on are then those of one mapping,
// and Set.Record finds a duplicate by scanning them, without an index shared by every open mapping.
//
// The entries do not store their base, which the scan does not need.
// probeBases stores it for this check.
//
// This check must never fail.
// A failure means that an outer mapping recorded a key above an inner mapping's keys,
// and Ledger.Close would then drop a key the outer mapping still needs.
// Set.Record depends on it.
func (l *Ledger) checkStackTail(base int) {
	// A repeated key adds no entry, so probeBases can be one longer than the stack.
	// Trim it before reading either.
	l.probeBases = l.probeBases[:min(len(l.probeBases), len(l.keys.entries))]

	held := true
	for i := base; i < len(l.probeBases); i++ {
		if l.probeBases[i] == base {
			continue
		}
		at, was, text := i, l.probeBases[i], l.keys.entries[i].text
		probe.Check("mapkey.stackTailIsOneMapping", false, func() string {
			return fmt.Sprintf("key %q at %d was recorded under mapping %d, recording now for %d",
				text, at, was, base)
		})
		held = false

		break
	}
	if held {
		probe.Check("mapkey.stackTailIsOneMapping", true, nil)
	}

	l.probeBases = append(l.probeBases, base)
}
