// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"encoding/binary"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/internal/scanner/swar"
)

func (s *Scanner) scanWhiteSpace(ctx *Context) bool {
	if ctx.isMultiLine() {
		return false
	}
	if !s.isAnchor && !s.isDirective && !s.isAlias && !s.isFirstCharAtLine {
		return false
	}

	if s.isFirstCharAtLine {
		// This is the start of a line, so take the whole run of indentation at once.
		// Each space in the run adds one to the column, the offset, the indentation and the token's text.
		//
		// updateIndent has already counted the first space in the main loop,
		// so add one less than the length of the run.
		if n := s.indentRun(ctx); n > 1 {
			ctx.skipOrigin(n)
			s.progressASCII(ctx, n)
			s.indentNum += n - 1

			return true
		}

		s.progressColumn(ctx, 1)
		ctx.addOriginBuf(' ')

		return true
	}
	if s.isDirective {
		s.addBufferedTokenIfExists(ctx)
		s.progressColumn(ctx, 1)
		ctx.addOriginBuf(' ')

		return true
	}

	s.endsProperty(ctx)

	return true
}

// endsProperty cuts the current token and closes an anchor or an alias,
// as s-white does between a node property and the node.
//
// s-separate-in-line is s-white+, and s-white is a space or a tab, so scan calls endsProperty for both.
// If the tab did not close the property,
// "a: &x\ty" would keep the anchor and the value in one buffer and cut the anchor "xy", losing the value.
// All three oracles read that document as {a: y}.
//
// A flow indicator also ends a name, so the flow scans call endsProperty too.
// If they only cut the token, isAlias would stay set after the ',' of "[*m,b: c]".
// The ':' after the "b" would then read as a character of a name,
// and the parser would reject the pair with "a flow sequence needs ',' or ']' after an entry".
func (s *Scanner) endsProperty(ctx *Context) {
	s.addBufferedTokenIfExists(ctx)
	s.isAnchor = false
	s.isAlias = false
}

func (s *Scanner) scanNewLine(ctx *Context, c rune) {
	if len(ctx.buf) > 0 && !s.hasSavedPos {
		buffered := ctx.bufferedSrc()
		// The cursor is on the line break, after any blanks that end the line,
		// and bufferedSrc leaves those blanks out.
		// Add them when counting back:
		// with len(buffered) alone, "a: 1   \n" would put the 1 at column 7 instead of column 4.
		//
		// Context.bufferedToken corrects the offset later, when it finds the value in the source.
		// Nothing corrects the column, so compute it here.
		blanks := ctx.trailingBlankColumns()
		s.savedPos = s.pos()
		s.savedPos.Column -= posInt(utf8.RuneCount(buffered) + blanks)
		s.savedPos.SetOffset(s.savedPos.Offset() - len(buffered))
		s.hasSavedPos = true
	}

	// In the following case, the buffer ends with two unnecessary spaces.
	// removeRightSpaceFromBuf removes them.
	// ---
	// a:[space][space]
	//   b: c
	ctx.removeRightSpaceFromBuf()

	// A CR followed by LF is normalized to LF, as YAML 1.2 requires:
	// "Line breaks inside scalar content must be normalized by the YAML processor.
	// Each such line break must be parsed into a single line feed character."
	// "Outside scalar content, YAML allows any line break to be used to terminate lines."
	// See https://yaml.org/spec/1.2/spec.html.
	//
	// Cut the token before the break, so that it ends where its text does:
	// before the '\r' of a CR LF, as before a '\n'.
	// If it were cut after the '\r', "a\r\n" would span "a\r", where "a\n" spans "a".
	// The origin is a slice of the source, so add the '\r' to it only after the cut, in order.
	crlf := c == '\r' && ctx.nextChar() == '\n'
	endsTheSource := ctx.isEOS()
	if crlf {
		endsTheSource = ctx.idx+2 >= ctx.size
	}
	if endsTheSource || s.isAnchor || s.isAlias || s.isDirective {
		s.addBufferedTokenIfExists(ctx)
	}

	if crlf {
		ctx.addOriginBuf('\r')
		s.progress(ctx, 1)
		c = '\n'
	}

	if ctx.existsBuffer() && s.isFirstCharAtLine {
		if ctx.buf[len(ctx.buf)-1] == ' ' {
			ctx.buf[len(ctx.buf)-1] = '\n'
		} else {
			ctx.buf = append(ctx.buf, '\n')
		}
	} else {
		ctx.addBuf(' ')
	}

	ctx.addOriginBuf(c)
	s.progressLine(ctx)
}

// scanTab handles a tab at the start of a line, where it cannot be indentation.
//
// It reports whether it consumed the character.
func (s *Scanner) scanTab(ctx *Context, c rune) (bool, error) {
	if s.startedFlowSequenceNum > 0 || s.startedFlowMapNum > 0 {
		// A tab is allowed in a flow collection.
		return false, nil
	}

	if !s.isFirstCharAtLine {
		return false, nil
	}

	if _, blank := lineIndent(ctx.src[ctx.idx:]); blank || opensComment(ctx.src[ctx.idx:]) {
		// Only the end of the line or a comment follows the tab.
		// A line holding only whitespace is a blank line, whatever its whitespace, and indents nothing:
		// it separates the entries around it and belongs to neither.
		//
		// A comment line is l-comment, s-separate-in-line c-nb-comment-text,
		// and s-separate-in-line is s-white+, which includes a tab.
		// Rejecting the tab as indentation would make "a: 1" over "\t# c" over "b: 2" an error,
		// while "a: 1" over "  \t# c" is valid, because the tab case of the scan loop reads that tab as separation.
		//
		// In leading whitespace the tab adds one column to indentNum, as it does in the tab case of the scan loop.
		// Without that, indentNum would be one short of the column after the spaces in "\t  # c".
		ctx.addOriginBuf(c)
		s.indentNum++
		s.progressColumn(ctx, 1)

		return true, nil
	}

	return false, s.refuse(ctx, c, "found character '\t' that cannot start any token")
}

// These constants tune the fast scan of blanks.
// After 4 leading blanks, assume a deeply indented zone and scan the indentation with SWAR.
const (
	// indentProbe is the number of spaces to count one at a time before starting the word scan.
	indentProbe = 4
	// indentEager is the indentation from which later lines skip the probe.
	indentEager = 4
)

// indentRun returns the number of spaces at the cursor, at the start of a line.
// It returns 0 where the scan must continue one character at a time.
//
// updateIndent has already counted this space and the column has not moved for it yet,
// so indentNum and column are equal at the start of a line.
// Where they differ, code that never calls updateIndent has already read characters on this line,
// such as a block scalar's content, or a quoted scalar that spans a break.
// Adding the same count to both would then be wrong.
func (s *Scanner) indentRun(ctx *Context) int {
	if s.indentNum != s.column {
		return 0
	}

	raw := ctx.raw
	i := ctx.idx
	if !s.deepIndent {
		probe := min(i+indentProbe, len(raw))
		for ; i < probe; i++ {
			if raw[i] != ' ' {
				return i - ctx.idx
			}
		}
	}

	// Continue eight bytes at a time:
	// the run is longer than the probe, or the document has already had a deeply indented line.
	for i+8 <= len(raw) {
		w := binary.LittleEndian.Uint64(raw[i:])
		if m := swar.SpaceMask(w); m != 0 {
			return i + swar.FirstByte(m) - ctx.idx
		}
		i += 8
	}

	for i < len(raw) && raw[i] == ' ' {
		i++
	}

	return i - ctx.idx
}

func isNewLineChar(c rune) bool {
	return c == '\n' || c == '\r'
}
