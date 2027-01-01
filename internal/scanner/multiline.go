// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

// scanMultiLine reads one character of a block scalar's content.
//
// The indentation of the block decides most of the cases below.
// A space at the start of a line is indentation up to the block's width, and content after it.
// A tab is an error inside that width, and content after it.
func (s *Scanner) scanMultiLine(ctx *Context, c rune) error {
	state := ctx.getMultiLineState()

	ctx.addOriginBuf(c)
	c = s.normalizeMultiLineBreak(ctx, c)

	if isNewLineChar(c) {
		state.sawLineBreak = true
	}

	switch {
	case ctx.isEOS():
		return s.closeMultiLineAtEOS(ctx, state, c)

	case isNewLineChar(c):
		s.readMultiLineBreak(ctx, state, c)

	case s.isFirstCharAtLine && c == ' ':
		// addIndent returns true for a space past the indentation, which is content.
		if state.addIndent(ctx, s.column) {
			state.beganSpace(s.pos())
		}
		s.progressColumn(ctx, 1)

	case s.isFirstCharAtLine && c == '\t' && state.isIndentColumn(s.column):
		return s.refuseMultiLine(ctx, "found a tab character where an indentation space is expected")

	case s.isFirstCharAtLine && c == '\t' && state.firstLineIndentColumn == 0:
		// The tab is past the parent's column on the first content line,
		// so it is the first character of the content and sets the content's column.
		// If the next character set it, the column would be one too far:
		// "k: |" over " \tx" over " \ty" would be rejected at the second tab,
		// and over "  y" it would read "\tx\ny\n" instead of "\tx\n y\n".
		//
		// The next character still sets the line's own column, as for any line that starts with a tab:
		// a folded scalar keeps the break around a line that starts with white space,
		// and folds lines at the same column.
		if err := state.validateIndentAfterSpaceOnly(s.column); err != nil {
			return s.refuseMultiLine(ctx, err.Error())
		}
		state.firstLineIndentColumn = s.column

		fallthrough

	case c == '\t' && !state.isIndentColumn(s.column):
		// The tab is past the indentation, so it is content and is kept as written.
		ctx.addBufWithTab(c)
		if s.isFirstCharAtLine {
			// A content tab in the line's leading whitespace starts the content of a blank block,
			// as a space past the indentation does.
			// Without this, "|" over an empty line and "\t " would start at the space, after the tab.
			state.beganSpace(s.pos())
			// In leading whitespace the tab adds one to indentNum, as in the tab case of the scan loop.
			// Without this, indentNum would be 2 at column 4 for "  \t bar" under ">".
			s.indentNum++
		}
		s.progressColumn(ctx, 1)

	default:
		return s.readMultiLineContent(ctx, state, c)
	}

	return nil
}

// normalizeMultiLineBreak returns LF for a CR or a CRLF, and steps over the second byte of a CRLF.
//
// The origin keeps both bytes: only the value is normalized, and not the source text.
func (s *Scanner) normalizeMultiLineBreak(ctx *Context, c rune) rune {
	if c != '\r' {
		return c
	}

	if ctx.nextChar() == '\n' {
		ctx.addOriginBuf('\n')
		s.progress(ctx, 1)
	}

	return '\n'
}

