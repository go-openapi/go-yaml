// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

const (
	startDocMarker    = "---"
	endDocMarker      = "..."
	startDocMarkerLen = len(startDocMarker)
	endDocMarkerLen   = len(endDocMarker)
)

func (s *Scanner) validateDocumentSeparatorMarker(ctx *Context, src string) error {
	if foundDocumentSeparatorMarker(src) {
		return ErrInvalidToken("a quoted scalar cannot hold a '---' or '...' line", token.Invalid(ctx.origin(), s.pos()))
	}

	return nil
}

// foundDocumentSeparatorMarker reports whether src starts with a "---" or "..." marker,
// which a blank, a line break or the end of src must follow.
func foundDocumentSeparatorMarker(src string) bool {
	if !strings.HasPrefix(src, startDocMarker) && !strings.HasPrefix(src, endDocMarker) {
		return false
	}

	rest := src[startDocMarkerLen:]
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)

	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}

// scanDocumentStart reads the "---" that opens a document, and returns false for a "-" that is not part of a marker.
//
// Keep the three guards below as three statements.
// Joining them into one "||",
// with the same short-circuit order, measured +1.25% on BenchmarkScannerNextToken/nested-1000 (p=0.004, n=10):
// scan calls this on every '-', so a sequence-heavy document runs it once per entry.
func (s *Scanner) scanDocumentStart(ctx *Context) bool {
	if s.indentNum != 0 {
		return false
	}
	if s.column != 1 {
		return false
	}
	if ctx.repeatNum('-') != startDocMarkerLen {
		return false
	}
	if ctx.size > ctx.idx+startDocMarkerLen {
		c := ctx.src[ctx.idx+startDocMarkerLen]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return false
		}
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addTokenValue(token.MakeDocumentHeader(ctx.origin()+startDocMarker, s.pos()))
	s.directivesOpen = false
	s.progressColumn(ctx, startDocMarkerLen)
	ctx.clear()
	s.clearState()

	return true
}

// scanDocumentEnd reads the "..." that closes a document, and returns false for dots that start a plain scalar.
//
// The guards match [Scanner.scanDocumentStart]:
// column 1, no indentation, exactly three dots, and a space, a tab, a line break or the end of the source after them.
// The last guard makes "...x" and "...: 1" read as plain scalars, as "---x" and "---: 1" do.
// Without it, "...x" scans as a marker and a string, and "...: 1" loses the key "...".
// foundDocumentSeparatorMarker applies the same rule to both markers.
//
// The two markers differ in what may follow on the line.
// "--- x" opens a document whose content is "x".
// "... x" is an error, because YAML 1.2.2 section 9.1.2 allows only comments after a suffix.
// The scanner reads both as a marker and a string,
// and the parser rejects the second with "a '...' line must hold nothing after the marker".
func (s *Scanner) scanDocumentEnd(ctx *Context) bool {
	if s.indentNum != 0 {
		return false
	}
	if s.column != 1 {
		return false
	}
	if ctx.repeatNum('.') != startDocMarkerLen {
		return false
	}
	if ctx.size > ctx.idx+startDocMarkerLen {
		c := ctx.src[ctx.idx+startDocMarkerLen]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return false
		}
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addTokenValue(token.MakeDocumentEnd(ctx.origin()+endDocMarker, s.pos()))
	s.progressColumn(ctx, endDocMarkerLen)
	ctx.clear()
	// A "..." closes the document, so clear the state, as scanDocumentStart does for a "---".
	// If lastDelimColumn kept its value, the next document would measure a block scalar's content against it:
	// "a: 1" over "..." over "&a1 |2-" over "   x" would read " x" instead of "  x".
	// This shows only with a property before the header, since a header at column 1 sets lastDelimColumn to 0.
	s.clearState()

	return true
}
