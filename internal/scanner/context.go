// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"bytes"
	"fmt"
	"strconv"
	"unsafe"

	"github.com/go-openapi/go-yaml/internal/probe"
	"github.com/go-openapi/go-yaml/token"
)

// Context holds the scan's position in the source, and the tokens it has read and not yet returned.
//
// A [Scanner] owns one [Context], by value.
type Context struct {
	// cursor holds the state used for every byte.
	// Keep it first.
	// See [cursor].
	cursor

	// pending holds, by value, the tokens read and not yet returned.
	//
	// One step of the scan reads one token, or two when the ':' shows that the token before it is a key.
	// NextToken returns the tokens of a step before it takes the next step,
	// so pending holds at most two tokens, whatever the document's length.
	// TestBufferHoldsTwoTokens checks that limit.
	pending []token.Token
	// yield receives each token as the scan reads it, for a caller of [Scanner.Tokens].
	// pending then stays empty.
	// stopped records that yield returned false.
	// It ends the scan loop.
	yield func(token.Token) bool
	// read is the index in pending of the next token to return.
	read int
	// lastTk is a copy of the last token emitted, because pending no longer holds the tokens the caller has taken.
	lastTk token.Token
	// lastContentTk is a copy of the last token emitted that is not a comment.
	//
	// A comment on its own line between a key and its ':' does not separate them.
	lastContentTk token.Token
	// propRun describes the run of property tokens that ends at lastTk,
	// and prevPropRun the run that ends at the token before it.
	// keyStartColumn reads both to find the start of a key made only of tokens already cut.
	propRun     propertyRun
	prevPropRun propertyRun
	// mstate points to block, or is nil when no block scalar is open.
	//
	// A block scalar holds text and no nodes, so it cannot hold another one:
	// at most one is open, and block stores its state.
	// Allocating a MultiLineState per header was a third of all the scanner's allocations
	// on a document full of block scalars.
	mstate *MultiLineState
	block  MultiLineState
	// lookback points to the Scanner's own Lookback, which outlives the Context.
	// A token still gets the lines above it when the source is scanned in more than one pass.
	lookback *token.Lookback
	// quotedOnly holds the byte offsets, ascending, of the characters that are valid only in a quoted scalar.
	// validateStream found them, and no quoted scalar has held them yet.
	// See [Context.holdQuotedOnly].
	quotedOnly []int

	// The five fields below take one byte each.
	// Keep them together, as in Scanner and MultiLineState:
	// scattered among the words above, they would cost the struct 32 bytes of padding for the whole scan.

	// schema selects the tag resolution applied to plain scalars.
	//
	// The zero value selects YAML 1.2.
	// [Scanner.SetSchema] changes it, and [Scanner.Init] resets it to YAML 1.2.
	schema           token.Schema
	stopped          bool
	hasLastTk        bool
	hasLastContentTk bool
	// strayQuotedOnly records that the scan passed the first offset of quotedOnly,
	// whose character is then outside any quoted scalar.
	// The next step of the scan returns the error.
	strayQuotedOnly bool
}

// Reset clears the source and all the state of the last scan,
// and keeps the capacity of pending and of the cursor's buf and originCopy.
func (c *Context) Reset() {
	clear(c.pending[:cap(c.pending)])
	*c = Context{
		cursor:  cursor{buf: c.buf[:0], originCopy: c.originCopy[:0]},
		pending: c.pending[:0],
	}
}

/*
// forgetTokens drops what the tokens already emitted say about the next one.
func (c *Context) forgetTokens() {
	c.lastTk, c.hasLastTk = token.Token{}, false
	c.lastContentTk, c.hasLastContentTk = token.Token{}, false
	c.propRun = propertyRun{}
	c.prevPropRun = propertyRun{}
}
*/

func (c *Context) clear() {
	c.resetBuffer()
	c.mstate = nil
}

// lastContentToken returns the last token emitted that is not a comment, or nil.
func (c *Context) lastContentToken() *token.Token {
	if !c.hasLastContentTk {
		return nil
	}

	return &c.lastContentTk
}

