// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import "unicode/utf8"

// cursor holds the position in the source and the text of the current token.
//
// For every character, the scan uses src, buf, idx, size, originEnd,
// notSpaceCharPos and originCut, through next, currentChar, progress, addBuf and addOriginBuf.
//
// Those seven take 73 bytes on a 64-bit platform, and come first so that they stay close together.
// The fields below the gap are read once a line or once a token.
//
// cursor orders its fields by how often the scan reads each one.
// The rest of the package orders fields by width.
//
// [Context] embeds cursor, so c.idx and c.src still read as plain field accesses.
type cursor struct {
	// src is the source, as passed to Init.
	// size is len(src).
	src string
	// buf collects the value of the current token, when the scan must rewrite it.
	buf []byte
	// idx is the offset in src of the next character to read.
	idx  int
	size int
	// originStart and originEnd delimit the current token's text in src.
	// See [cursor.origin].
	originEnd int
	// notSpaceCharPos is the length of the value in buf, without the whitespace at its end.
	notSpaceCharPos int
	originStart     int
	// originTrimmed counts the bytes cut from the end of originCopy.
	// The token ends at originStart + len(originCopy) + originTrimmed, which is the position of the scan.
	originTrimmed int
	// originCut records that originCopy is in use, because the blanks at the end of a line were cut from the text.
	// originStart does not change: cuts only remove the end of the text.
	originCut bool

	// The scan does not read the fields below for every character.

	// raw is src as a []byte, for the word-at-a-time scans of [github.com/go-openapi/go-yaml/internal/scanner/swar].
	// It shares the bytes of src: see the README.
	raw []byte
	// originCopy holds the text once a cut has removed bytes from the middle of it.
	originCopy []byte
}

func (c *cursor) next() bool {
	return c.idx < c.size
}

// width returns the number of bytes of the character at the cursor, or 0 at the end.
func (c *cursor) width() int {
	if c.idx >= c.size {
		return 0
	}
	if c.src[c.idx] < utf8.RuneSelf {
		return 1
	}
	_, w := utf8.DecodeRuneInString(c.src[c.idx:])

	return w
}

// isEOS reports whether the character at the cursor is the last one.
func (c *cursor) isEOS() bool {
	return c.idx+c.width() >= c.size
}

func (c *cursor) currentChar() rune {
	if c.idx < c.size {
		if b := c.src[c.idx]; b < utf8.RuneSelf {
			return rune(b)
		}

		r, _ := utf8.DecodeRuneInString(c.src[c.idx:])

		return r
	}

	return rune(0)
}

func (c *cursor) nextChar() rune {
	if w := c.width(); c.idx+w < c.size {
		r, _ := utf8.DecodeRuneInString(c.src[c.idx+w:])

		return r
	}

	return rune(0)
}

// previousChar returns the character before the cursor, stepping back over a byte order mark.
//
// The scan steps over such a mark without reading it, so a look backwards must ignore it too.
func (c *cursor) previousChar() rune {
	end := c.idx
	for end > 0 {
		r, w := utf8.DecodeLastRuneInString(c.src[:end])
		if r != byteOrderMark {
			return r
		}
		end -= w
	}

	return rune(0)
}

// repeatNum counts the consecutive occurrences of r from the cursor.
func (c *cursor) repeatNum(r rune) int {
	var cnt int
	for i := c.idx; i < c.size; {
		cur, w := utf8.DecodeRuneInString(c.src[i:])
		if cur != r {
			break
		}
		cnt++
		i += w
	}

	return cnt
}

// progress advances the cursor by num characters and returns the number of bytes it crossed.
//
// Callers count columns in characters and offsets in bytes, so they need both numbers.
func (c *cursor) progress(num int) int {
	start := c.idx
	for range num {
		if c.idx >= c.size {
			break
		}
		// A byte below utf8.RuneSelf is a whole character, so its width is known without decoding it.
		// Decoding every character to get its width was 12% of the scanner's time.
		if c.src[c.idx] < utf8.RuneSelf {
			c.idx++

			continue
		}
		_, w := utf8.DecodeRuneInString(c.src[c.idx:])
		c.idx += w
	}

	return c.idx - start
}

// source returns the bytes between two byte offsets of c.src.
func (c *cursor) source(s, e int) string {
	return c.src[s:e]
}

// textAt returns buf as a string and its offset in the source, or -1 when the source does not hold the same bytes.
//
// When the source holds the same bytes, the string is a slice of the source and costs no copy.
// Escapes, folding and chomping often rewrite the text,
// so textAt compares the source with buf and does not assume that they are equal.
//
// start is the offset where the caller expects buf to begin.
// For a folded value it is a guess:
// the caller subtracts the folded length from the cursor, and folding makes the value shorter than its source.
//
// If the text is not at start, textAt tries the len(buf) bytes before the cursor.
// The token should take the offset textAt returns.
func (c *cursor) textAt(buf []byte, start int) (string, int) {
	if span, ok := c.window(buf, start); ok {
		return span, start
	}
	at := c.idx - len(buf)
	if span, ok := c.window(buf, at); ok {
		return span, at
	}

	return string(buf), -1
}

