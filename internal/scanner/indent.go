// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"fmt"

	"github.com/go-openapi/go-yaml/internal/probe"
	"github.com/go-openapi/go-yaml/token"
)

// IndentState compares the column of a line's first character with lastDelimColumn.
type IndentState int

const (
	// IndentStateEqual is the initial state.
	// updateIndentState never sets it: an equal column counts as IndentStateDown.
	IndentStateEqual IndentState = iota
	// IndentStateUp means more indentation than the last delimiter.
	IndentStateUp
	// IndentStateDown means no more indentation than the last delimiter.
	IndentStateDown
	// IndentStateKeep means the character is not the first of its line.
	IndentStateKeep
)

func (s *Scanner) updateIndentState() {
	if s.lastDelimColumn == 0 || s.isFlowMode() {
		return
	}

	if s.lastDelimColumn < s.column {
		s.indentState = IndentStateUp

		return
	}

	// An equal column also counts as Down, because the character is in the column of the delimiter.
	s.indentState = IndentStateDown
}

func (s *Scanner) updateIndent(ctx *Context, c rune) {
	if s.isFirstCharAtLine && isNewLineChar(c) {
		return
	}
	if s.isFirstCharAtLine && c == ' ' {
		if probe.Enabled {
			name := "indent.indentNum==column-1/spaces"
			if s.indentHasTab {
				name = "indent.indentNum==column-1/tab"
			}
			probe.Check(name, s.indentNum == s.column-1, func() string {
				// The source around the cursor, for the probe report.
				const probeBytesBefore, probeBytesAfter = 24, 16
				from := max(ctx.idx-probeBytesBefore, 0)
				to := min(ctx.idx+probeBytesAfter, len(ctx.src))

				return fmt.Sprintf(
					"indentNum=%d column=%d line=%d idx=%d flow=%d/%d anchor=%v alias=%v directive=%v tab=%v around=%q",
					s.indentNum, s.column, s.line, ctx.idx,
					s.startedFlowSequenceNum, s.startedFlowMapNum,
					s.isAnchor, s.isAlias, s.isDirective, s.indentHasTab,
					ctx.src[from:to])
			})
		}
		s.indentNum++

		return
	}

	if s.isFirstCharAtLine && c == '\t' {
		// A tab is not indentation.
		// scanTab returns an error for it, unless the line is blank or a comment.
		s.indentHasTab = true
		return
	}

	if !s.isFirstCharAtLine {
		s.indentState = IndentStateKeep
		return
	}

	s.updateIndentState()
	s.isFirstCharAtLine = false
}

// indentHoldsATab reports whether this line's leading whitespace holds a tab.
//
// s-indent(n) is only spaces, so a block entry cannot follow a tab in the indentation.
// A tab is separation and not indentation.
// It is allowed where separation is: before a flow node or a scalar, and inside a flow collection.
//
// updateIndent sets the flag for a tab anywhere in the leading whitespace, because it leaves isFirstCharAtLine set.
// So "  \ta" and "\ta" both set it.
// Call this function instead of searching the origin for a tab.
// Trimming one space from the origin first, for example, would treat " \ta: 1" and "  \ta: 1" differently.
func (s *Scanner) indentHoldsATab() bool { return s.indentHasTab }

// tabStandsWhereAnEntryNeedsIndent reports whether there is a tab where a block entry needs s-indent(n).
//
// The tab can be in two different runs of whitespace.
// [Scanner.indentHoldsATab] finds a tab in the line's own indentation.
// [Context.leadingBlanksHoldATab] finds a tab after a token already cut on this line,
// as in "- \ta: 1", where the '-' has set isFirstCharAtLine to false.
// The first test alone accepts "- \ta: 1", which the grammar and go.yaml.in/yaml/v3 both reject.
// The second alone accepts "\t\"a\": 1", since a quoted key resets the origin buffer.
//
// A flow collection allows a tab in either place, so callers also test [Scanner.isFlowMode]:
// the grammar, v3 and libfyaml all read "{\ta: 1}".
//
// The second run counts only after a block indicator: "-", "?" or ":".
// After a key that is a token of its own, the run holds only the blanks between the key and its ':'.
// Such a key is a quoted scalar, an alias, a flow collection or a merge key, as in "\"a\"\t: 1".
// A tab there is separation, as after the plain key "a\t: 1", which keeps the tab in its own buffer.
// go.yaml.in/yaml/v3 reads "\"a\"\t: 1" as {a: 1}.
//
// A key's properties are cut before the scan reaches its ':'.
// The blanks before them are a third run, which [Context.keyPropertiesLedByATab] tests:
// "-\t&a : 1", "?\t!t : 1" and "-\t!!str k: 1" have a tab before the key's '&' or '!'.
// A quoted key or a flow collection is also cut first, and [Context.ledByATab] tests the blanks before it.
// Such keys are errors too: "?\t'a' : 1", "-\t\"a\" : 1" and "?\t[a] : 1".
func (s *Scanner) tabStandsWhereAnEntryNeedsIndent(ctx *Context) bool {
	if s.indentHoldsATab() || ctx.keyPropertiesLedByATab(s.line) || ctx.quotedKeyLedByATab(s.line) ||
		s.flowKeyLedByATab(ctx) {
		return true
	}
	if !ctx.leadingBlanksHoldATab() {
		return false
	}

	last := ctx.lastToken()

	return last == nil || int(last.Position.Line) != s.line || isBlockIndicator(last.Type)
}