// closeMultiLineAtEOS ends the block on the last character of the source.
func (s *Scanner) closeMultiLineAtEOS(ctx *Context, state *MultiLineState, c rune) error {
	// The line holds only spaces up to here:
	// updateIndent leaves isFirstCharAtLine set for every space of the run, so this tests the whole line.
	spaceOnlyLine := s.isFirstCharAtLine && c == ' '

	switch {
	case spaceOnlyLine:
		if state.addIndent(ctx, s.column) {
			state.beganSpace(s.pos())
		}
	case isNewLineChar(c):
		state.began(s.pos())
		ctx.addBuf(c)
	default:
		// A line that ends here without content is empty,
		// and l-empty allows it s-indent(<n), less than the header's width.
		// Checking it against that width would reject every document
		// whose block scalar both gives its indentation and keeps its trailing blank lines.
		//
		// A source that ends on such a line gets here and not to readMultiLineBreak,
		// where a line break marks the line as empty.
		// Both must accept it: "k: >1-\n  1\n " is as valid as "k: >1-\n  1\n \n".
		//
		// Make the same checks on the line's first character
		// as readMultiLineContent and the tab cases of scanMultiLine.
		// Without them, ">-" over "   " over "#" would read as "\n#", and ">-" over "   '" over a tab as "'\n\t".
		// Both are errors when the source ends on a line break.
		tabOpensLine := s.isFirstCharAtLine && c == '\t'
		if tabOpensLine && state.isIndentColumn(s.column) {
			return s.refuseMultiLine(ctx, "found a tab character where an indentation space is expected")
		}
		if err := state.validateIndentAfterSpaceOnly(s.column); err != nil {
			return s.refuseMultiLine(ctx, err.Error())
		}
		switch {
		case tabOpensLine:
			// A line that starts with a tab is spaced text, as in scanMultiLine:
			// it sets the content's column if no line has, and its break stays.
			// If the break were folded, "k: >" over "  x" over "  \t" would read "x \t\n",
			// where the same document with a final line break reads "x\n\t\n".
			if state.firstLineIndentColumn == 0 {
				state.firstLineIndentColumn = s.column
			}
		default:
			state.updateIndentColumn(s.column)
			if err := state.validateIndentColumn(); err != nil {
				return s.refuseMultiLine(ctx, err.Error())
			}
			// The character is content,
			// and in a folded scalar the break before its line folds as in readMultiLineContent.
			// Without this, a last line of one character would keep that break:
			// "k: >-" over " a" over " b" would read "a\nb" instead of "a b".
			// A last line of two characters, such as " bc", folds in readMultiLineContent,
			// which reads its first character.
			state.updateNewLineInFolded(ctx, s.column)
		}
		state.began(s.pos())
		// A tab is content here.
		// addBuf would drop one at the start of the buffer, and "|" over a lone tab would read as "".
		ctx.addBufWithTab(c)
	}

	if !isNewLineChar(c) {
		// The source ends inside the scalar's last line.
		// The scalar reads as if the stream had its final line break, which [76] allows a processor to omit.
		// The chomping indicator then applies as usual: clip keeps one line feed, keep keeps it and strip drops it.
		// "foo: |" over "  x" reads as "x\n" with or without a newline after the x.
		// The YAML Test Suite asserts this with each of its no-final-newline variants (trailing-line-of-spaces/01,
		// trailing-whitespace-in-streams/02).
		//
		// By [165] alone, the <end-of-input> alternative of b-chomped-last gives the value no break to keep,
		// so a clipped scalar would lose its line feed because of how the file ends.
		// Add the break to the value only: the origin is the source text.
		ctx.addBuf('\n')
		state.sawLineBreak = true
	}

	s.emitMultiLine(ctx, state)
	s.progressColumn(ctx, 1)

	return nil
}

// readMultiLineBreak ends a content line, and ends the block if the next line is a document marker.
func (s *Scanner) readMultiLineBreak(ctx *Context, state *MultiLineState, c rune) {
	ctx.addBuf(c)
	state.updateSpaceOnlyIndentColumn(s.column - 1)
	state.updateNewLineState()
	s.progressLine(ctx)

	if ctx.next() && foundDocumentSeparatorMarker(ctx.src[ctx.idx:]) {
		s.emitMultiLine(ctx, state)
		ctx.breakMultiLine()
	}
}

// readMultiLineContent reads a character past the indentation.
// The first one sets the column of the block's content.
func (s *Scanner) readMultiLineContent(ctx *Context, state *MultiLineState, c rune) error {
	if err := state.validateIndentAfterSpaceOnly(s.column); err != nil {
		return s.refuseMultiLine(ctx, err.Error())
	}

	state.updateIndentColumn(s.column)
	if err := state.validateIndentColumn(); err != nil {
		return s.refuseMultiLine(ctx, err.Error())
	}

	if col := state.lastDelimColumn(); col > 0 {
		s.lastDelimColumn = col
	}

	state.updateNewLineInFolded(ctx, s.column)
	state.began(s.pos())
	ctx.addBufWithTab(c)
	s.progressColumn(ctx, 1)

	return nil
}