// keyStartColumn returns the column of a map key made only of tokens already cut, or 0 if they do not form such a key.
//
// A quoted scalar is one token, and the key starts there.
// An anchor, an alias or a tag may have an empty scalar as its node, and then the key is that run of tokens:
// the key of "&a : v" begins at the '&', two tokens before the ':'.
func (c *Context) keyStartColumn() int {
	if !c.hasLastTk {
		return 0
	}
	last := &c.lastTk

	column := int(last.Position.Column)
	found := last.Type.Indicator() == token.QuotedScalarIndicator || isPropertyToken(last)

	// The properties right before last, on the same line, are part of the same key.
	if c.prevPropRun.length > 0 && c.prevPropRun.line == int(last.Position.Line) {
		column = c.prevPropRun.startColumn
		found = true
	}

	if !found {
		return 0
	}

	return column
}

// keyPropertyColumnOn returns the start column of the properties before a key if they are on line, and 0 otherwise.
//
// A property on the line above belongs to the node under it and not to an entry further down.
// "!<tag:clarkevans.com,2002:invoice>" over "  invoice: 34843" starts that entry at its own column:
// measured from the tag, every line of the document would be one level out.
func (c *Context) keyPropertyColumnOn(line int) int {
	if !c.hasLastTk || int(c.lastTk.Position.Line) != line {
		return 0
	}
	// Read both runs.
	// The run that ends at the token before the key holds an anchor and its name.
	// The run that ends at the last token holds a tag, which is one token and has no name.
	if c.prevPropRun.length > 0 && c.prevPropRun.line == line {
		return c.prevPropRun.startColumn
	}
	if c.propRun.length > 0 && c.propRun.line == line {
		return c.propRun.startColumn
	}

	return 0
}

// reset sets src as the source of a context that Reset has cleared.
func (c *Context) reset(src string) {
	c.size = len(src)
	c.src = src
	// raw is the slice passed to Init, taken back out of the string Init made of it.
	// Neither conversion copies, and both views stay valid as long as the caller does not write to src.
	c.raw = unsafe.Slice(unsafe.StringData(src), len(src))
}

func (c *Context) breakMultiLine() {
	c.mstate = nil
}

func (c *Context) getMultiLineState() *MultiLineState {
	return c.mstate
}

// setLiteral opens a literal block scalar, "|", which keeps its line breaks.
//
// lastDelimColumn is the column of the node that encloses the block.
// The header's indentation indicator counts from there: "|2" under a key at column 3 puts content at column 5.
func (c *Context) setLiteral(lastDelimColumn int, opt string) {
	indent := firstLineIndentColumnByOpt(opt)
	c.block = MultiLineState{
		isLiteral:       true,
		opt:             opt,
		indentIndicator: indent,
		parentColumn:    lastDelimColumn,
	}
	if indent > 0 {
		c.block.firstLineIndentColumn = lastDelimColumn + indent
	}
	c.mstate = &c.block
}

// setFolded opens a folded block scalar, ">", which folds its line breaks into spaces.
// lastDelimColumn is the same as in setLiteral.
func (c *Context) setFolded(lastDelimColumn int, opt string) {
	indent := firstLineIndentColumnByOpt(opt)
	c.block = MultiLineState{
		opt:             opt,
		indentIndicator: indent,
		parentColumn:    lastDelimColumn,
	}
	if indent > 0 {
		c.block.firstLineIndentColumn = lastDelimColumn + indent
	}
	c.mstate = &c.block
}

func (c *Context) addToken(tk *token.Token) {
	if tk == nil {
		return
	}

	c.addTokenValue(*tk)
}

