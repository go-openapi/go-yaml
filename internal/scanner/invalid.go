// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"fmt"

	"github.com/go-openapi/go-yaml/token"
)

// scanPlainFirst returns an error for an indicator that no other scan function consumed.
//
// ns-plain-first(c) is ns-char without c-indicator, so a plain scalar cannot start with an indicator.
// Inside a scalar those characters are ordinary text: "a: b}c" holds a '}'.
// So scanPlainFirst rejects an indicator only where a token starts:
// a '}' outside a flow mapping, or a ',' outside a flow collection.
//
// An anchor or alias name in the buffer is not a scalar.
// A flow indicator ends such a name, so it starts the next token and does not continue the name.
// Inside a flow collection another scan function consumes the indicator first.
// So "[&a, b]" is valid, with an anchor on an empty node, and "&a," at the root is an error.
func (s *Scanner) scanPlainFirst(ctx *Context, c rune) error {
	// Do not merge the two guards into the "existsBuffer() || inAnchorName(c)" the neighbor functions use.
	// A name that c ends is still in the buffer, and c starts the next token: that is how "&a," is rejected.
	if s.inAnchorName(c) {
		return nil
	}
	if ctx.existsBuffer() && !s.isAnchor && !s.isAlias {
		return nil
	}

	return s.refuse(ctx, c, fmt.Sprintf("a plain scalar cannot begin with %q", c))
}

// refuse buffers c, steps over it, and returns an error with the message msg.
//
// The scan functions that reject a character end with this call.
// It reads ctx.origin() before the step, so the token holds the text as written in the source.
func (s *Scanner) refuse(ctx *Context, c rune, msg string) error {
	ctx.addBuf(c)
	ctx.addOriginBuf(c)
	err := ErrInvalidToken(msg, token.Invalid(ctx.origin(), s.pos()))
	s.progressColumn(ctx, 1)

	return err
}

func (s *Scanner) scanReservedChar(ctx *Context, c rune) error {
	if ctx.existsBuffer() || s.inAnchorName(c) {
		return nil
	}

	return s.refuse(ctx, c, fmt.Sprintf("%q is a reserved character", c))
}