// trailCommentEndsBlock reports whether c, the first character of its line past the indentation,
// starts a comment that ends the current block scalar.
//
// l-chomped-empty(n,t) closes a block scalar with l-trail-comments(n), which is s-indent(<n) c-nb-comment-text:
// a comment indented less than the content, after which only comment lines follow.
// The comment may be indented more than the block's parent, so the scan cannot rely on a dedent to end the block.
// Without this check, "k: |3-" over "  # c" and "|2-" over "#c" at the root would be rejected
// with "the content of a block scalar is indented less than the indicator in its header states".
//
// The content column is known once the header gives a width or a content line sets it.
// Before that, the first non-empty line sets it, and a '#' there is content.
func (s *Scanner) trailCommentEndsBlock(ctx *Context, c rune) bool {
	if c != '#' || !ctx.isMultiLine() {
		return false
	}
	state := ctx.getMultiLineState()

	return state.firstLineIndentColumn != 0 && s.column < state.firstLineIndentColumn
}

// emitMultiLine emits the token of the block read so far, and clears the buffers.
func (s *Scanner) emitMultiLine(ctx *Context, state *MultiLineState) {
	value := ctx.bufferedSrc()
	tk := token.MakeString(string(value), ctx.origin(), state.from(s.pos()))
	if lines, ok := s.emptyLinesToken(ctx, tk.Value, ctx.origin(), ctx.originStart); ok {
		tk = lines
	}
	ctx.addTokenValue(tk)
	ctx.clear()
}

// emptyLinesToken returns the content token of a block scalar whose value is blank, and false for any other.
// Such a value holds only line breaks and the spaces past the indentation:
// the empty lines a "|+" keeps, or "|3-" over a line of four spaces.
//
// Such content has no character to start the token at, so the two usual ways to position a token are wrong.
// token.MeasureOrigin counts the breaks at the start of the origin as the gap before the token:
// "- |+" over two empty lines at the end of the stream would read "\n\n" from a token of no width.
// A search in the source does not find the value when the document writes "\r\n" or "\r",
// and would put the token at column 0 with no width.
// A transform would then see the lines as filler between tokens.
//
// If the value holds a space, the token starts at the first space past the indentation,
// as TestABlockOfSpacesStartsAtItsFirstContentSpace checks.
// Otherwise it starts at the first byte after the header's line.
// It ends after the last line break, whatever the document uses as a line break,
// or at the end of the last line's blanks when the value keeps no final break.
// The breaks count as the token's trailing breaks, as they do when the search finds them.
//
// origin is the text read since the header, and starts at originStart.
func (s *Scanner) emptyLinesToken(ctx *Context, value, origin string, originStart int) (token.Token, bool) {
	if !ctx.isMultiLine() || value == "" || strings.Trim(value, " \t\r\n") != "" {
		return token.Token{}, false
	}

	start := originStart
	end := start + len(origin)
	line := 1 + lineBreaksIn(ctx.src[:start])
	pos := token.At(line, 1, start, s.indentNum)
	if space, ok := ctx.getMultiLineState().spaceOnlyStart(); ok && strings.Trim(value, "\r\n") != "" {
		pos = space
	}
	switch last := strings.LastIndexAny(origin, "\r\n"); {
	case strings.HasSuffix(value, "\n") && lastLineHoldsContent(value, origin):
		// The source ends on a line of blank content with no break.
		// The value's final break is the one chomping adds, so the token ends at the end of that line.
		// Otherwise the token of "|" over an empty line and "\t " would end before the tab, ahead of its own start.
		end = start + len(origin)
	case strings.HasSuffix(value, "\n") && last >= 0:
		end = start + last + 1
	case !strings.HasSuffix(value, "\n"):
		// The value ends with the last line's blanks, and the break after them belongs to no token.
		end = start + len(strings.TrimRight(origin, "\r\n"))
	}

	return token.Assemble(token.StringType, value, pos, token.Extent{
		End: end, EndLine: int(pos.Line), Trailing: lineBreaksIn(ctx.src[pos.Offset():end]),
	}), true
}

