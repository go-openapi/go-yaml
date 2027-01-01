// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"errors"
	"iter"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/internal/nocopy"
	"github.com/go-openapi/go-yaml/internal/probe"
	"github.com/go-openapi/go-yaml/token"
)

// Scanner reads a YAML source and returns its tokens, one at a time.
//
// A Scanner may be allocated inside another data structure. Call [Scanner.Init] before reading from it.
//
// # Performance
//
// The scanner counts offsets, lines and columns in int. [token.Position] packs the offset in 40 bits, which caps a
// source below 1 TiB, and stores lines and columns as int32. See maxSourceLen and lineLimits.
type Scanner struct {
	// quoted holds a rewritten quoted scalar. It is kept between tokens.
	quoted []byte
	// current line of the cursor, counting from 1.
	line int
	// current column of the cursor, counting from 1.
	column int
	// lastDelimColumn holds the column of the "-", the "?" or the mapping key that introduced the current construct.
	// Every further line of that construct must be indented past it.
	lastDelimColumn int
	// indentNum counts the spaces at the start of this line.
	indentNum              int
	startedFlowSequenceNum int
	startedFlowMapNum      int
	// flowOpen holds the indicator that opened each flow collection still open, '[' or '{', the innermost last.
	// A closer that does not match the innermost one is an error: "[{]}" closes a mapping with a ']'.
	flowOpen []byte
	// flowIndent holds the indentation of the line that opened the outermost flow collection.
	// Every further line of that collection must be indented past it.
	flowIndent int
	// flowOpenOffset and flowOpenLine record where the outermost flow collection opened, for a key that is one.
	flowOpenOffset int
	flowOpenLine   int
	indentState    IndentState
	// savedPos holds the start position of a token.
	// hasSavedPos records whether savedPos is set.
	savedPos token.Position
	// initErr holds the error Init found in the source.
	// The first scan returns it.
	initErr error
	// lookback fills in the BlankLineAbove and CommentBreaksAbove of each token, from the tokens emitted before it.
	lookback token.Lookback
	// ctx holds the cursor into the source and the tokens read but not yet taken.
	// It lasts for the whole source, so a scan can stop on a token and continue from there.
	ctx Context
	// err holds the error that stopped the scan.
	// Once set it stays set.
	// The scanner returns the tokens it had already read, then stops.
	err error

	// ===================================================================
	// The fields below take one byte each. Keep them together:
	// scattered among the words above, they would cost the struct 24 bytes of padding for the whole scan.
	// ===================================================================

	// schema selects the tag resolution applied to plain scalars. See [Scanner.SetSchema].
	schema token.Schema

	// deepIndent records that a line of this document opened with indentEager spaces or more.
	//
	// A document that has indented this deep once usually does so again.
	// indentRun then skips the probe, and reads a line's leading spaces eight bytes at a time from the first one.
	deepIndent bool
	// isFirstCharAtLine records that the scan has read only indentation on this line.
	// updateIndent reads it for every character.
	isFirstCharAtLine bool

	// indentHasTab records a tab in this line's leading whitespace.
	//
	// s-indent(n) introduces block structure and allows only spaces, so an entry on such a line introduces nothing.
	indentHasTab bool
	// isAnchor, isAlias and isDirective record the kind of the current token,
	// where it changes the meaning of a space or a ":" after it.
	isAnchor    bool
	isAlias     bool
	isDirective bool
	hasSavedPos bool
	// laxIndent skips the indentation checks of quoted scalars and flow collections. See [Scanner.SetLaxIndent].
	laxIndent bool
	// directivesOpen records that the scan has read a directive and not yet the "---" that must follow it.
	// l-directives-document is l-directive+ l-explicit-document,
	// and allows no document prefix between the two, so a byte order mark there opens no document.
	directivesOpen bool

	// firstLine numbers the first line of the source. See [Scanner.SetFirstLine].
	firstLine int
}

