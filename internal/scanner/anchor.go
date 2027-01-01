// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import "github.com/go-openapi/go-yaml/token"

// scanAnchor reads the '&' of an anchor property, c-ns-anchor-property.
//
// The '&' is a token on its own.
// The name is the next token, and the anchored node comes after it.
//
// When the buffer already holds text, the '&' is an ordinary character of a plain scalar,
// so scanAnchor returns false and the scalar scan reads it.
// The same applies to a '&' inside an anchor or alias name: "&&a" has the name "&a".
//
// [Scanner.validateAnchorName] rejects a '&' with no name, and a name directly followed by a flow collection.
func (s *Scanner) scanAnchor(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('&') {
		return false, nil
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addOriginBuf('&')
	if err := s.validateAnchorName(ctx, "an anchor"); err != nil {
		s.progressColumn(ctx, 1)

		return false, err
	}

	ctx.addTokenValue(token.MakeAnchor(ctx.origin(), s.pos()))
	s.progressColumn(ctx, 1)
	s.isAnchor = true
	ctx.clear()

	return true, nil
}

// scanAlias reads the '*' of an alias node, c-ns-alias-node.
//
// It works as [Scanner.scanAnchor] does: the '*' is a token on its own and the name is the next token.
// An alias is a whole node, so no other node may follow the name.
//
// When the buffer already holds text, the '*' is an ordinary character of a plain scalar,
// so scanAlias returns false and the scalar scan reads it.
func (s *Scanner) scanAlias(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('*') {
		return false, nil
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addOriginBuf('*')
	if err := s.validateAnchorName(ctx, "an alias"); err != nil {
		s.progressColumn(ctx, 1)

		return false, err
	}

	ctx.addTokenValue(token.MakeAlias(ctx.origin(), s.pos()))
	s.progressColumn(ctx, 1)
	s.isAlias = true
	ctx.clear()

	return true, nil
}

// validateAnchorName checks the name after a '&' or a '*', and returns an [InvalidTokenError] in two cases.
//
// ns-anchor-name is one ns-anchor-char or more, so an indicator with no name after it is an error.
//
// Example: "& e" is an error, because of the space right after the '&'.
//
// s-separate is required between a property and the node that follows it, and no node may follow an alias.
// So a name directly followed by '[' or '{' is also an error.
//
// Example: "&a []" is the empty sequence with an anchor, and "&a[]" is an error.
func (s *Scanner) validateAnchorName(ctx *Context, what string) error {
	start := ctx.idx + 1
	end := anchorNameEnd(ctx.src, start)

	switch {
	case end == start:
		return ErrInvalidToken(what+" must be followed by a name", token.Invalid(ctx.origin(), s.pos()))
	case end < len(ctx.src) && (ctx.src[end] == '[' || ctx.src[end] == '{'):
		return ErrInvalidToken(what+" must be separated from the node that follows it", token.Invalid(ctx.origin(), s.pos()))
	default:
		return nil
	}
}

// anchorNameEnd returns the offset in src of the end of the anchor name that begins at start.
//
// ns-anchor-char is ns-char without the flow indicators,
// so a name ends at whitespace, a line break, the end of the input, or one of ',', '[', ']', '{' or '}'.
//
// Example: a ':' belongs to the name, so "{&a: b}" has an anchor named "a:".
func anchorNameEnd(src string, start int) int {
	// Every character that ends a name is ASCII, so this loop can read bytes:
	// no byte of a multi-byte character is one of them.
	end := start
	for end < len(src) && !endsAnchorName(rune(src[end])) {
		end++
	}

	return end
}

// inAnchorName reports whether c belongs to the current anchor or alias name.
//
// ns-anchor-char is ns-char without the flow indicators,
// so a name holds every character that does not end it, such as "@", "`", "#", a quote or a "%".
//
// Elsewhere each of those starts a token of its own, so the scan functions that read them call inAnchorName first.
//
// Example: "&@" is an anchor named "@", and not an error about a reserved character.
//
// c continues the name only when the previous character is the '&' or '*' itself, or a character of the name.
// A flow indicator that ends a name also closes the property, through [Scanner.endsProperty],
// so the next entry of "[*a,*a]" and of "[*m,b: c]" starts outside a name.
func (s *Scanner) inAnchorName(c rune) bool {
	return (s.isAnchor || s.isAlias) && !endsAnchorName(c) && !endsAnchorName(s.ctx.previousChar())
}

func endsAnchorName(c rune) bool {
	switch c {
	case ' ', '\t', '\r', '\n', ',', '[', ']', '{', '}':
		return true
	default:
		return false
	}
}