// lastLineHoldsContent reports whether the last line of origin holds content of value.
// origin is the text read since a block scalar's header.
//
// If the last line holds content, value without its trailing breaks has as many line breaks as origin:
// the value "\n\t \n" ends with the break that clip chomping adds, and the origin "\n\t " has no break after the tab.
// If origin ends on a break or on a line of indentation, it has one break more.
func lastLineHoldsContent(value, origin string) bool {
	return lineBreaksIn(strings.TrimRight(value, "\n")) == lineBreaksIn(origin)
}

// lineBreaksIn counts the line breaks in src.
// A "\r\n" counts as one.
func lineBreaksIn(src string) int {
	var n int
	for i := range len(src) {
		if c := src[i]; c == '\n' || (c == '\r' && (i+1 >= len(src) || src[i+1] != '\n')) {
			n++
		}
	}

	return n
}

// refuseMultiLine returns an error with the message msg for the block read so far.
//
// It also moves the cursor past the rejected character.
func (s *Scanner) refuseMultiLine(ctx *Context, msg string) error {
	tk := token.Invalid(ctx.origin(), s.pos())
	s.progressColumn(ctx, 1)

	return ErrInvalidToken(msg, tk)
}

// endMultiLine closes the current literal or folded scalar.
// fell reports whether the indentation dropped below the content, as opposed to a trailing comment ending the block.
//
// A block with no content has no content token yet, so endMultiLine adds an empty one.
// It returns an error for a header at column 1 when the indentation dropped.
func (s *Scanner) endMultiLine(ctx *Context, fell bool) error {
	if ctx.strayQuotedOnly {
		// addTokenValue dropped the content because it holds a character that is valid only in a quoted scalar,
		// so the header is still the last token.
		// Return the error for that character.
		// Otherwise ">" over " \x7f" over "0" would be rejected as a block with no content.
		return unprintableErr(ctx.src, ctx.quotedOnly[0])
	}
	if tk := ctx.lastToken(); tk != nil {
		// Test the column of a header only.
		// For a keep scalar with only empty lines, "keep: |+" over a blank line, the last token is the content,
		// which is at column 1 of the blank line.
		//
		// Test it only when the indentation ended the block:
		// a header at column 1 under a key, "a:" over "|" over "b: c", leaves its value no content.
		// When a trailing comment ended the block, a header at column 1 is at the root,
		// and "|2-" over "#c" is an empty scalar.
		if fell && tk.Position.Column == 1 && (tk.Type == token.LiteralType || tk.Type == token.FoldedType) {
			return ErrInvalidToken("a block scalar header at column 1 has no content below it", token.Invalid(ctx.origin(), s.pos()))
		}
		if tk.Type != token.StringType {
			ctx.addTokenValue(token.MakeString("", "", s.pos()))
		}
	}
	ctx.breakMultiLine()

	return nil
}

func (s *Scanner) scanMultiLineHeader(ctx *Context, header rune) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName(header) {
		return false, nil
	}

	if err := s.scanMultiLineHeaderOption(ctx, header); err != nil {
		return false, err
	}
	s.progressLine(ctx)
	// Reset the buffer here, after the cursor has passed the whole header line,
	// and not inside scanMultiLineHeaderOption.
	// resetBuffer records the start of the next origin,
	// and until progressLine the cursor is before the indicators and the break that ends the header.
	// An earlier reset would start the block scalar's content at its '|' or '>'.
	ctx.resetBuffer()

	// A "---" or "..." at the start of the next line ends the block before any content,
	// as it does in readMultiLineBreak after a content line: c-forbidden excludes a marker from any content.
	// Without this check, "|" over "---" would read as "---\n" in one document.
	// The block is empty, and "---" opens a second document.
	if ctx.isMultiLine() && foundDocumentSeparatorMarker(ctx.src[ctx.idx:]) {
		s.emitMultiLine(ctx, ctx.getMultiLineState())
		ctx.breakMultiLine()
	}

	return true, nil
}

