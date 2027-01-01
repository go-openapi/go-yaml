// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import "github.com/go-openapi/go-yaml/token"

// scanDirective reads the '%' of a directive, c-directive, and returns false for any other '%'.
//
// The '%' is a token on its own, and the directive's name and parameters are the next tokens:
// "%YAML 1.2" reads as a Directive, a String and a Float.
//
// Example: "a: %foo" and "  %YAML 1.2" are both errors, because a plain scalar cannot start with '%'.
func (s *Scanner) scanDirective(ctx *Context) (bool, error) {
	if ctx.existsBuffer() {
		return false, nil
	}

	if s.indentNum != 0 || s.column != 1 {
		// c-directive starts a line and allows no separation before it, so a '%' anywhere else opens no directive.
		//
		// The column test alone is enough.
		// indentNum is 0 for the '%' in "a: %foo", and only the column test fails.
		// A space or a tab before the '%' adds one to both counters,
		// so the column test also fails for "\t%YAML 1.2" and "  %YAML 1.2".
		//
		// scanDocumentStart and scanDocumentEnd make the same two tests for "---" and "...".
		return false, nil
	}

	switch ctx.nextChar() {
	case ' ', '\t', '\n', '\r', rune(0):
		// ns-directive-name is ns-char+ and comes right after the '%', so "% 1" and "%\t1" have no name.
		invalidTk := token.Invalid(ctx.origin(), s.pos())
		s.progressColumn(ctx, 1)

		return false, ErrInvalidToken("a directive must be named right after its '%'", invalidTk)
	default:
	}

	s.addBufferedTokenIfExists(ctx)
	ctx.addOriginBuf('%')
	ctx.addTokenValue(token.MakeDirective(ctx.origin(), s.pos()))
	s.progressColumn(ctx, 1)
	ctx.clear()
	s.isDirective = true
	s.directivesOpen = true

	return true, nil
}

// inDirectiveWord reports whether c, on a directive's line,
// belongs to the directive's name or to one of its parameters.
//
// ns-directive-name and ns-directive-parameter are both ns-char+.
// They hold every character, indicators included, except a blank, a line break and the '#' of a comment.
// The scan loop reads such a character as text before it dispatches on indicators:
// "%*x y" is a reserved directive and not an alias, "%TAG !e! ..." declares the handle "!e!" and not a tag,
// and "%{YAML 1.2" opens no flow mapping.
//
// A '#' right after other text is an ns-char: "%TAG !e! tag:a#b" declares the prefix "tag:a#b".
func (s *Scanner) inDirectiveWord(ctx *Context, c rune) bool {
	switch c {
	case ' ', '\t', '\r', '\n':
		return false
	case '#':
		prev := ctx.previousChar()

		return prev != ' ' && prev != '\t'
	default:
		return true
	}
}