// Init sets s to read src from its first byte, and clears the state of any previous source.
//
// Init does not copy src.
// The tokens refer to it: an unchanged scalar is a slice of src.
// Do not write to src while those tokens are in use.
//
// The schema returns to [token.Schema12]. Call [Scanner.SetSchema] after Init, not before it.
//
// Init calls [Scanner.Reset] first, which keeps the grown buffers and clears everything else.
// A reused Scanner starts from the state of a new one, wherever the previous scan stopped.
//
// Init rejects a source longer than maxSourceLen,
// or with a line, an indent or a line count that a [token.Position] cannot hold.
// [Scanner.Err] returns the error after the first read.
func (s *Scanner) Init(src []byte) {
	s.Reset()

	// The scanner reads one buffer as a string and as bytes, and neither conversion copies.
	// The scan holds a string because token.Token.Value is a string, and an unchanged scalar is a slice of this one.
	// Context.reset takes the bytes back out for the swar word loads, which cannot read a string.
	// See the README.
	text := nocopy.String(src)
	held, err := validateSource(text)
	s.initErr = err
	s.reset(text)
	s.ctx.quotedOnly = held
}

// InitJSON sets s to read src as [Scanner.Init] does, and checks it as JSON text instead of a YAML stream.
//
// A JSON string may hold two kinds of character that c-printable excludes:
// DEL, and the code points above 0x7f that YAML leaves out, such as U+FFFE and U+FFFF.
// InitJSON accepts them.
// It rejects the characters JSON rejects anywhere in its text:
// a byte that is part of no character,
// and a control character below 0x20 other than tab, line feed and carriage return.
func (s *Scanner) InitJSON(src []byte) {
	s.Reset()

	text := nocopy.String(src)
	s.initErr = validateJSONSource(text)
	s.reset(text)
}

// SetSchema selects the YAML schema that plain scalars resolve against.
//
// A scanner starts on [token.Schema12], and [Scanner.Init] restores it.
// Call SetSchema after Init.
//
// The schema determines the type of a plain scalar.
//
// YAML 1.1 resolves "0100" to 64 and "no" to false; YAML 1.2 resolves them to 100 and the string "no".
//
// The scanner applies the schema as set, and never infers one from the source.
// The default schema is YAML 1.2.
//
// # Interaction with the parser
//
// The parser reads the "%YAML" directive, which sets the schema of one document.
// It calls SetSchema after reading the directive and before reading the document's first token.
//
// The option that sets the default schema belongs to the parser.
//
// A schema set during a scan applies from the next scalar.
func (s *Scanner) SetSchema(schema token.Schema) {
	s.schema = schema
	s.ctx.schema = schema
}

// SetLaxIndent accepts the further lines of a quoted scalar
// or of a flow collection at any indentation, as libyaml does.
//
// The quotes and the brackets delimit these constructs, so their content reads the same.
// Plain scalars and block collections keep their indentation rules,
// and a document marker inside a quoted scalar is still an error.
//
// Init clears it: call SetLaxIndent after Init.
func (s *Scanner) SetLaxIndent(lax bool) {
	s.laxIndent = lax
}

// SetFirstLine numbers the first line of the source n instead of 1.
// Use it for a source cut out of a longer stream.
//
// The offsets still count from the start of the source.
// SetFirstLine caps n, so that no line number of the source exceeds the int32 of a [token.Position].
// Init sets the number back to 1: call SetFirstLine after Init, before the first token.
func (s *Scanner) SetFirstLine(n int) {
	n = max(min(n, math.MaxInt32-s.ctx.size), 1)
	s.line, s.firstLine = n, n
	s.initErr = s.shifted(s.initErr)
}

// Schema returns the schema that plain scalars resolve against.
func (s *Scanner) Schema() token.Schema { return s.schema }

// Err returns the error that stopped the scan, or nil.
func (s *Scanner) Err() error {
	return s.err
}