// scanMultiLineHeaderOption reads a block scalar's header to the end of its line, and emits the header token.
//
// The indicators follow the "|" or ">", then an optional comment.
// See [MultiLineState] for the indicators.
// The content starts on the next line, so this function stops at the line break.
func (s *Scanner) scanMultiLineHeaderOption(ctx *Context, header rune) error {
	// headerIndex is the position of the indicator in the origin, which also holds the indentation before it.
	// The comment's position counts from the indicator.
	headerIndex := len(ctx.origin())
	ctx.addOriginBuf(header)
	// As in scanTag, the offset advances over the indicator, and the header's own position is taken before that step.
	headerPos := s.pos()
	s.progress(ctx, 1) // skip '|' or '>' character

	// The range gives idx in bytes, which endPos uses to slice, while progressColumn advances in characters.
	//
	// The two differ when the header has a comment that is not all ASCII.
	var (
		bytesRead int
		progress  int
		chars     int
		crlf      bool
		endOfLine bool
	)

	for idx, c := range ctx.src[ctx.idx:] {
		bytesRead, progress = idx, chars
		chars++
		ctx.addOriginBuf(c)
		if isNewLineChar(c) {
			nextIdx := ctx.idx + idx + 1
			if c == '\r' && nextIdx < len(ctx.src) && ctx.src[nextIdx] == '\n' {
				crlf = true
				continue // process \n in the next iteration
			}
			endOfLine = true

			break
		}
	}

	if !endOfLine {
		// The source ends with the header and no line break, so every character read belongs to the header.
		// Stopping at the last one would drop it:
		// the header "1#" would read as "1", without the '#' that makes it malformed.
		bytesRead, progress = len(ctx.src)-ctx.idx, chars
	}
	endPos := ctx.idx + bytesRead
	if crlf {
		endPos--
	}

	value := strings.TrimRight(ctx.source(ctx.idx, endPos), " ")
	commentValueIndex := strings.Index(value, "#")
	opt := value
	if commentValueIndex > 0 {
		// s-b-comment requires s-separate-in-line before c-nb-comment-text.
		// So a '#' right after the indicators starts no comment, and is a character the header may not hold.
		if prev := value[commentValueIndex-1]; prev != ' ' && prev != '\t' {
			invalidMsg := "a comment must be separated from a block scalar header by a space"
			// Use headerPos, as for the option below: s.pos() has the offset after the indicator and the column on it.
			invalidTk := token.Invalid(ctx.origin(), headerPos)
			s.progressColumn(ctx, progress)

			return ErrInvalidToken(invalidMsg, invalidTk)
		}

		opt = value[:commentValueIndex]
	}
	opt = strings.TrimRightFunc(opt, func(r rune) bool {
		return r == ' ' || r == '\t'
	})

	if len(opt) != 0 {
		if err := validateMultiLineHeaderOption(opt); err != nil {
			invalidMsg := err.Error()
			// Use headerPos, the position of the indicator, and not s.pos().
			// s.pos() has the offset after the indicator and the column on it:
			// for "folded: > first line" the column would be that of the '>' and the offset that of the space after it.
			invalidTk := token.Invalid(ctx.origin(), headerPos)
			s.progressColumn(ctx, progress)
			return ErrInvalidToken(invalidMsg, invalidTk)
		}
	}

	if s.column == 1 {
		// A header at column 1 is the root of the document.
		// Its content has no level to be indented past, and may start at column 1 itself.
		// As elsewhere in the scanner, 0 means the root.
		s.lastDelimColumn = 0
	}

	// commentValueIndex is an index in value, and commentIndex an index in the origin,
	// which also holds the indentation before the header.
	// The comment is emitted only when value holds one.
	commentIndex := strings.IndexByte(ctx.origin(), '#')
	headerBuf := ctx.origin()
	if commentValueIndex > 0 && commentIndex > 0 {
		headerBuf = headerBuf[:commentIndex]
	}
	switch header {
	case '|':
		ctx.addTokenValue(token.MakeLiteral("|"+opt, headerBuf, headerPos))
		ctx.setLiteral(s.lastDelimColumn, opt)
	case '>':
		ctx.addTokenValue(token.MakeFolded(">"+opt, headerBuf, headerPos))
		ctx.setFolded(s.lastDelimColumn, opt)
	}

	// The break that ends the header line belongs to the header and not to the content:
	// c-b-block-header ends with s-b-comment.
	// So "k: |+" over "x: 1" holds no line and reads as "",
	// as in yaml/yaml-reference-parser, go.yaml.in/yaml/v3 and PyYAML.
	// Counted as content, that break would give the keep scalar a "\n" it does not hold.
	// scanMultiLine sets the flag when it reads a break of the content itself, such as an empty line under the header.
	ctx.getMultiLineState().sawLineBreak = false
	if commentValueIndex > 0 && commentIndex > 0 {
		comment := value[commentValueIndex+1:]
		// The comment is after the header, on the same line.
		// Compute its position without moving the scanner:
		// progressColumn below advances past the whole line, header included, so moving here would count twice.
		pos := headerPos
		fromHeader := headerBuf[headerIndex:]
		pos.SetOffset(pos.Offset() + len(fromHeader))
		pos.Column += posInt(utf8.RuneCountInString(fromHeader))
		ctx.addTokenValue(token.MakeComment(comment, ctx.origin()[len(headerBuf):], pos))
	}

	s.indentState = IndentStateKeep
	s.progressColumn(ctx, progress)

	return nil
}

