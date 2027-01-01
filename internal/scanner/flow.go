// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import "github.com/go-openapi/go-yaml/token"

// scanFlowDash returns an error for a '-' that is neither a sequence entry nor the start of a scalar.
//
// A plain scalar may start with '-' only when the next character can continue the scalar.
// A flow indicator, a blank or a line break cannot.
// A flow collection has no block sequence entries either, so such a '-' is an error there.
//
// Example:
//
//	[-]        # error: the ']' cannot continue a scalar
//	[-, -]     # error, twice
//	[- a]      # error: the space cannot continue a scalar
//	[-1, -x]   # two scalars: '1' and 'x' continue the '-'
//
// Outside a flow collection scanFlowDash returns nil, and scanSequence reads the '-' as a sequence entry.
// Inside one, leaving a '-' before a blank to scanSequence would read "[- a]" as [[a]],
// and "{a: -" over "}" as {a: [null]}.
func (s *Scanner) scanFlowDash(ctx *Context) error {
	if ctx.existsBuffer() || !s.isFlowMode() || s.inAnchorName('-') {
		return nil
	}

	switch nc := ctx.nextChar(); {
	case nc == ',', nc == '[', nc == ']', nc == '{', nc == '}':
	case nc == ' ', nc == '\t', nc == 0, isNewLineChar(nc):
	default:
		return nil
	}

	return s.refuse(ctx, '-', "'-' is not a scalar, and a flow collection has no sequence entries")
}

// scanFlowQuestion returns an error for a '?' followed by a flow indicator, inside a flow collection.
//
// ns-plain-first [126] starts a plain scalar with a '?' only before an ns-plain-safe character,
// which excludes the flow indicators [129].
// The '?' of an explicit key needs a separation after it ([142], [150]).
// So no production reads the '?' of "[?]", "{?}", "[?, a]" or "{a: ?}".
// The function accepts "[? ]" and "[?" over "]", which are an empty pair, and "[?x]", which is the scalar "?x".
//
// A '?' inside an anchor or alias name belongs to the name: "[&? x, *?]" reads ["x", "x"].
func (s *Scanner) scanFlowQuestion(ctx *Context) error {
	if ctx.existsBuffer() || !s.isFlowMode() || s.inAnchorName('?') {
		return nil
	}

	switch ctx.nextChar() {
	case ',', '[', ']', '{', '}':
	default:
		return nil
	}

	return s.refuse(ctx, '?', "'?' is not a scalar, and an explicit key needs a space after it")
}

// enterFlow records the position of a flow collection and the indentation its continuation lines must exceed.
//
// Only the outermost collection counts: a nested one is already past the indentation its parent required.
func (s *Scanner) enterFlow(ctx *Context) {
	if s.isFlowMode() {
		return
	}
	s.flowIndent = s.contentIndent()
	s.flowOpenOffset, s.flowOpenLine = ctx.idx, s.line
}

// isFlowMode reports whether the scan is inside a flow sequence or a flow mapping.
func (s *Scanner) isFlowMode() bool {
	return s.startedFlowSequenceNum > 0 || s.startedFlowMapNum > 0
}

func (s *Scanner) scanFlowMapStart(ctx *Context) bool {
	if ctx.existsBuffer() && !s.isFlowMode() {
		return false
	}

	s.endsProperty(ctx)
	ctx.addOriginBuf('{')
	ctx.addTokenValue(token.MakeMappingStart(ctx.origin(), s.pos()))
	s.enterFlow(ctx)
	s.startedFlowMapNum++
	s.flowOpen = append(s.flowOpen, '{')
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true
}

// scanFlowMapEnd reads a '}' as a token inside any flow collection, and returns false outside one.
//
// A plain scalar inside a flow collection holds no flow indicator (ns-plain-safe(c) in YAML 1.2),
// so a '}' ends it even where no flow mapping is open.
// As text, it would make "[b}]" read as the sequence ["b}"], which yaml.v3 and the spec reject.
//
// scanFlowMapEnd returns an error for a '}' when the innermost open collection is a flow sequence:
// "[{a]}" and "[}]" close the wrong collection.
func (s *Scanner) scanFlowMapEnd(ctx *Context) (bool, error) {
	if !s.isFlowMode() {
		return false, nil
	}
	if !s.closesInnermostFlow('{') {
		// The closer ends the current plain scalar, as a valid closer does, so emit that scalar first.
		s.addBufferedTokenIfExists(ctx)

		return false, s.refuse(ctx, '}', "found '}' where ']' closes a flow sequence")
	}

	s.endsProperty(ctx)
	ctx.addOriginBuf('}')
	ctx.addTokenValue(token.MakeMappingEnd(ctx.origin(), s.pos()))
	if s.startedFlowMapNum > 0 {
		s.startedFlowMapNum--
	}
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true, nil
}

func (s *Scanner) scanFlowArrayStart(ctx *Context) bool {
	if ctx.existsBuffer() && !s.isFlowMode() {
		return false
	}

	s.endsProperty(ctx)
	ctx.addOriginBuf('[')
	ctx.addTokenValue(token.MakeSequenceStart(ctx.origin(), s.pos()))
	s.enterFlow(ctx)
	s.startedFlowSequenceNum++
	s.flowOpen = append(s.flowOpen, '[')
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true
}

// scanFlowArrayEnd reads a ']' as a token inside any flow collection, as [Scanner.scanFlowMapEnd] does a '}'.
// As text, it would make "{a: b]}" read the value "b]".
// Outside a flow collection a ']' continues the current plain scalar, and is an error where there is none.
//
// scanFlowArrayEnd returns an error
// for a ']' when the innermost open collection is a flow mapping: "[{]}" closes the wrong collection.
func (s *Scanner) scanFlowArrayEnd(ctx *Context) (bool, error) {
	if ctx.existsBuffer() && !s.isFlowMode() {
		return false, nil
	}
	if !s.closesInnermostFlow('[') {
		// The closer ends the current plain scalar, as a valid closer does, so emit that scalar first.
		s.addBufferedTokenIfExists(ctx)

		return false, s.refuse(ctx, ']', "found ']' where '}' closes a flow mapping")
	}

	s.endsProperty(ctx)
	ctx.addOriginBuf(']')
	ctx.addTokenValue(token.MakeSequenceEnd(ctx.origin(), s.pos()))
	if s.startedFlowSequenceNum > 0 {
		s.startedFlowSequenceNum--
	}
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true, nil
}

// closesInnermostFlow reports whether the closer for opener is valid here, and if so pops the innermost collection.
//
// With no flow collection open it returns true, and the parser rejects the closer.
// Otherwise the closer must match the innermost collection.
func (s *Scanner) closesInnermostFlow(opener byte) bool {
	n := len(s.flowOpen)
	if n == 0 {
		return true
	}
	if s.flowOpen[n-1] != opener {
		return false
	}
	s.flowOpen = s.flowOpen[:n-1]

	return true
}

func (s *Scanner) scanFlowEntry(ctx *Context, c rune) bool {
	if s.startedFlowSequenceNum <= 0 && s.startedFlowMapNum <= 0 {
		return false
	}

	s.endsProperty(ctx)
	ctx.addOriginBuf(c)
	ctx.addTokenValue(token.MakeCollectEntry(ctx.origin(), s.pos()))
	s.progressColumn(ctx, 1)
	ctx.clear()

	return true
}