// Tokens returns an iterator over the tokens of the source, by value.
//
// This is the push iterator.
// The scan passes each token straight to the loop and buffers none of them.
//
// Use [Scanner.NextToken] when the caller cannot be driven by an iterator.
//
// The loop ends at the end of the source, or at an error.
// Call [Scanner.Err] afterwards to tell the two apart.
// After a break, a further call to Tokens or NextToken continues with the next token.
//
// # Performance
//
// The push iterator is faster than [Scanner.NextToken] by 15 to 20 nanoseconds a token (about 10%).
//
// It also allocates slightly fewer bytes, because the slice of pending tokens never grows.
//
// The gain is larger on cheap flow tokens (about 20%) than on large block scalars (about 4%).
// Each NextToken call re-enters scan, appends the token to pending and copies it back out.
func (s *Scanner) Tokens() iter.Seq[token.Token] {
	return func(yield func(token.Token) bool) {
		// Yield the tokens NextToken left in the buffer first.
		for {
			tk, ok := s.ctx.popValue()
			if !ok {
				break
			}
			if !yield(tk) {
				return
			}
		}

		s.ctx.yield = yield
		s.ctx.stopped = false
		defer func() {
			s.ctx.yield = nil
			s.ctx.stopped = false
		}()

		for !s.ctx.stopped {
			if s.err != nil {
				return
			}
			if err := s.initErr; err != nil {
				s.initErr = nil
				s.stop(err)

				continue
			}
			if !s.ctx.next() {
				return
			}
			if err := s.scan(&s.ctx); err != nil {
				s.stop(err)

				continue
			}
		}
	}
}

// NextToken returns the next token of the source by value, and false when there are no more.
//
// This is the pull iterator.
//
// An error stops the scan.
// NextToken first returns the tokens read before the error, then the token that carries it.
// It then always returns false, and [Scanner.Err] returns the error.
//
// # Performance
//
// The scanner reuses the space of the tokens already returned,
// so it holds a block or two whatever the document's length.
// The caller holds its own copy of each token, which stays valid after the next call.
func (s *Scanner) NextToken() (token.Token, bool) {
	for {
		if tk, ok := s.ctx.popValue(); ok {
			return tk, true
		}
		if s.err != nil {
			return token.Token{}, false
		}
		if err := s.initErr; err != nil {
			s.initErr = nil
			s.stop(err)

			continue
		}
		if !s.ctx.next() {
			return token.Token{}, false
		}
		if err := s.scan(&s.ctx); err != nil {
			s.stop(err)

			continue
		}
	}
}

// Reset clears the source and all the state of the last scan, and keeps the capacity of the buffers.
// The Scanner reads nothing until [Scanner.Init] gives it a source.
func (s *Scanner) Reset() {
	s.ctx.Reset()
	*s = Scanner{quoted: s.quoted[:0], flowOpen: s.flowOpen[:0], ctx: s.ctx}
}

// unprintable returns the error for the first character
// that is valid only in a quoted scalar and was found outside one.
func (s *Scanner) unprintable(ctx *Context) error {
	return s.shifted(unprintableErr(ctx.src, ctx.quotedOnly[0]))
}

// shifted renumbers the line of an error, counted from the start of the source,
// to start from the line SetFirstLine set.
func (s *Scanner) shifted(err error) error {
	if invalid, ok := errors.AsType[*InvalidTokenError](err); ok && invalid.Token != nil {
		at := invalid.Token.Position
		at.Line += posInt(s.firstLine - 1)
		// The token also holds the line it ends on, so build it again.
		invalid.Token = token.Invalid(invalid.Token.Value, at)
	}

	return err
}