// MultiLineState holds the settings from a block scalar's header, and the state of the scan through its content.
//
// A block scalar is a "|" or a ">" followed by indented lines:
//
//	text: |
//	  first line
//	  second line
//
// "|" keeps the line breaks and ">" folds them:
// those two lines read as "first line\nsecond line\n" under "|" and "first line second line\n" under ">".
// isLiteral is true for "|" and false for ">".
//
// The header may carry up to two indicators after the "|" or ">", in either order.
// opt holds them as written: "", "-", "+", "2", "2-", "-2".
// The spec calls the pair c-b-block-header(m,t), where m is the indentation indicator and t the chomping indicator.
//
// The indentation indicator is one digit, 1 to 9.
// Without it, the block takes its indentation from the first content line.
// That is ambiguous when the content itself begins with spaces:
// the text alone cannot separate indentation from content.
//
// The digit gives the width, counted from the column of the node that encloses the block.
// Everything past that width is content:
//
//	"a: |\n    text\n"    reads "text\n"      four spaces, all indentation
//	"a: |2\n    text\n"   reads "  text\n"    two stated, so two are content
//
// The chomping indicator applies to the line breaks at the end of the block.
// "-" strips them all, "+" keeps them all, and with neither the block keeps one:
//
//	"a: |-\n  text\n\n\n"  reads "text"
//	"a: |\n  text\n\n\n"   reads "text\n"
//	"a: |+\n  text\n\n\n"  reads "text\n\n\n"
//
// Both indicators are rare in documents written by hand, but each one changes the value of the scalar.
type MultiLineState struct {
	// opt holds the header's indicators as written, or "" if there are none.
	//
	// It holds at most one of each, in either order.
	// validateMultiLineHeaderOption checks this.
	opt string
	// indentIndicator holds the width given in the header, or 0 if there is none.
	// Do not use firstLineIndentColumn instead:
	// without a width in the header it starts at 0, and the first content line then sets it.
	indentIndicator int
	// parentColumn is the column of the node that encloses the block, or 0 at the root of a document.
	// Content must be past it.
	parentColumn                     int
	firstLineIndentColumn            int
	prevLineIndentColumn             int
	lineIndentColumn                 int
	lastNotSpaceOnlyLineIndentColumn int
	spaceOnlyIndentColumn            int
	// start is the position of the content's first byte in the source, recorded when that byte is read.
	//
	// The scan cuts the token at the end of the block, when the cursor no longer gives the content's start.
	start token.Position
	// spaceStart is the position of the first space past the indentation, for a block whose content is only spaces.
	// See beganSpace.
	spaceStart token.Position

	// The five fields below take one byte each.
	// Keep them together, as in Scanner and Context.
	// Context holds a MultiLineState by value, in block, so the 8 bytes of padding this saves are also saved there.

	hasSpaceStart bool
	foldedNewLine bool

	// sawLineBreak records that the content of this block scalar held a line break.
	//
	// Under '+', a block with an empty buffer then still keeps one break.
	// If the source ended at the header, there was no break to keep.
	sawLineBreak bool
	hasStart     bool
	isLiteral    bool
}

