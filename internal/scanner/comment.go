// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

// scanCommentIndicator returns an error for a '#' that neither starts a comment nor belongs to a scalar.
//
// Inside a plain scalar a '#' is an ordinary character,
// so scanCommentIndicator returns nil when the buffer already holds text.
//
// Any other '#' starts a token.
// It starts no comment, because no separation comes before it, and no plain scalar, which cannot start with '#'.
//
// Example: "[a,#b]" is an error, because a ',' is not separation.
func (s *Scanner) scanCommentIndicator(ctx *Context) error {
	if ctx.existsBuffer() || s.inAnchorName('#') {
		return nil
	}

	return s.refuse(ctx, '#', "a comment must be preceded by a space, and a scalar cannot begin with '#'")
}

// scanComment reads a comment token, and returns false for a '#' that starts no comment.
//
// c-nb-comment-text comes after separation or starts a line.
// So scanComment reads a '#' after a space, a tab or a line break, and one that starts the stream.
// It leaves every other '#' to [Scanner.scanCommentIndicator].
//
// [cursor.previousChar] steps back over a byte order mark and returns 0 at the start of the stream,
// so a comment that follows a mark there still starts a line.
//
// Example:
//
//	a: 1 # c    # Integer(1), then Comment(" c")
//	a: 1# c     # one plain scalar, String("1# c")
//	#c          # Comment("c"): a '#' opening the stream starts a line
//
// The comment runs to the end of the line, or to the end of the source when no break follows.
//
// c-nb-comment-text is '#' nb-char*, and nb-char excludes U+FEFF, so a comment cannot hold a byte order mark:
// "#\ufeff" and "a: 1 # x\ufeff" are errors.
// A mark before the '#' at the start of the stream is a document prefix, and the comment after it is valid.
func (s *Scanner) scanComment(ctx *Context) (bool, error) {
	if c := ctx.previousChar(); c != rune(0) && c != ' ' && c != '\t' && !isNewLineChar(c) {
		return false, nil
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addOriginBuf('#')
	// As in scanTag, the offset advances over the '#', and the comment's own position is taken before that step.
	commentPos := s.pos()
	s.progress(ctx, 1) // skip '#' character

	text, _, _ := strings.Cut(ctx.src[ctx.idx:], "\n")
	if strings.ContainsRune(text, '\ufeff') {
		return false, ErrInvalidToken("found a byte order mark inside a comment", token.Invalid(ctx.origin(), commentPos))
	}

	for idx, c := range ctx.src[ctx.idx:] {
		ctx.addOriginBuf(c)
		if !isNewLineChar(c) {
			continue
		}
		if ctx.previousChar() == '\\' {
			continue
		}
		value := ctx.source(ctx.idx, ctx.idx+idx)
		progress := utf8.RuneCountInString(value)

		// CRLF ends one line, and progressLine steps over a single character.
		//
		// If the '\n' were left, the next token would take it as leading whitespace and count a second break.
		// The token would be two lines down, and writing the document back would add a blank line above the comment.
		crlf := c == '\r' && ctx.idx+idx+1 < len(ctx.src) && ctx.src[ctx.idx+idx+1] == '\n'
		if crlf {
			ctx.addOriginBuf('\n')
		}

		ctx.addTokenValue(token.MakeComment(value, ctx.origin(), commentPos))
		s.progressColumn(ctx, progress)
		s.progressLine(ctx)
		if crlf {
			s.progress(ctx, 1)
		}
		ctx.clear()

		return true, nil
	}

	// The document ends with a comment.
	value := ctx.src[ctx.idx:]
	ctx.addTokenValue(token.MakeComment(value, ctx.origin(), commentPos))
	progress := utf8.RuneCountInString(value)
	s.progressColumn(ctx, progress)
	s.progressLine(ctx)
	ctx.clear()

	return true, nil
}