// flowKeyLedByATab reports whether the last token closes a flow collection that starts on this line after a tab.
func (s *Scanner) flowKeyLedByATab(ctx *Context) bool {
	last := ctx.lastToken()
	if last == nil || int(last.Position.Line) != s.line || s.flowOpenLine != s.line || s.isFlowMode() ||
		(last.Type != token.SequenceEndType && last.Type != token.MappingEndType) {
		return false
	}

	return ctx.ledByATab(s.flowOpenOffset)
}

// isBlockIndicator reports whether t is an indicator that a block entry can follow: "-", "?" or ":".
func isBlockIndicator(t token.Type) bool {
	switch t {
	case token.SequenceEntryType, token.MappingKeyType, token.MappingValueType:
		return true
	default:
		return false
	}
}

func (s *Scanner) isChangedToIndentStateDown() bool {
	return s.indentState == IndentStateDown
}

// checkFlowIndent returns an error if the next line is not indented past the line on which its flow collection opened.
//
// It rejects "flow: [a,\nb]": "b" is in the same column as the key of the collection.
// Only spaces count as indentation, so a line that starts with a tab has none.
//
// scan calls it at a line break.
// The line breaks inside a quoted or literal scalar belong to the scalar and not to the collection,
// and never reach this check.
func (s *Scanner) checkFlowIndent(ctx *Context) error {
	if !s.isFlowMode() || s.laxIndent {
		return nil
	}

	indent, blank := lineIndent(ctx.src[ctx.idx+1:])
	if blank || indent > s.flowIndent {
		return nil
	}

	s.progressLine(ctx)

	return ErrInvalidToken("a flow collection continues on a line that is not indented past the one it started on", token.Invalid(ctx.origin(), s.pos()))
}

// contentIndent returns the indentation that the further lines of the current construct must exceed.
func (s *Scanner) contentIndent() int {
	if s.isFlowMode() {
		return s.flowIndent
	}

	// Use the indentation of the key or the '-' that introduced the construct,
	// and not that of the line the construct starts on, which may already be indented under that key.
	//
	// When lastDelimColumn is 0, nothing introduced the construct:
	// it is the document's root, and its further lines need no indentation.
	return s.lastDelimColumn - 1
}

// checkContinuationIndent returns an error if a further line of a quoted scalar is not indented past base.
//
// Only their indentation marks the later lines as part of the scalar.
// Without this check, "quoted: \"a\nb\"" would be valid, with a line that looks like a second, unrelated node.
func (s *Scanner) checkContinuationIndent(ctx *Context, rest string, base int) error {
	if s.laxIndent {
		return nil
	}

	indent, blank := lineIndent(rest)
	if blank || indent > base {
		return nil
	}

	return ErrInvalidToken("a scalar continues on a line that is not indented past the one it started on", token.Invalid(ctx.origin(), s.pos()))
}

// opensComment reports whether the first line of src is a comment, after any leading spaces and tabs.
func opensComment(src string) bool {
	for i := range len(src) {
		switch src[i] {
		case ' ', '\t':
		case '#':
			return true
		default:
			return false
		}
	}

	return false
}

// lineIndent returns the number of spaces at the start of the line, and whether the line is blank.
//
// The count stops at the first tab: s-indent(n) is only spaces, and any whitespace after a tab is separation.
// Ignore the count for a blank line, which has no indentation.
func lineIndent(src string) (int, bool) {
	var indent int
	counting := true
	for _, c := range src {
		switch c {
		case ' ':
			if counting {
				indent++
			}
		case '\t':
			counting = false
		case '\n', '\r':
			return indent, true
		default:
			return indent, false
		}
	}

	return indent, true
}
