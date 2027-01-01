// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"fmt"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

// addTag adds the token of the tag value to ctx, and returns an error if the YAML 1.2 grammar does not allow that tag.
//
// The scanner makes this check, and not the parser, because it already rejects a tag holding a flow indicator.
// "!<>" is the same kind of error: the grammar has no production for it.
func (s *Scanner) addTag(ctx *Context, value string, tagPos token.Position) error {
	if msg := checkTagText(value); msg != "" {
		return ErrInvalidToken(msg, token.Invalid(ctx.origin(), s.pos()))
	}
	ctx.addTokenValue(token.MakeTag(value, ctx.origin(), tagPos))

	return nil
}

func (s *Scanner) scanTag(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('!') {
		return false, nil
	}

	ctx.addOriginBuf('!')
	// The offset counts bytes and the column counts characters, and both must advance over the '!'.
	// Without that, every later token on the line is one short:
	// "!!str k: v" would report k at column 6, where it is the seventh character.
	// Take tagPos before the step, at the start of the tag's text.
	tagPos := s.pos()
	s.progressColumn(ctx, 1) // skip '!' character

	// A verbatim tag, "!<...>", holds a URI as written: the brackets may hold characters a shorthand may not.
	verbatim := ctx.currentChar() == '<'

	// idx counts bytes of the source.
	// progress counts characters, to advance the column.
	var progress int
	for idx, c := range ctx.src[ctx.idx:] {
		progress++
		if verbatim {
			ctx.addOriginBuf(c)
			if c == '>' {
				verbatim = false
			}

			continue
		}
		switch c {
		case ' ', '\t':
			// s-separate-in-line is s-white+, and s-white is a space or a tab, so both end a tag shorthand.
			// The grammar allows "a: !!str\tx", and go.yaml.in/yaml/v3 v3.0.5 and libfyaml 1.0.0b1 read it.
			// In the default case the tab would join the name, and the tag would be rejected.
			ctx.addOriginBuf(c)
			value := ctx.source(ctx.idx-1, ctx.idx+idx)
			if err := s.addTag(ctx, value, tagPos); err != nil {
				return false, err
			}
			s.progressColumn(ctx, utf8.RuneCountInString(value))
			ctx.clear()
			return true, nil
		case ',':
			if s.startedFlowSequenceNum > 0 || s.startedFlowMapNum > 0 {
				value := ctx.source(ctx.idx-1, ctx.idx+idx)
				if err := s.addTag(ctx, value, tagPos); err != nil {
					return false, err
				}
				s.progressColumn(ctx, utf8.RuneCountInString(value)-1) // progress column before collect-entry for scanning it at scanFlowEntry function.
				ctx.clear()
				return true, nil
			}
			// Outside a flow collection a ',' does not end the tag, and a tag may not hold one:
			// it has to be percent-encoded.
			ctx.addOriginBuf(c)
			s.progressColumn(ctx, progress)

			return false, ErrInvalidToken(fmt.Sprintf("a tag cannot hold %q", c), token.Invalid(ctx.origin(), s.pos()))
		case '\n', '\r':
			ctx.addOriginBuf(c)
			value := ctx.source(ctx.idx-1, ctx.idx+idx)
			if err := s.addTag(ctx, value, tagPos); err != nil {
				return false, err
			}
			s.progressColumn(ctx, utf8.RuneCountInString(value)-1) // progress column before new-line-char for scanning new-line-char at scanNewLine function.
			ctx.clear()
			return true, nil
		case '}', ']':
			if s.startedFlowSequenceNum > 0 || s.startedFlowMapNum > 0 {
				// The closer ends the collection that holds the tag, so it ends the tag:
				// "[!]" is the non-specific tag on the empty node, and not a tag whose name is "]".
				value := ctx.source(ctx.idx-1, ctx.idx+idx)
				if err := s.addTag(ctx, value, tagPos); err != nil {
					return false, err
				}
				s.progressColumn(ctx, utf8.RuneCountInString(value)-1) // progress column before the closer so it is scanned on its own

				ctx.clear()

				return true, nil
			}

			ctx.addOriginBuf(c)
			s.progressColumn(ctx, progress)
			invalidMsg := fmt.Sprintf("a tag cannot hold %q", c)
			invalidTk := token.Invalid(ctx.origin(), s.pos())

			return false, ErrInvalidToken(invalidMsg, invalidTk)
		case '{':
			ctx.addOriginBuf(c)
			s.progressColumn(ctx, progress)
			invalidMsg := fmt.Sprintf("a tag cannot hold %q", c)
			invalidTk := token.Invalid(ctx.origin(), s.pos())

			return false, ErrInvalidToken(invalidMsg, invalidTk)
		default:
			ctx.addOriginBuf(c)
		}
	}
	// The source ends right after the tag, which is still a tag: "k: !!str" with no final break is a document.
	// The loop above emits a token only on the character that ends the tag, so emit it here.
	value := ctx.source(ctx.idx-1, len(ctx.src))
	if err := s.addTag(ctx, value, tagPos); err != nil {
		return false, err
	}
	s.progressColumn(ctx, progress)
	ctx.clear()

	return true, nil
}