// addTokenValue emits a token that the caller holds by value:
// it calls yield if set, or else appends the token to pending.
//
// It keeps no pointer to the token: Lookback, recordToken and appendToken all store copies.
// To build a token only to emit it, call [token.MakeLiteral] or a similar constructor.
// [token.Literal] would allocate on the heap a value that is copied and dropped.
func (c *Context) addTokenValue(tk token.Token) {
	// A quoted scalar removes its characters from quotedOnly before this call,
	// so any offset left behind the cursor is outside one.
	// Drop the token that holds it, and every token after it.
	if len(c.quotedOnly) > 0 && (c.strayQuotedOnly || c.quotedOnly[0] < c.idx) {
		c.strayQuotedOnly = true

		return
	}

	// Every token the scanner reads passes through here, so this is the only place that sets the mark.
	tk.MarkFromSource()
	c.lookback.Derive(&tk)
	c.recordToken(&tk)

	if c.yield != nil {
		// iter.Seq must not be called again once it has asked to stop.
		if !c.stopped && !c.yield(tk) {
			c.stopped = true
		}

		return
	}

	c.appendToken(tk)
}

// holdQuotedOnly removes from quotedOnly the offsets in [from, to), the text of the quoted scalar just read.
//
// An offset before from is outside the scalar, and stays for addTokenValue to find.
func (c *Context) holdQuotedOnly(from, to int) {
	n := 0
	for n < len(c.quotedOnly) && c.quotedOnly[n] < to {
		if c.quotedOnly[n] < from {
			return
		}
		n++
	}
	c.quotedOnly = c.quotedOnly[n:]
}

// recordToken updates lastTk, lastContentTk and the property runs, which the scan reads for the next tokens.
func (c *Context) recordToken(tk *token.Token) {
	c.prevPropRun = c.propRun
	switch {
	case !isPropertyToken(tk) && !c.namesAnAnchor(tk):
		c.propRun = propertyRun{}
	case c.propRun.length > 0 && c.propRun.line == int(tk.Position.Line):
		c.propRun.length++
	default:
		c.propRun = propertyRun{
			startColumn: int(tk.Position.Column), line: int(tk.Position.Line), length: 1, tabLed: c.tabLeadsAnEntryAt(tk),
		}
	}

	c.lastTk, c.hasLastTk = *tk, true
	if tk.Type != token.CommentType {
		c.lastContentTk, c.hasLastContentTk = *tk, true
	}
}

// propertyRun describes consecutive property tokens on one line: anchors, aliases and tags.
// startColumn is the column of the first one.
// tabLed records a tab in the blanks before the run, where a block entry needs indentation.
// See [Context.tabLeadsAnEntryAt].
type propertyRun struct {
	startColumn int
	line        int
	length      int
	tabLed      bool
}

// tabLeadsAnEntryAt reports whether the blanks before tk hold a tab,
// when tk is the first token of its line or follows a "-", "?" or ":" on it.
//
// Call it before recording tk, so that lastTk is the token before tk.
func (c *Context) tabLeadsAnEntryAt(tk *token.Token) bool {
	from := int(0)
	if c.hasLastTk && c.lastTk.Position.Line == tk.Position.Line {
		if !isBlockIndicator(c.lastTk.Type) {
			return false
		}
		from = c.lastTk.EndOffset()
	}
	for i := tk.Position.Offset() - 1; i >= from; i-- {
		switch c.src[i] {
		case '\t':
			return true
		case ' ':
		default:
			return false
		}
	}

	return false
}

// keyPropertiesLedByATab reports whether the last properties on line come after a tab
// where a block entry needs indentation.
//
// It reads the same runs as keyPropertyColumnOn, so it works for an anchor followed by its name and for a tag alone.
func (c *Context) keyPropertiesLedByATab(line int) bool {
	if !c.hasLastTk || int(c.lastTk.Position.Line) != line {
		return false
	}
	if c.prevPropRun.length > 0 && c.prevPropRun.line == line {
		return c.prevPropRun.tabLed
	}

	return c.propRun.length > 0 && c.propRun.line == line && c.propRun.tabLed
}

