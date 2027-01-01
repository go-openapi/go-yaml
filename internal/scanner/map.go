// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"github.com/go-openapi/go-yaml/token"
)

func (s *Scanner) scanMapDelim(ctx *Context) (bool, error) {
	nc := ctx.nextChar()
	if s.inAnchorName(':') {
		// A ':' straight after an anchor's or an alias's name is part of the name: "{&a: b}" anchors a node named "a:".
		return false, nil
	}
	if nc != ' ' && nc != '\t' && !isNewLineChar(nc) && !ctx.isEOS() {
		// No separation follows this ':', so it delimits a pair only where the spec allows an adjacent value:
		// after a JSON-like key, or where the value is absent and the next character closes the entry.
		if !s.isFlowMode() || (!isFlowIndicator(nc) && !ctx.followsJSONLikeKey()) {
			return false, nil
		}
	}
	if s.startedFlowMapNum > 0 && nc == '/' {
		// This is text such as "http://".
		return false, nil
	}

	if s.tabStandsWhereAnEntryNeedsIndent(ctx) && !s.isFlowMode() {
		// s-indent(n) introduces a block mapping entry and is only spaces,
		// so the entry cannot follow a tab in the indentation.
		// A tab is separation, so it is allowed in the same place before a flow node or a scalar:
		// "\t{}" is a document and "\tfoo: 1" is not.
		// It is also allowed inside a flow collection, hence the isFlowMode test: every oracle reads "{\ta: 1}".
		invalidMsg := "a tab cannot stand for the indentation a mapping entry needs"
		invalidTk := token.Invalid(ctx.origin(), s.pos())
		s.progressColumn(ctx, 1)

		return false, ErrInvalidToken(invalidMsg, invalidTk)
	}

	// mapping value
	tk, ok := s.bufferedToken(ctx)
	last := ctx.lastContentToken()

	switch {
	case ok:
		// A property before the key belongs to the entry,
		// so measure the lines below from the '&' or the '!' and not from the key.
		// Measured from the key, "&a a: >-" over " x" would put the level at column 4,
		// and the content in column 2 would read as a dedent.
		// The block scalar would be empty, and the parser would reject its content as a node of its own.
		col := int(tk.Position.Column)
		if start := ctx.keyPropertyColumnOn(int(tk.Position.Line)); start != 0 && start < col {
			col = start
		}
		s.lastDelimColumn = col
		ctx.addTokenValue(tk)

	case last == nil || int(last.Position.Line) != s.line:
		// No content comes before this ':' on its line, so the key is above it, after a '?'.
		// Measure the value from the column of the ':', which is the column of the entry.
		// The column of the key's content, often that of a sequence entry, would cut a block scalar short:
		// the value's own lines would read as not indented past the key.
		//
		// Test this case before the default one, because of quoted keys.
		// In "? \"a\"" over ": >-" over "  x", the default case would put the level at the quote, in column 3,
		// so the block scalar's content in the same column would end the scalar instead of starting it.
		// The key's column does not give the value's column when the two are on different lines.
		s.lastDelimColumn = s.column

	default:
		col := ctx.keyStartColumn()
		if col == 0 {
			// The entry has no key: in "- : x" the ':' comes right after the '-', which is not a content token.
			// Use the column of the ':'.
			// From the column of the '-', a block scalar's indentation indicator would count from there:
			// "- : |1" over "   x" would read "  x" where every oracle reads "x",
			// and each rendering would add the entry's indentation again.
			col = s.column
		}
		// The buffer is empty because the key has already been cut into tokens:
		// it is quoted, or it is an empty scalar with an anchor, an alias or a tag.
		// Measure the following lines from the start of the key: for "&a :" that is the '&' and not the name after it.
		s.lastDelimColumn = col
	}

	ctx.addTokenValue(token.MakeMappingValue(s.pos()))
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true, nil
}

func (s *Scanner) scanMapKey(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('?') {
		// After '&' or '*', a '?' is the name's first character: "&? x" anchors x under the name "?".
		return false, nil
	}

	// c-l-block-map-explicit-key is "?" followed by s-l+block-indented,
	// and a space or a line break may separate the two.
	// So a '?' at the end of its line, or at the end of the stream, starts an entry whose key is the empty node.
	switch nc := ctx.nextChar(); nc {
	case ' ', '\t', '\n', '\r', rune(0):
	default:
		return false, nil
	}

	if s.tabStandsWhereAnEntryNeedsIndent(ctx) && !s.isFlowMode() {
		// As in scanMapDelim, s-indent(n) introduces the block mapping entry that the "?" starts, and is only spaces.
		// So "\t?" and " \t? a" are errors, while "[\t? a]" is a valid flow pair.
		invalidTk := token.Invalid(ctx.origin(), s.pos())
		s.progressColumn(ctx, 1)

		return false, ErrInvalidToken("a tab cannot stand for the indentation a mapping entry needs", invalidTk)
	}

	tk := token.MakeMappingKey(s.pos())
	s.lastDelimColumn = int(tk.Position.Column)
	ctx.addTokenValue(tk)
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true, nil
}

// isFlowIndicator reports whether c ends an entry of a flow collection.
//
// A plain scalar in a flow collection cannot hold such a character, so a ':' before one ends the key:
// "{a:}" is the pair a and null.
func isFlowIndicator(c rune) bool {
	return c == ',' || c == '}' || c == ']'
}
