// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"slices"

	"github.com/go-openapi/go-yaml/token"
)

// keyEndLine returns the line on which a key token ends.
//
// A plain scalar may span several lines, and its position records only where it starts,
// so the implicit-key rule needs its end line computed.
// Whitespace around the origin belongs to the neighboring tokens:
// counting a trailing newline would put the end line one too far.
func keyEndLine(tk *TapeToken) int {
	raw := tk.RawToken()
	if raw == nil {
		return tk.Line()
	}

	return int(raw.EndLine())
}

// closesFlowCollection reports whether tk ends a flow collection.
func closesFlowCollection(tk *TapeToken) bool {
	return tk.Type() == token.MappingEndType || tk.Type() == token.SequenceEndType
}

// flowCollectionStart returns the index in ret where the flow collection ending at its last token begins,
// so the caller can take the whole collection as a mapping key.
// It returns -1 when the brackets do not balance.
func flowCollectionStart(ret []*TapeToken) int {
	var depth int
	for i, r := range slices.Backward(ret) {
		if r.GroupType() != TokenGroupNone {
			// A group is balanced within itself, and returns the type of its first token.
			// Without this test, a key already grouped as "[b]: d" would count as one more '[' with no ']' to match it.
			continue
		}
		switch r.Type() {
		case token.MappingEndType, token.SequenceEndType:
			depth++
		case token.MappingStartType, token.SequenceStartType:
			depth--
			if depth == 0 {
				return i
			}
		default:
			// nothing to do
		}
	}

	return -1
}

// withKeyProperties returns the index of the first anchor or tag written in front of the key that starts at start.
// It takes those on the key's line, or on any line where inFlow is true.
//
// These properties belong to the key, not to the mapping:
// the anchor of "&k [a, b]: v" names the sequence used as the key.
// If the key left the anchor out, it would name the mapping the entry belongs to,
// or give that mapping a second anchor when it already has one.
//
// In block context "&k" over "[a, b]: v" anchors the mapping, so the line decides.
// Inside a flow collection, a property belongs to the next node, whatever its line.
func withKeyProperties(ret []*TapeToken, start int, inFlow bool) int {
	for start > 0 && (inFlow || ret[start-1].Line() == ret[start].Line()) {
		if !isProperty(ret[start-1]) {
			break
		}
		start--
	}

	return start
}

// isProperty reports whether tk is an anchor with its name, or a tag, joined to no node.
func isProperty(tk *TapeToken) bool {
	return tk.GroupType() == TokenGroupAnchorName || tk.Type() == token.TagType
}

// precedesAbsentKey reports whether a ':' right after tk has no key.
// This holds for punctuation that cannot be a key and does not close a collection.
//
// It returns false for '}' and ']', because a ':' after them has a key: the collection they close.
// keyBefore takes that collection whole, with closesFlowCollection.
func precedesAbsentKey(tk *TapeToken) bool {
	switch tk.Type() {
	case token.CollectEntryType,
		token.MappingStartType,
		token.SequenceStartType,
		token.SequenceEntryType,
		token.MappingValueType,
		token.DirectiveType,
		token.DocumentHeaderType,
		token.DocumentEndType:
		return true
	default:
		return false
	}
}

// implicitNullKeyToken returns a null token for an absent mapping key, positioned where its ':' stands.
func (g *Grouper) implicitNullKeyToken(colon *TapeToken) *TapeToken {
	pos := colon.RawToken().Position
	tk := token.New("null", "null", pos)
	tk.Type = token.ImplicitNullType

	wrapped := g.token(colon.Seq())
	wrapped.raw = *tk

	return wrapped
}

// isFlowType reports whether tk is punctuation that a tag cannot be grouped with.
// Such a token belongs to the collection around the tag, and is not the node the tag applies to.
//
// The list includes the two closers and the ',':
// "[!]" is the non-specific tag on the empty node, followed by the closer.
// If the tag were grouped with the ']', the sequence would run to the end of the stream looking for it.
func isFlowType(tk *TapeToken) bool {
	typ := tk.Type()
	return typ == token.MappingStartType ||
		typ == token.MappingEndType ||
		typ == token.SequenceStartType ||
		typ == token.SequenceEndType ||
		typ == token.SequenceEntryType ||
		typ == token.CollectEntryType
}