// quotedKeyLedByATab reports whether the last token is a quoted scalar on line that comes after a tab.
// See [Context.ledByATab].
func (c *Context) quotedKeyLedByATab(line int) bool {
	if !c.hasLastTk || int(c.lastTk.Position.Line) != line || c.lastTk.Type.Indicator() != token.QuotedScalarIndicator {
		return false
	}

	return c.ledByATab(c.lastTk.Position.Offset())
}

// ledByATab reports whether the node at offset follows a block indicator, with a tab among the blanks between them.
//
// A tab after a property or after another node is separation, so only a '-', a '?' or a ':' before the blanks counts:
// "- &a\t'k' : 1" is valid.
func (c *Context) ledByATab(offset int) bool {
	i, tab := offset-1, false
	for ; i >= 0 && (c.src[i] == ' ' || c.src[i] == '\t'); i-- {
		tab = tab || c.src[i] == '\t'
	}

	return tab && i >= 0 && (c.src[i] == '-' || c.src[i] == '?' || c.src[i] == ':')
}

// removeRightSpaceFromBuf removes the spaces and tabs at the end of a line from the token's text and from its value.
//
// Before any cut, it finds the blanks by reading the source backwards.
// That costs the length of the blanks, once, and only for a line that ends with some.
// Marking them while reading forward would cost a compare and a store for every character of the document.
func (c *Context) removeRightSpaceFromBuf() {
	if c.originCut {
		trimmed := len(c.originCopy)
		for trimmed > 0 && isOriginSpace(c.originCopy[trimmed-1]) {
			trimmed--
		}
		if trimmed == len(c.originCopy) {
			return
		}
		c.originTrimmed += len(c.originCopy) - trimmed
		c.originCopy = c.originCopy[:trimmed]
		c.buf = c.bufferedSrc()

		return
	}

	end := min(c.originEnd, len(c.src))
	for end > c.originStart && isOriginSpace(c.src[end-1]) {
		end--
	}
	if end == c.originEnd {
		return
	}

	c.originTrimmed = min(c.originEnd, len(c.src)) - end
	c.originCopy = append(c.originCopy[:0], c.src[c.originStart:end]...)
	c.originCut = true
	c.buf = c.bufferedSrc()
}

// trailingBlankColumns returns the number of blanks the buffer holds after its text.
// Each of them has moved the column by one.
//
// scanNewLine calls it on the first line of a plain scalar, with the cursor on the line break.
// The scan loop adds a space or a tab that follows the scalar's text to the buffer, and moves the column over it.
func (c *Context) trailingBlankColumns() int {
	return len(c.buf) - c.notSpaceCharPos
}

// isOriginSpace reports whether c is a space or a tab.
func isOriginSpace(c byte) bool { return c == ' ' || c == '\t' }

// opensADocumentPrefix reports whether c-byte-order-mark is allowed at the cursor:
// only other byte order marks may come before it on its line.
//
// l-document-prefix is c-byte-order-mark? l-comment*,
// and l-yaml-stream allows several prefixes in a row, so several marks in a row are valid.
// Any other character before the mark is not: a space or a tab puts the mark inside a line, where nb-char excludes it.
//
// This reads the source and not the column.
// The column counts the characters before the cursor, and does not record which ones they are.
func (c *Context) opensADocumentPrefix() bool {
	at := c.idx
	for at > 0 && !isNewLineChar(rune(c.src[at-1])) {
		if at < len(byteOrderMarkText) ||
			c.src[at-len(byteOrderMarkText):at] != byteOrderMarkText {
			return false
		}
		at -= len(byteOrderMarkText)
	}

	return true
}

// leadingBlanksHoldATab reports whether the whitespace read since the last token holds a tab.
//
// [cursor.origin] holds that whitespace followed by the token's text.
//
// It reads all the leading blanks.
// strings.TrimPrefix(origin, " ") would trim one space only, so " \ta: 1" and "  \ta: 1",
// which break the same rule, would give two different messages.
func (c *Context) leadingBlanksHoldATab() bool {
	org := c.origin()
	for i := range len(org) {
		switch org[i] {
		case ' ':
		case '\t':
			return true
		default:
			return false
		}
	}

	return false
}