// scan reads the source until it has a token, and buffers that token in ctx.
//
// The cursor stays where scan stopped, so the next call continues from there.
//
// scan consumes the character that produced the token before it returns, so nothing is read twice.
// emitted counts the tokens ctx already held, so a token left by another call does not end this one at once.
//
//nolint:gocyclo,cyclop,maintidx,gocognit // one case per YAML indicator character
func (s *Scanner) scan(ctx *Context) error {
	emitted := ctx.buffered()

	for ctx.next() {
		if ctx.strayQuotedOnly {
			return s.unprintable(ctx)
		}
		if ctx.stopped || ctx.buffered() > emitted {
			return nil
		}
		c := ctx.currentChar()

		if c == byteOrderMark {
			if err := s.checkByteOrderMark(ctx); err != nil {
				return err
			}

			// A plain scalar that ends the line before is still buffered:
			// the scan cuts one only after it has checked that the next line does not continue it.
			// Cut it here, before resetBuffer drops it.
			// Without this, "a: 1" over a mark over "---" reads a as null.
			s.addBufferedTokenIfExists(ctx)

			// The mark opens a document prefix and is not content.
			// Step over it and count its bytes, because an offset addresses the source as the caller passed it.
			s.progress(ctx, 1)
			ctx.resetBuffer()

			continue
		}

		// First, update the IndentState.
		// It is Up, Down or Equal for the first character of a line, and Keep for the others.
		opensLine := s.isFirstCharAtLine
		s.updateIndent(ctx, c)

		// A '#' at the start of a line ends a block scalar when it is indented less than the scalar's content.
		// See trailCommentEndsBlock.
		endsBlock := s.isChangedToIndentStateDown() || (opensLine && s.trailCommentEndsBlock(ctx, c))

		// When the indentation goes down, cut the text buffered so far as a token.
		if endsBlock {
			s.addBufferedTokenIfExists(ctx)
		}

		if ctx.isMultiLine() {
			if !endsBlock {
				if err := s.scanMultiLine(ctx, c); err != nil {
					return err
				}
				continue
			}
			if err := s.endMultiLine(ctx, s.isChangedToIndentStateDown()); err != nil {
				return err
			}
		}

		if s.isDirective && s.inDirectiveWord(ctx, c) {
			// YAML 1.2.2 section 6.8: a directive's name and parameters are ns-char+ each,
			// so an indicator inside one is text.
			// The dispatch below would reject the name in "%%YAML 1.2" as a plain scalar starting with '%',
			// and open a quoted scalar in "%'YAML 1.2".
			ctx.addBuf(c)
			ctx.addOriginBuf(c)
			s.progressColumn(ctx, 1)

			continue
		}

		switch c {
		case '{':
			if s.scanFlowMapStart(ctx) {
				continue
			}
		case '}':
			scanned, err := s.scanFlowMapEnd(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
			if err := s.scanPlainFirst(ctx, c); err != nil {
				return err
			}
		case '.':
			if s.scanDocumentEnd(ctx) {
				continue
			}
		case '<':
			if s.scanMergeKey(ctx) {
				continue
			}
		case '-':
			if s.scanDocumentStart(ctx) {
				continue
			}
			// Inside a flow collection a '-' never starts a sequence entry,
			// so scanFlowDash checks it before scanSequence does.
			if err := s.scanFlowDash(ctx); err != nil {
				return err
			}
			scanned, err := s.scanSequence(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '[':
			if s.scanFlowArrayStart(ctx) {
				continue
			}
		case ']':
			scanned, err := s.scanFlowArrayEnd(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
			if err := s.scanPlainFirst(ctx, c); err != nil {
				return err
			}
		case ',':
			if s.scanFlowEntry(ctx, c) {
				continue
			}
			if err := s.scanPlainFirst(ctx, c); err != nil {
				return err
			}
		case ':':
			scanned, err := s.scanMapDelim(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '|', '>':
			scanned, err := s.scanMultiLineHeader(ctx, c)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '!':
			scanned, err := s.scanTag(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '%':
			scanned, err := s.scanDirective(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
			if err := s.scanPlainFirst(ctx, c); err != nil {
				return err
			}
		case '?':
			if err := s.scanFlowQuestion(ctx); err != nil {
				return err
			}
			scanned, err := s.scanMapKey(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '&':
			scanned, err := s.scanAnchor(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '*':
			scanned, err := s.scanAlias(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '#':
			scanned, err := s.scanComment(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
			if err := s.scanCommentIndicator(ctx); err != nil {
				return err
			}
		case '\'':
			scanned, err := s.scanSingleQuoted(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '"':
			scanned, err := s.scanDoubleQuoted(ctx)
			if err != nil {
				return err
			}
			if scanned {
				continue
			}
		case '\r', '\n':
			if err := s.checkFlowIndent(ctx); err != nil {
				return err
			}
			s.scanNewLine(ctx, c)
			continue
		case ' ':
			if s.scanWhiteSpace(ctx) {
				continue
			}
		case '@', '`':
			if err := s.scanReservedChar(ctx, c); err != nil {
				return err
			}
		case '\t':
			if s.isAnchor || s.isAlias {
				// The tab separates a property from its node, as a space does in scanWhiteSpace.
				// Check it before the two indentation tests below, because both consume the tab and read on.
				// At the root of a document lastDelimColumn is 0 and the buffer holds the anchor's name,
				// so "&a1\t>-" would take the first branch and the anchor would be cut as "a1>-".
				s.endsProperty(ctx)
			}

			if s.isDirective {
				// The tab separates a directive's name and its parameters, as a space does in scanWhiteSpace.
				// Read as indentation or content, it would join them:
				// "%YAML\t1.1" would be a directive named "YAML1.1", and "%YAML 1\t.1" the version 1.1.
				s.addBufferedTokenIfExists(ctx)
				s.progressColumn(ctx, 1)
				ctx.addOriginBuf(c)

				continue
			}

			// The tab counts as indentation in three places.
			// The first is inside a plain scalar at the root,
			// where lastDelimColumn is 0 (yaml-test-suite's spec-example-7-12-plain-lines).
			// The second is anywhere the last delimiter is left of the cursor.
			// The third is the leading whitespace of a line inside a flow collection,
			// which s-flow-line-prefix reads as separation: "{a: b" over "\tc" is {a: "b c"}.
			if (ctx.existsBuffer() && s.lastDelimColumn == 0) || s.lastDelimColumn < s.column ||
				(s.isFlowMode() && s.isFirstCharAtLine) {
				s.indentNum++
				ctx.addOriginBuf(c)
				if !s.isFirstCharAtLine && len(ctx.buf) > 0 {
					// A tab that follows a plain scalar's text on the same line is content:
					// nb-ns-plain-in-line is (s-white* ns-plain-char)*, and s-white is a space or a tab.
					// It goes into the buffer, and bufferedSrc drops it again when no text follows.
					ctx.addBuf(c)
				}

				// The tab always moves the column by one, as any character does.
				// bufferedToken finds the start of a scalar by counting the buffer back from the column,
				// so a tab left uncounted would put each later token of the line one column early:
				// the v of "k:\tv" at 1:3.
				s.progressColumn(ctx, 1)

				continue
			}

			scanned, err := s.scanTab(ctx, c)
			if err != nil {
				return err
			}

			if scanned {
				continue
			}
		}

		ctx.addBuf(c)
		ctx.addOriginBuf(c)
		s.progressColumn(ctx, 1)

		// No case above consumed c.
		// A letter or a digit matches no case either,
		// so when the next byte is one, take the whole run at once instead of one character per turn of this loop.
		//
		// The guard is here and not inside alnumRun,
		// so that a document of punctuation pays for a load and a compare and not for a call.
		//
		// A tab in a line's leading whitespace also gets here, and leaves isFirstCharAtLine set.
		// The next character is then the first of the line's content, and updateIndent has to read it.
		if alnumFastPath && !s.isFirstCharAtLine && ctx.idx < ctx.size && isAlnum(ctx.src[ctx.idx]) {
			s.takeAlnumRun(ctx, s.alnumRun(ctx))
		}
	}

	// The source has ended, and no quoted scalar held the next character that is valid only in one.
	if len(ctx.quotedOnly) > 0 {
		return s.unprintable(ctx)
	}

	s.addBufferedTokenIfExists(ctx)

	return nil
}

// pos returns the position of the cursor.
func (s *Scanner) pos() token.Position {
	return token.At(s.line, s.column, s.ctx.idx, s.indentNum)
}

func (s *Scanner) addBufferedTokenIfExists(ctx *Context) {
	if tk, ok := s.bufferedToken(ctx); ok {
		ctx.addTokenValue(tk)
	}
}

func (s *Scanner) bufferedToken(ctx *Context) (token.Token, bool) {
	if s.hasSavedPos {
		// The token starts at a saved position, so its text may span several lines.
		// bufferedToken finds its end from the origin.
		tk, ok := ctx.bufferedToken(s.savedPos, 0)
		s.hasSavedPos = false

		return tk, ok
	}
	line := s.line
	column := s.column - utf8.RuneCount(ctx.buf)
	offset := ctx.idx - len(ctx.buf)
	if ctx.isMultiLine() {
		line, column = s.multiLinePosition(ctx)
		if start, ok := ctx.getMultiLineState().spaceOnlyStart(); ok {
			// The content is only spaces, and a less indented line ends it.
			// The cursor has already read that line's indentation,
			// so an offset counted back from it would be inside that line,
			// where the value, a run of spaces, would match.
			// For "|6-" over a 13-space line over "      # c", the content would be on the comment's line,
			// and removing the comment could not remove the whole line.
			offset = start.Offset()
		}
	}

	// The token ends at the cursor, so its text ends on the line it starts on.
	// A block scalar is the exception: its value has its own line breaks, and the origin gives its end.
	endLine := line
	if ctx.isMultiLine() {
		endLine = 0
	}

	// Read the origin before cutting the token, which advances it.
	origin, originStart := ctx.origin(), ctx.originStart
	tk, ok := ctx.bufferedToken(token.At(
		line, column, offset, s.indentNum,
	), endLine)
	if lines, isLines := s.emptyLinesToken(ctx, tk.Value, origin, originStart); ok && isLines {
		return lines, true
	}

	return tk, ok
}

// multiLinePosition returns the line and column of a block scalar's content token.
//
// A block records its start position when it reads the first byte of its content, and the token uses that position.
// Both ways out of a block read it:
// emitMultiLine, which ends the block at the end of the source, and multiLinePosition, which serves a dedent.
//
// Do not compute the position from the cursor: that is wrong for a folded scalar.
// The buffer holds fewer breaks than the source, so counting them back from the cursor comes up short.
// The folded value is not a substring of the origin either,
// so a search for it fails and leaves the column at 0, as it would in twelve cases of the YAML Test Suite.
func (s *Scanner) multiLinePosition(ctx *Context) (int, int) {
	if state := ctx.getMultiLineState(); state != nil && state.hasStart {
		return int(state.start.Line), int(state.start.Column)
	}

	// The block read no content, so it recorded no start.
	// Count the column in characters up to the value in the original text.
	// It stays 0 when the text does not hold the value.
	line := s.line - newLineCount(ctx.buf)

	var column int
	if at := strings.Index(ctx.origin(), nocopy.String(ctx.buf)); at >= 0 {
		column = utf8.RuneCountInString(ctx.origin()[:at]) + 1
	}

	return line, column
}

// checkByteOrderMark returns an error unless YAML 1.2 allows a byte order mark at the cursor.
//
// nb-char excludes U+FEFF, so no node may hold one.
// Only l-document-prefix ::= c-byte-order-mark? l-comment* allows one.
// l-yaml-stream puts those prefixes at the start of the stream, after a document suffix,
// and before an explicit document.
//
// A mark inside a quoted scalar never gets here.
// nb-json accepts it like any other character, so scanDoubleQuote and scanSingleQuote read it as content.
// They reject one at the start of a scalar's next line, which holds indentation and not text.
func (s *Scanner) checkByteOrderMark(ctx *Context) error {
	if !ctx.opensADocumentPrefix() {
		// This line holds something other than a mark before this one, so it is not a prefix:
		// c-byte-order-mark opens l-document-prefix and allows no whitespace before it.
		return ErrInvalidToken(
			"found a byte order mark inside a line, where a node may not hold one",
			token.Invalid(string(byteOrderMark), s.pos()),
		)
	}
	if !s.documentOpensAtMark(ctx) {
		return ErrInvalidToken(
			"found a byte order mark where no document begins",
			token.Invalid(string(byteOrderMark), s.pos()),
		)
	}

	return nil
}

// documentOpensAtMark reports whether a document begins at the run of byte order marks under the cursor,
// which makes them a prefix.
//
// The look-ahead skips only the blank and comment lines a prefix may hold:
// a document has to begin at the first line that holds anything else.
func (s *Scanner) documentOpensAtMark(ctx *Context) bool {
	if s.directivesOpen {
		// This line is between directives and their "---": "%1" over a mark and "---" holds no prefix.
		return false
	}
	if s.line == s.firstLine {
		// This prefix opens the stream, where an editor writes its mark.
		return true
	}
	if tk := ctx.lastContentToken(); tk != nil && tk.Type == token.DocumentEndType {
		// A prefix may follow a document suffix.
		return true
	}

	rest := ctx.src[ctx.idx:]
	for strings.HasPrefix(rest, byteOrderMarkText) {
		rest = rest[len(byteOrderMarkText):]
	}

	line, tail, _ := strings.Cut(rest, "\n")
	if isDocumentMarker(strings.TrimSuffix(line, "\r")) {
		return true
	}
	if !blankOrComment(strings.TrimSuffix(line, "\r")) {
		return false
	}

	// Otherwise the prefix has to introduce an explicit document, after any comment lines.
	for tail != "" {
		line, tail, _ = strings.Cut(tail, "\n")
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "---") {
			return true
		}
		if !blankOrComment(line) {
			return false
		}
	}

	return false
}

// progressASCII advances by num bytes, which the caller has checked are num ASCII characters.
//
// It is progressColumn without the loop over characters: the column, the offset and the cursor all advance by num.
func (s *Scanner) progressASCII(ctx *Context, num int) {
	s.column += num
	ctx.idx += num
}

// progressColumn advances by num characters.
//
// The column counts characters and the offset counts bytes, so they advance by different amounts
// where the source is not ASCII.
func (s *Scanner) progressColumn(ctx *Context, num int) {
	s.column += num
	s.progress(ctx, num)
}

func (s *Scanner) progressLine(ctx *Context) {
	if s.indentNum >= indentEager {
		s.deepIndent = true
	}
	s.column = 1
	s.line++
	s.indentNum = 0
	s.isFirstCharAtLine = true
	s.indentHasTab = false
	s.isAnchor = false
	s.isAlias = false
	s.isDirective = false
	s.progress(ctx, 1)
}

// progress steps the cursor over num characters.
//
// [Context] holds the only cursor.
// See the README for the four fields that duplicated it in the Scanner,
// and the measurements taken when they were removed.
func (s *Scanner) progress(ctx *Context, num int) {
	ctx.progress(num)

	if probe.Enabled {
		probe.Count("scanner.progress", 1)
	}
}

// scanMergeKey cuts a "<<" key, and reports whether it did.
//
// A "<<" after the text of a plain scalar belongs to that text:
// "a<<: 1" has the key "a<<", and "x <<: 1" the key "x <<".
func (s *Scanner) scanMergeKey(ctx *Context) bool {
	if !ctx.isMergeKey() || ctx.existsBuffer() || s.inAnchorName('<') {
		// After '&' or '*', "<<" opens the name: "&<<: x" anchors x under the name "<<:".
		return false
	}

	s.lastDelimColumn = s.column
	ctx.addTokenValue(token.MakeMergeKey(ctx.origin()+"<<", s.pos()))
	s.progressColumn(ctx, 2)
	ctx.clear()

	return true
}

func (s *Scanner) scanSequence(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('-') {
		// After '&' or '*', a '-' is the name's first character: "&- x" anchors x under the name "-".
		return false, nil
	}

	nc := ctx.nextChar()
	if nc != 0 && nc != ' ' && nc != '\t' && !isNewLineChar(nc) {
		return false, nil
	}

	if s.tabStandsWhereAnEntryNeedsIndent(ctx) {
		invalidMsg := "a tab cannot stand for the indentation a sequence entry needs"
		invalidTk := token.Invalid(ctx.origin(), s.pos())
		s.progressColumn(ctx, 1)
		return false, ErrInvalidToken(invalidMsg, invalidTk)
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addOriginBuf('-')
	tk := token.MakeSequenceEntry(ctx.origin(), s.pos())
	s.lastDelimColumn = int(tk.Position.Column)
	ctx.addTokenValue(tk)
	s.progressColumn(ctx, 1)
	ctx.clear()
	return true, nil
}

// reset prepares a Scanner that Reset has cleared to scan text, without checking that text is a valid stream.
//
// It keeps text as the caller passed it.
// The scan steps over a byte order mark, so every offset addresses the caller's text.
// A token holds a slice of that same text, and copies nothing.
func (s *Scanner) reset(text string) {
	s.line = 1
	s.firstLine = 1
	s.column = 1
	s.isFirstCharAtLine = true
	s.ctx.reset(text)
	s.ctx.lookback = &s.lookback
	// A schema applies to one source, so Init does not keep it.
	s.schema = token.Schema12
	s.ctx.schema = s.schema
}

func (s *Scanner) clearState() {
	s.lastDelimColumn = 0
	s.indentNum = 0
}

// stop puts the scanner in error.
//
// It queues the token of err after the tokens already read, so that the caller receives it in source order.
func (s *Scanner) stop(err error) {
	s.err = err
	// Move the cursor to the end, so that nothing more is read,
	// and clear quotedOnly, so that the error's token is returned whatever it spans.
	s.ctx.idx = s.ctx.size
	s.ctx.quotedOnly = nil

	var invalidTokenErr *InvalidTokenError
	if errors.As(err, &invalidTokenErr) && invalidTokenErr.Token != nil {
		s.ctx.addToken(invalidTokenErr.Token)
	}
}

// isDocumentMarker reports whether a line opens with "---" or "...".
//
// # YAML spec
//
//   - "---" marks the start of a document in a stream
//   - "..." marks the end of a document in a stream (it doesn't imply the start of a new document)
func isDocumentMarker(line string) bool {
	return strings.HasPrefix(line, "---") || strings.HasPrefix(line, "...")
}

// blankOrComment reports whether a line is blank or holds only a comment.
func blankOrComment(line string) bool {
	trimmed := strings.TrimLeft(line, " \t")

	return trimmed == "" || strings.HasPrefix(trimmed, "#")
}

// newLineCount counts the line breaks in src.
// A "\r\n" pair counts as one.
func newLineCount(src []byte) int {
	size := len(src)
	var cnt int
	for i := 0; i < size; i++ {
		c := src[i]
		switch c {
		case '\r':
			if i+1 < size && src[i+1] == '\n' {
				i++
			}
			cnt++
		case '\n':
			cnt++
		}
	}

	return cnt
}
