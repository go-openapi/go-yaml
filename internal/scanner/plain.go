// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"encoding/binary"

	"github.com/go-openapi/go-yaml/internal/probe"
	"github.com/go-openapi/go-yaml/internal/scanner/swar"
)

// alnumFastPath enables the bulk skip.
// A differential test turns it off to read a document both ways.
//
// It is a variable and not a constant
// so that TestAlnumRunReadsWhatTheByteLoopReads can compare the two paths over the corpus.
// Nothing else writes it.
var alnumFastPath = true //nolint:gochecknoglobals // a test-only switch, read once per run

// isAlnum reports whether b is a letter or a digit.
// The bulk skip steps over these bytes.
func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// alnumRun returns the number of consecutive letters and digits at the cursor.
//
// A letter or a digit is not among the 25 characters scan has a case for,
// so it would append every byte of the run one at a time.
// [Scanner.takeAlnumRun] appends the whole run at once instead.
//
// A word with a byte over 0x7f ends the word-at-a-time loop, because the masks are only exact under 0x80.
// A multi-byte character counts as neither a letter nor a digit, so the byte loop below finishes the run.
func (s *Scanner) alnumRun(ctx *Context) int {
	raw := ctx.raw
	size := len(raw)
	i := ctx.idx

	for i+8 <= size {
		w := binary.LittleEndian.Uint64(raw[i:])
		if w&swar.HighBits != 0 {
			break
		}
		if m := ^(swar.LetterMask(w) | swar.DigitMask(w)) & swar.HighBits; m != 0 {
			return i + swar.FirstByte(m) - ctx.idx
		}
		i += 8
	}

	for i < size && isAlnum(raw[i]) {
		i++
	}

	return i - ctx.idx
}

// takeAlnumRun reads the n letters and digits at the cursor, as n turns of the character loop would.
//
// Each of those turns would call updateIndent, addBuf, addOriginBuf and progressColumn.
// takeAlnumRun replaces all four:
//
//   - addBuf appends the byte and moves notSpaceCharPos to the end of the buffer.
//     Its rule about leading whitespace does not apply, because the run holds no space or tab.
//   - addOriginBuf moves originEnd by one byte per character, as skipOrigin does for the whole run.
//     The run is ASCII, so a character is one byte.
//   - progressColumn moves the column and the index by one per character, also because the run is ASCII.
//   - updateIndent sets the indent state to Keep and returns, when isFirstCharAtLine is false.
//     Setting it once is the same as setting it n times.
//     The caller must check that the flag is false: a tab in the leading whitespace leaves it set,
//     so after such a "\t" the byte loop reads the next character.
func (s *Scanner) takeAlnumRun(ctx *Context, n int) {
	if probe.Enabled {
		probe.Count("scan.alnum.runs", 1)
		probe.Count("scan.alnum.bytes", int64(n))
		probe.Max("scan.alnum.longest", int64(n))
	}

	ctx.buf = append(ctx.buf, ctx.raw[ctx.idx:ctx.idx+n]...)
	ctx.notSpaceCharPos = len(ctx.buf)
	ctx.skipOrigin(n)
	s.progressASCII(ctx, n)
	s.indentState = IndentStateKeep
}