// The cursor indexes c.src by byte and decodes UTF-8 to read a character.
// c.idx and c.size count bytes.
// Every method below that reads a character decodes it, and none uses a character count as an index.

func (c *Context) existsBuffer() bool {
	return len(c.bufferedSrc()) != 0
}

func (c *Context) isMultiLine() bool {
	return c.mstate != nil
}

func (c *Context) bufferedSrc() []byte {
	if probe.Enabled {
		// Check whether the mark always equals the length of the buffer without its trailing whitespace.
		// If so, reading the buffer backwards here could replace a compare and a store for every character written.
		//
		// addBuf excludes a trailing space or tab from the mark, and addBufWithTab only a space.
		// Block scalars use the second.
		// Outside a block scalar the mark also excludes the break that scanNewLine appends to fold a line.
		// None of these belong to the value.
		//
		// Inside a block scalar, the two places that rewrite the buffer set the mark directly.
		// Reading the bytes could not tell a break that folds from one the block keeps.
		end := len(c.buf)
		if !c.isMultiLine() {
			for end > 0 && (c.buf[end-1] == ' ' || c.buf[end-1] == '\t' || c.buf[end-1] == '\n') {
				end--
			}
		} else {
			for end > 0 && c.buf[end-1] == ' ' {
				end--
			}
		}
		// This is the serious failure:
		// with a mark past the end of the buffer, buf[:mark] holds bytes of the last token.
		probe.Check("buf.notSpaceCharPos<=len(buf)", c.notSpaceCharPos <= len(c.buf), func() string {
			return fmt.Sprintf("mark=%d len(buf)=%d cap=%d multiline=%v origin=%q",
				c.notSpaceCharPos, len(c.buf), cap(c.buf), c.isMultiLine(),
				c.src[c.originStart:min(c.originEnd, len(c.src))])
		})

		name := "buf.notSpaceCharPos==trimmed/plain"
		if c.isMultiLine() {
			name = "buf.notSpaceCharPos==trimmed/block"
		}
		probe.Check(name, c.notSpaceCharPos == end, func() string {
			from := max(c.originStart-16, 0)
			to := min(c.idx+16, len(c.src))
			last := "none"
			if c.hasLastTk {
				last = c.lastTk.Type.String() + "=" + strconv.Quote(c.lastTk.Value)
			}

			return fmt.Sprintf(
				"mark=%d trimmed=%d buf=%q multiline=%v lastTk=%s origin=%q around=%q",
				c.notSpaceCharPos, end, string(c.buf), c.isMultiLine(), last,
				c.src[c.originStart:min(c.originEnd, len(c.src))], c.src[from:to])
		})
	}

	src := c.buf[:c.notSpaceCharPos]
	if c.isMultiLine() {
		return chomp(src, c.getMultiLineState())
	}

	return src
}

// chomp applies the block chomping indicator of mstate to src, the content of a literal or folded scalar:
// it removes the final line break and the trailing empty lines as the indicator requires.
// See https://yaml.org/spec/1.2.2/#8112-block-chomping-indicator.
func chomp(src []byte, mstate *MultiLineState) []byte {
	if mstate.hasTrimAllEndNewlineOpt() {
		// '-' removes all the trailing line breaks.
		src = bytes.TrimRight(src, "\n")
	} else if !mstate.hasKeepAllEndNewlineOpt() {
		// By default, keep one trailing line break.
		if trimmed := bytes.TrimRight(src, "\n"); len(src)-len(trimmed) > 1 {
			src = src[:len(trimmed)+1]
		}
	}

	if string(src) == "\n" {
		// Content that is only a line break counts as no content, so the value is an empty string.
		src = nil
	}
	if mstate.hasKeepAllEndNewlineOpt() && len(src) == 0 && mstate.sawLineBreak {
		// '+' keeps every trailing break, including the one dropped just above.
		// This applies only if the content had a break: "--- |1+" ends the source at the header and reads as "".
		src = []byte{'\n'}
	}

	return src
}