func (s *MultiLineState) lastDelimColumn() int {
	if s.firstLineIndentColumn == 0 {
		return 0
	}
	return s.firstLineIndentColumn - 1
}

func (s *MultiLineState) updateIndentColumn(column int) {
	if s.firstLineIndentColumn == 0 {
		s.firstLineIndentColumn = column
	}
	if s.lineIndentColumn == 0 {
		s.lineIndentColumn = column
	}
}

func (s *MultiLineState) updateSpaceOnlyIndentColumn(column int) {
	if s.firstLineIndentColumn != 0 {
		return
	}
	s.spaceOnlyIndentColumn = column
}

// validateIndentAfterSpaceOnly returns an error if a leading empty line of a block scalar is indented past its content.
//
// YAML 1.2 allows s-indent(<n) for l-empty, so an empty line may hold fewer spaces than the block, and not more.
// The block takes its indentation from the first non-empty line,
// and a deeper empty line above it would make that indentation ambiguous.
func (s *MultiLineState) validateIndentAfterSpaceOnly(column int) error {
	if s.firstLineIndentColumn != 0 {
		return nil
	}
	if s.spaceOnlyIndentColumn > column {
		return errors.New("a leading empty line of a block scalar holds more spaces than its first content line")
	}
	return nil
}

// validateIndentColumn returns an error if a content line is indented less than the width given in the header.
//
// c-indentation-indicator gives the block's indentation, counted from the column of the node that encloses it,
// so a line indented less is not content of this block.
// Without a width in the header indentIndicator is 0, the first content line gives the indentation,
// and there is nothing to check.
func (s *MultiLineState) validateIndentColumn() error {
	if s.indentIndicator == 0 {
		return nil
	}
	if s.firstLineIndentColumn > s.lineIndentColumn {
		return errors.New("the content of a block scalar is indented less than the indicator in its header states")
	}
	return nil
}

func (s *MultiLineState) updateNewLineState() {
	s.prevLineIndentColumn = s.lineIndentColumn
	if s.lineIndentColumn != 0 {
		s.lastNotSpaceOnlyLineIndentColumn = s.lineIndentColumn
	}
	s.foldedNewLine = true
	s.lineIndentColumn = 0
}

// isIndentColumn reports whether column, at the start of a line, is inside the block's indentation.
//
// Before the first content line sets the indentation, the columns up to the parent's are inside it.
// The content of a root block scalar may start at column 1:
// s-l+block-node(-1, block-in) gives it n = -1,
// and s-indent(0) matches nothing, so "|" over a tab and "x" reads "\tx\n".
// Section 6.1 forbids a tab in the indentation, and this tab is after it.
func (s *MultiLineState) isIndentColumn(column int) bool {
	if s.firstLineIndentColumn == 0 {
		return column <= s.parentColumn
	}
	return s.firstLineIndentColumn > column
}

// addIndent reads a space at the start of a line, and reports whether it is content.
// A space past the width set by the block's first line is content, which addIndent adds to the buffer.
// A space inside that width is indentation.
func (s *MultiLineState) addIndent(ctx *Context, column int) bool {
	if s.firstLineIndentColumn == 0 {
		return false
	}

	// firstLineIndentColumn is set, so it is the column where the content starts.
	if column < s.firstLineIndentColumn {
		return false
	}

	// updateNewLineState sets foldedNewLine at every line break.
	if !s.isLiteral && s.foldedNewLine {
		s.foldedNewLine = false
	}
	// addBuf drops a leading space, so this appends to the buffer directly.
	ctx.buf = append(ctx.buf, ' ')
	ctx.notSpaceCharPos = len(ctx.buf)

	return true
}