// window returns the len(buf) bytes of the source at start, and reports whether they equal buf.
func (c *cursor) window(buf []byte, start int) (string, bool) {
	end := start + len(buf)
	if start < 0 || end > len(c.src) {
		return "", false
	}

	span := c.src[start:end]

	return span, span == string(buf)
}

func (c *cursor) addBuf(r rune) {
	if len(c.buf) == 0 && (r == ' ' || r == '\t') {
		return
	}
	c.buf = utf8.AppendRune(c.buf, r)
	if r != ' ' && r != '\t' {
		c.notSpaceCharPos = len(c.buf)
	}
}

func (c *cursor) addBufWithTab(r rune) {
	if len(c.buf) == 0 && r == ' ' {
		return
	}
	c.buf = utf8.AppendRune(c.buf, r)
	if r != ' ' {
		c.notSpaceCharPos = len(c.buf)
	}
}

// origin returns the text of the current token as written:
// everything read since the last token was cut, with indentation and line breaks.
//
// It is usually a slice of the source.
// The scan records what it reads by moving originEnd, and copies no bytes into a buffer.
// That holds for 107,805 of 107,811 reads over the fuzz corpus.
//
// The exception is a line whose trailing spaces are cut.
// The scan then reads on, so the text has a gap in its middle and is no longer one slice of the source.
// The first cut copies the text to originCopy, and everything read after it is appended to that copy.
func (c *cursor) origin() string {
	if c.originCut {
		return string(c.originCopy)
	}

	return c.src[c.originStart:min(c.originEnd, len(c.src))]
}

// addOriginBuf records that r was read as part of the current token.
//
// It only adds to originEnd: appending r to a buffer was 8% of the scanner's time.
// The inliner rejected that version, at cost 106 against a budget of 80.
// utf8.AppendRune's body alone costs 70, to copy a byte already present in the source.
func (c *cursor) addOriginBuf(r rune) {
	if r < utf8.RuneSelf && !c.originCut {
		c.originEnd++

		return
	}

	c.addOriginWide(r)
}

// addOriginWide records a character of more than one byte, or any character once a cut has put the text in originCopy.
//
// It is separate from [cursor.addOriginBuf] to keep that one inside the inliner's budget,
// which appending a rune nearly uses up on its own.
// addOriginWide runs for about one byte in a thousand.
//
//go:noinline
func (c *cursor) addOriginWide(r rune) {
	if c.originCut {
		c.originCopy = utf8.AppendRune(c.originCopy, r)

		return
	}

	c.originEnd += utf8.RuneLen(r)
}

// skipOrigin records that the n bytes at the cursor were read, as n calls to [cursor.addOriginBuf] would.
//
// The caller has checked that they are ASCII, so each is one character and one byte.
func (c *cursor) skipOrigin(n int) {
	if c.originCut {
		c.originCopy = append(c.originCopy, c.src[c.idx:c.idx+n]...)

		return
	}

	c.originEnd += n
}

func (c *cursor) resetBuffer() {
	c.buf = c.buf[:0]
	c.notSpaceCharPos = 0
	c.originStart, c.originEnd = c.idx, c.idx
	c.originCopy = c.originCopy[:0]
	c.originCut = false
	c.originTrimmed = 0
}

// isMergeKey reports whether there is a "<<" key at the cursor:
// "<<", any run of blanks, then a ':' followed by a blank or a line break.
//
// A blank is a space or a tab: s-separate-in-line is s-white+, and s-white allows both.
//
// Only the first ':' counts.
// A ':' followed by anything else is a character of a plain scalar, ns-plain-char, so "<<:: y" has the key "<<:".
// Reading on to the second ':' would cut a merge key and leave the first ':' as a value indicator
// with nothing after it, and "[<<:: y]" would fail with "a flow sequence needs ',' or ']' after an entry".
func (c *cursor) isMergeKey() bool {
	if c.repeatNum('<') != 2 {
		return false
	}
	src := c.src
	size := len(src)
	for idx := c.idx + 2; idx < size; idx++ {
		char := src[idx]
		if char == ' ' || char == '\t' {
			continue
		}
		if char != ':' || idx+1 >= size {
			return false
		}
		nc := rune(src[idx+1])

		return nc == ' ' || nc == '\t' || isNewLineChar(nc)
	}

	return false
}