// bufferedToken cuts the text read so far into a token, and returns false when there is no text.
//
// The token is returned by value, and addTokenValue keeps no pointer to it, so it stays off the heap.
func (c *Context) bufferedToken(pos token.Position, endLine int) (token.Token, bool) {
	if c.idx == 0 {
		return token.Token{}, false
	}
	source := c.bufferedSrc()
	if len(source) == 0 {
		// Reset the value's buffer only: the caller goes on reading the token's text.
		//
		// Reset the mark too, because bufferedSrc slices buf[:mark].
		// On an empty buffer, a mark left above 0 would return bytes of the last token.
		// That happened for 3 reads in 137,129 over the fuzz corpus, all after a block scalar
		// whose content was whitespace.
		c.buf = c.buf[:0]
		c.notSpaceCharPos = 0

		return token.Token{}, false
	}
	// origin is the token's text as written.
	// It is the slice of the source at originStart, unless a cut removed bytes from the middle:
	// then the source does not hold it in one piece.
	origin := c.origin()
	// pos.Offset() gives the start of the value in the source, and the cursor does not.
	// The scan cuts a plain scalar only after checking that the next line does not continue it,
	// so the cursor is then well past the scalar.
	//
	// When the source holds the value's bytes, use the offset textAt returns.
	// The caller computes its offset by counting back from the cursor,
	// which is wrong for a value that folding has shortened.
	value, at := c.textAt(source, pos.Offset())
	switch {
	case at >= 0:
		pos.SetOffset(at)
	default:
		// Folding rewrote the value, so the source does not hold it.
		// The origin still holds the source's own bytes,
		// so the value starts at the origin's start, after the whitespace that indents the line.
		pos.SetOffset(c.originStart + leadingSpace(origin))
	}

	// Compute the extent of the token.
	//
	// The scanner has already read every byte of the origin, so do not read them again.
	// The start of the origin plus its length gives the end of the token, and endLine the line on which the text ends.
	//
	// endLine is 0 when the caller does not have it:
	// a block scalar keeps its own line breaks, and a plain scalar cut at a saved position may span several lines.
	// An origin with a cut is no longer one piece of the source.
	// In both cases token.MeasureOrigin reads the origin again.
	var ext token.Extent
	if endLine == 0 || c.originCut {
		ext = token.MeasureOrigin(origin, pos)
	} else {
		// Read only the blanks at the end of the origin.
		// The caller gives the line on which the text ends, so nothing counts the breaks inside it.
		// The tokens that get here have none.
		ext.Trailing = token.TrailingBreaksIn(origin)
		ext.EndLine = endLine
	}
	// The origin holds the source's own bytes,
	// so its start plus its length is the exact end of the token, whatever the value's offset.
	// Counting forward from that offset would come up short
	// when a block scalar's indentation indicator leaves some of the leading spaces in the content.
	//
	// originTrimmed adds back the blanks that were cut from the end.
	// The scan has read them, so the next token begins after them,
	// and without them there would be a hole between the two extents.
	ext.End = c.originStart + len(origin) + c.originTrimmed

	// A block scalar is always a string.
	// Only a plain scalar can be a keyword or a number.
	typ := token.StringType
	if !c.isMultiLine() {
		typ = token.ScalarType(value, c.schema)
	}

	tk := token.Assemble(typ, value, pos, ext)

	if probe.Enabled {
		// Compare the scanner's extent with the one token.Make would read from the origin.
		want := token.MeasureOrigin(origin, pos)
		want.End = c.originStart + len(origin) + c.originTrimmed
		probe.Check("token.extentMatchesTheOrigin", ext == want, func() string {
			return fmt.Sprintf("%s %q: scanner gives %+v, the origin gives %+v", typ, value, ext, want)
		})
	}

	c.resetBuffer()

	return tk, true
}