// updateNewLineInFolded folds the break above this line into a space, in a folded block
// when this line starts at the same column as the previous one.
func (s *MultiLineState) updateNewLineInFolded(ctx *Context, column int) {
	if s.isLiteral {
		return
	}

	if !s.foldedNewLine {
		return
	}
	var (
		lastChar     byte
		prevLastChar byte
	)
	if len(ctx.buf) != 0 {
		lastChar = ctx.buf[len(ctx.buf)-1]
	}
	if len(ctx.buf) > 1 {
		prevLastChar = ctx.buf[len(ctx.buf)-2]
	}
	if s.lineIndentColumn == s.prevLineIndentColumn {
		// ---
		// >
		//  a
		//  b
		if lastChar == '\n' {
			ctx.buf[len(ctx.buf)-1] = ' '
		}
	} else if s.prevLineIndentColumn == 0 && s.lastNotSpaceOnlyLineIndentColumn == column {
		// prevLineIndentColumn is 0 when the previous line holds only indentation and a line break.
		// In this case, remove the last line break.
		// ---
		// >
		//  a
		//
		//  b
		if lastChar == '\n' && prevLastChar == '\n' {
			ctx.buf = ctx.buf[:len(ctx.buf)-1]
			ctx.notSpaceCharPos = len(ctx.buf)
		}
	}
	s.foldedNewLine = false
}

// hasTrimAllEndNewlineOpt reports whether the header has the "-" of "|-",
// which strips every line break at the end of the block.
// The "-" may be before or after the indentation indicator.
func (s *MultiLineState) hasTrimAllEndNewlineOpt() bool {
	return strings.HasPrefix(s.opt, "-") || strings.HasSuffix(s.opt, "-")
}

// hasKeepAllEndNewlineOpt reports whether the header has the "+" of "|+",
// which keeps every line break at the end of the block.
//
// With neither "+" nor "-" the block is clipped: it keeps one break however many the document has.
func (s *MultiLineState) hasKeepAllEndNewlineOpt() bool {
	return strings.HasPrefix(s.opt, "+") || strings.HasSuffix(s.opt, "+")
}

// began records pos as the start of the block scalar's content, on the first call only.
func (s *MultiLineState) began(pos token.Position) {
	if s == nil || s.hasStart {
		return
	}
	s.start, s.hasStart = pos, true
}

// beganSpace records pos as the position of the first space past the block's indentation, on the first call only.
//
// Callers do not call began for such a space.
// A content line may start with spaces past the indentation,
// and the token starts at the first character after them, as the position tests check.
// In a block with only such spaces there is no other character,
// and spaceStart is the only record of the content's start.
func (s *MultiLineState) beganSpace(pos token.Position) {
	if s == nil || s.hasSpaceStart {
		return
	}
	s.spaceStart, s.hasSpaceStart = pos, true
}

// from returns the start of the content, or now if the block has none.
//
// Content of only spaces starts at the first one past the indentation.
func (s *MultiLineState) from(now token.Position) token.Position {
	switch {
	case s == nil:
		return now
	case s.hasStart:
		return s.start
	case s.hasSpaceStart:
		return s.spaceStart
	default:
		return now
	}
}

// spaceOnlyStart returns the start of the content of a block that holds only spaces, and false for any other block.
func (s *MultiLineState) spaceOnlyStart() (token.Position, bool) {
	if s == nil || s.hasStart || !s.hasSpaceStart {
		return token.Position{}, false
	}

	return s.spaceStart, true
}

// validateMultiLineHeaderOption checks the indicators of a block scalar header.
//
// c-b-block-header(m,t) allows one indentation indicator and one chomping indicator, both optional, in either order.
//
// Any other character is an error, and so are two indicators of the same kind.
//
// opt is the text between the "|" or ">" and the end of its line, without any comment.
// A valid one has at most one digit 1 to 9, and at most one of "-" or "+".
// See [MultiLineState] for their effects.
//
// Example: "|--" is an error.
// Trimming one indicator off each end and testing the rest would accept it.
func validateMultiLineHeaderOption(opt string) error {
	var chomping, indentation bool

	for _, c := range opt {
		switch {
		case c == '-' || c == '+':
			if chomping {
				return fmt.Errorf("a block scalar header cannot take this option: %q", opt)
			}
			chomping = true
		case c >= '1' && c <= '9':
			// c-indentation-indicator is ns-dec-digit without '0', because a block needs some indentation.
			if indentation {
				return fmt.Errorf("a block scalar header cannot take this option: %q", opt)
			}
			indentation = true
		default:
			return fmt.Errorf("a block scalar header cannot take this option: %q", opt)
		}
	}

	return nil
}
