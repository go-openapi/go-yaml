// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-openapi/go-yaml/token"
)

// maxSourceLen is the length of the longest source the scanner reads:
// 1 TiB less one byte, or math.MaxInt on a 32-bit build.
//
// [token.Position] packs the offset in [token.OffsetBits].
// The largest offset is one past the last byte,
// which equals the length of the source, so the length must fit those bits.
//
// Lines and columns are int32, which a source over 2 GiB can exceed.
// [lineLimits] rejects such a source, and an indent too wide for [token.IndentBits], in a second check.
const maxSourceLen = min(1<<token.OffsetBits, math.MaxInt+1) - 1

// lineLimits holds the limits on the lines of a source, so that every position in it fits a [token.Position].
//
// A column is at most one past the last byte of its line, and an indent counts the blanks at the start of the line.
// So the length of a line bounds its column and its indent.
// The number of line breaks bounds the line number.
//
// The limits are fields so that a test can check each of them exactly, with a source of a few bytes.
type lineLimits struct {
	// indent is the maximum number of blanks at the start of a line.
	indent int
	// width is the maximum length of a line in bytes, without its break.
	width int
	// breaks is the maximum number of line breaks in a source.
	breaks int
}

// sourceLines holds the limits that [token.Position] sets.
var sourceLines = lineLimits{
	indent: 1<<token.IndentBits - 1,
	width:  math.MaxInt32 - 1,
	breaks: math.MaxInt32 - 1,
}

// check returns an error if a line of text passes the limits.
//
// It returns at once for a source no longer than the smallest limit, which is every source under 16 MiB.
// A longer one costs a strings.IndexByte for each line, and a closer look only at lines longer than the indent limit.
// It counts the breaks only when the source is longer than the break limit.
func (l lineLimits) check(text string) error {
	if len(text) <= min(l.indent, l.width) {
		return nil
	}
	if len(text) > l.breaks {
		breaks := strings.Count(text, "\n") + strings.Count(text, "\r") - strings.Count(text, "\r\n")
		if breaks > l.breaks {
			return sourceRefusal(fmt.Sprintf("a source must hold at most %d line breaks, and this one holds %d",
				l.breaks, breaks))
		}
	}

	long := min(l.indent, l.width)
	for from := 0; from < len(text); {
		end := strings.IndexByte(text[from:], '\n')
		if end < 0 {
			end = len(text) - from
		}
		if end > long {
			if err := l.checkLines(text[from:from+end], from); err != nil {
				return err
			}
		}
		from += end + 1
	}

	return nil
}

// checkLines checks the lines of seg, which holds no line feed and starts at byte from of the source.
// A carriage return alone ends a line as well.
func (l lineLimits) checkLines(seg string, from int) error {
	for len(seg) > 0 {
		end := strings.IndexByte(seg, '\r')
		if end < 0 {
			end = len(seg)
		}
		line := seg[:end]
		if len(line) > l.width {
			return sourceRefusal(fmt.Sprintf("a line must be at most %d bytes, and the one at byte %d is %d",
				l.width, from, len(line)))
		}
		if blanks := len(line) - len(strings.TrimLeft(line, " \t")); blanks > l.indent {
			return sourceRefusal(fmt.Sprintf("a line must open with at most %d blanks, and the one at byte %d opens with %d",
				l.indent, from, blanks))
		}
		if end == len(seg) {
			break
		}
		seg = seg[end+1:]
		from += end + 1
	}

	return nil
}

// validateSource checks the source before the scan starts,
// and returns the offsets of the characters that are valid only in a quoted scalar.
func validateSource(text string) ([]int, error) {
	if err := checkSourceSize(text); err != nil {
		return nil, err
	}

	return validateStream(text)
}

// validateJSONSource checks a JSON source before the scan starts.
func validateJSONSource(text string) error {
	if err := checkSourceSize(text); err != nil {
		return err
	}

	return validateJSONText(text)
}

// checkSourceSize returns an error for a source whose length, lines or indents a [token.Position] cannot hold.
func checkSourceSize(text string) error {
	if sourceTooLong(len(text)) {
		return sourceRefusal(fmt.Sprintf("a source must be under %d bytes, and this one is %d", maxSourceLen, len(text)))
	}

	return sourceLines.check(text)
}

// sourceRefusal returns an error with the message msg, at the start of the stream,
// for a source the scanner does not read.
func sourceRefusal(msg string) error {
	return ErrInvalidToken(msg, token.Invalid("", token.At(1, 1, 0, 0)))
}

// sourceTooLong reports whether n bytes is too long for a source.
//
// It is a separate function so that a test can check the exact limit without allocating a terabyte.
func sourceTooLong(n int) bool { return n > maxSourceLen }

// posInt converts an int count to the int32 that [token.Position] stores for a line or a column.
//
// The scanner counts in int, and only Line and Column are narrower.
// See lineLimits for why the conversion cannot wrap.
func posInt(n int) int32 {
	return int32(n)
}