func (c *Context) lastToken() *token.Token {
	if !c.hasLastTk {
		return nil
	}

	return &c.lastTk
}

// buffered counts the tokens read since pending was last emptied, including those already returned.
//
// The scan loop calls it to check whether the current step produced a token.
func (c *Context) buffered() int { return len(c.pending) }

// appendToken adds tk to pending, for NextToken to return.
func (c *Context) appendToken(tk token.Token) {
	if probe.Enabled {
		// Record how many tokens the scanner holds at once, and the capacity of pending.
		// rewind empties pending and keeps its capacity,
		// so the maximum is the most tokens a single scan step ever produced.
		probe.Count("buffer.appends", 1)
		probe.Max("buffer.heldAtOnce", int64(len(c.pending)-c.read+1))
		probe.Max("buffer.roomTaken", int64(cap(c.pending)))
		if cap(c.pending) == len(c.pending) {
			probe.Count("buffer.grows", 1)
		}
	}

	c.pending = append(c.pending, tk)
}

// popValue returns a copy of the oldest token not yet returned, or false when there is none.
//
// Once pending is empty, popValue rewinds it to reuse its space.
// So the scanner holds a token or two whatever the document's length.
func (c *Context) popValue() (token.Token, bool) {
	if c.read >= len(c.pending) {
		c.rewind()

		return token.Token{}, false
	}

	tk := c.pending[c.read]
	c.read++

	return tk, true
}

// rewind empties pending and keeps its capacity.
//
// Call it only when every token in pending has been returned by value.
func (c *Context) rewind() {
	c.pending = c.pending[:0]
	c.read = 0
}

// followsJSONLikeKey reports whether the key just read is JSON-like, as the spec defines it:
// a quoted scalar or a flow collection.
//
// Only after such a key may the ':' be adjacent to its value, with no space between them.
// After any other key the ':' needs that space.
// So [ a:b ] holds the one plain scalar "a:b", while [ "a":b ] and [ {a: 1}:b ] each hold a pair.
func (c *Context) followsJSONLikeKey() bool {
	if c.existsBuffer() {
		return false
	}

	tk := c.lastContentToken()
	if tk == nil {
		return false
	}
	if tk.Type.Indicator() == token.QuotedScalarIndicator {
		return true
	}

	return tk.Type == token.SequenceEndType || tk.Type == token.MappingEndType
}

// namesAnAnchor reports whether tk is the name after a '&' or a '*'.
//
// The scanner cuts that name as a token of its own, and it belongs to the property before it.
// If it ended the run of properties,
// as an ordinary scalar does, the key of "&a !!str a:" would start at the tag and not at the anchor.
func (c *Context) namesAnAnchor(tk *token.Token) bool {
	if !c.hasLastTk || c.lastTk.Position.Line != tk.Position.Line {
		return false
	}

	return c.lastTk.Type == token.AnchorType || c.lastTk.Type == token.AliasType
}

// isPropertyToken reports whether tk starts a node property: an anchor, an alias or a tag.
//
// Each may be alone, with the empty scalar as its node.
func isPropertyToken(tk *token.Token) bool {
	switch tk.Type {
	case token.AnchorType, token.AliasType, token.TagType:
		return true
	default:
		return false
	}
}

// firstLineIndentColumnByOpt returns the indentation indicator in a block scalar header's options,
// or 0 if there is none.
//
// c-indentation-indicator is one digit, 1 to 9.
// validateMultiLineHeaderOption has already rejected an option with any other character or with two digits,
// so this only looks for the digit.
// See the README for the cost of strconv.ParseInt here.
func firstLineIndentColumnByOpt(opt string) int {
	for i := range len(opt) {
		if c := opt[i]; c >= '1' && c <= '9' {
			return int(c - '0')
		}
	}

	return 0
}

// leadingSpace counts the whitespace bytes at the start of buf.
func leadingSpace(buf string) int {
	var i int
	for i < len(buf) {
		switch buf[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}

	return i
}
