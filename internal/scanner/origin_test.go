// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner_test

import (
	"iter"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/internal/scanner"
	"github.com/go-openapi/go-yaml/internal/scanner/internal/testscanner"
	"github.com/go-openapi/go-yaml/token"
)

// TestOriginsTileTheSource checks that the tokens' extents follow one another with nothing between, so that
// src[previous end:this end] is the text the document wrote each token as, indentation and all.
//
// That span is the verbatim image of the document, and it writes a file back with its comments, its blank lines and
// the spelling the author chose.
//
// The scanner has to record everything it consumes.
// An escape that names a code point, \xXX, \uXXXX or \UXXXXXXXX, puts one rune in the value,
// and the extent counts its marker and its digits.
//
// The ends have to reach the end of the source, less the final line break,
// which closes the stream instead of opening a token.
//
// The cases hold only the shapes of the seven workloads.
// None of them writes a plain scalar continued by a "- " line:
// TestAPlainScalarContinuedByADashStartsWhereItsTextDoes does.
// The extentLedger of ledgers/scanner covers the Test Suite and the fuzz seeds.
// Keep the two apart: these cases are fixed, and the fuzz seeds reshuffle on every regeneration.
func TestOriginsTileTheSource(t *testing.T) {
	for tc := range originTileCases(t) {
		t.Run("with "+tc.name, func(t *testing.T) {
			t.Run("token origins should tile the source", func(t *testing.T) {
				for src := range tc.src {
					assertOriginsTile(t, src)
				}
			})

			t.Run("a token's column should address it", func(t *testing.T) {
				for src := range tc.src {
					assertColumnsAddressTheToken(t, src)
				}
			})
		})
	}
}

// TestADoubleQuotedScalarReachesItsClosingQuote checks the end of a double-quoted scalar written across lines.
//
// A tab followed by blanks before a line break is dropped from the value,
// and the blanks after it still count in the token's extent.
// If they did not, Renderer.Verbatim would write "\"6 trailing\t  \n    tab\"" without its closing "b\"".
func TestADoubleQuotedScalarReachesItsClosingQuote(t *testing.T) {
	for _, tc := range []struct{ name, src, quoted string }{
		{"a tab then spaces", "\"6 trailing\t  \n    tab\"\n", "\"6 trailing\t  \n    tab\""},
		{"a tab then a tab", "k: \"x\t\t\n  y\"\n", "\"x\t\t\n  y\""},
		{"a tab, a space and a tab", "- \"x\t \t\n  y\"\n", "\"x\t \t\n  y\""},

		// The control: no blanks after a tab.
		{"a tab alone", "\"x\t\n  y\"\n", "\"x\t\n  y\""},
		{"spaces alone", "\"x  \n  y\"\n", "\"x  \n  y\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var found bool
			for _, tk := range tokenize(t, tc.src) {
				if tk.Type != token.DoubleQuoteType {
					continue
				}
				found = true
				from, to := tk.Position.Offset(), tk.EndOffset()
				require.LessOrEqualf(t, to, len(tc.src), "%q ends past the source", tc.src)
				assert.Equalf(t, tc.quoted, tc.src[from:to], "%q", tc.src)
			}
			require.Truef(t, found, "%q holds no double-quoted token", tc.src)
		})
	}
}

// TestAPlainScalarContinuedByADashStartsWhereItsTextDoes checks the position of a plain scalar whose continuation line
// opens with "- ".
//
// The dash on a more indented line continues the scalar and opens no sequence entry.
// "- single multiline" over " - sequence entry" holds one scalar,
// which starts at line 1, offset 2, and ends before the line break closing the source.
func TestAPlainScalarContinuedByADashStartsWhereItsTextDoes(t *testing.T) {
	for _, tc := range []struct {
		name, src, text string
		line            int32
	}{
		{"the Test Suite's shape", "- single multiline\n - sequence entry\n", "single multiline\n - sequence entry", 1},
		{"a number continued", "- -14\n    - x\n", "-14\n    - x", 1},
		{"line breaks written as CRLF", "- {}\r\n- null\r\n    - '-1'\r\n", "null\r\n    - '-1'", 2},

		// The control: a continuation line with no dash.
		{"a continuation without a dash", "- single multiline\n   sequence entry\n", "single multiline\n   sequence entry", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var found bool
			for _, tk := range tokenize(t, tc.src) {
				if tk.Type != token.StringType {
					continue
				}
				found = true
				from, to := tk.Position.Offset(), tk.EndOffset()
				require.LessOrEqualf(t, to, len(tc.src), "%q ends past the source", tc.src)
				require.LessOrEqualf(t, from, to, "%q", tc.src)
				assert.Equalf(t, tc.text, tc.src[from:to], "%q", tc.src)
				assert.Equalf(t, tc.line, tk.Position.Line, "%q", tc.src)
			}
			require.Truef(t, found, "%q holds no plain scalar", tc.src)
		})
	}
}

// TestATokenCutAtACRLFEndsBeforeIt holds the end of a token the scan cuts at a CR LF line break: before the '\r', as
// a token cut at a '\n' ends before the '\n'.
//
// The cases cut a token at the end of the source, and after an anchor, an alias or a directive's parameter.
// A token cut further on keeps the break it was read across in both spellings:
// "x: a\r\ny" spans "a\r\n" as "x: a\ny" spans "a\n", so the test compares those too.
func TestATokenCutAtACRLFEndsBeforeIt(t *testing.T) {
	for _, src := range []string{
		"a\n", "a  \n", "&x\n", "&x\ny\n", "*x\n", "%YAML 1.2\n---\na\n", "x: a\ny: b\n", "- a\n  b\n",
		"a\n---\nb\n", "\"q\"\n",
	} {
		crlf := strings.ReplaceAll(src, "\n", "\r\n")
		t.Run(crlf, func(t *testing.T) {
			lf, cr := tokenize(t, src), tokenize(t, crlf)
			require.Len(t, cr, len(lf))
			for i := range lf {
				want := strings.ReplaceAll(src[lf[i].Position.Offset():lf[i].EndOffset()], "\n", "\r\n")
				require.LessOrEqualf(t, cr[i].EndOffset(), len(crlf), "%v %q ends past the source", cr[i].Type, cr[i].Value)
				assert.Equalf(t, want, crlf[cr[i].Position.Offset():cr[i].EndOffset()], "%v %q", cr[i].Type, cr[i].Value)
			}

			assertOriginsTile(t, crlf)
		})
	}
}

// assertColumnsAddressTheToken checks that a token's Column counts the characters
// from the start of its line to its Offset.
//
// The Offset addresses the token in the bytes and the Column on the page, and they have to agree.
// In "!!str k: v", k stands at offset 6 and column 7.
func assertColumnsAddressTheToken(t *testing.T, src string) {
	t.Helper()

	var s scanner.Scanner
	s.Init([]byte(src))

	// The line each byte falls on, found once: doing it per token walks the
	// prefix again for every one of them, which is quadratic over a workload.
	lineStart := make([]int, len(src)+1)
	start := 0
	for i := range len(src) {
		lineStart[i] = start
		if src[i] == '\n' {
			start = i + 1
		}
	}
	lineStart[len(src)] = start

	for tk := range s.Tokens() {
		at := tk.Position.Offset()
		if at < 0 || at > len(src) {
			continue // an extent that leaves the source: extentLedger's ground, not this one
		}

		want := int32(utf8.RuneCountInString(src[lineStart[at]:at]) + 1)

		assert.Equalf(t, want, tk.Position.Column,
			"a %v at offset %d stands %d characters into its line, so its column is %d: %q",
			tk.Type, at, want-1, want, src)
	}

	require.NoError(t, s.Err())
}

// ================================== Origin tiling test ==================================.

type originTileCase struct {
	name string
	src  iter.Seq[string]
}

func originTileCases(t *testing.T) iter.Seq[originTileCase] {
	t.Helper()

	return slices.Values([]originTileCase{
		{
			name: "crafted sequence of tokens",
			src: slices.Values([]string{
				"a: \"\\u0041\"\n", "a: \"\\x41\"\n", "a: \"\\U0001F600\"\n",
				"a: \"x\\u3000y\"\n", "a: \"\\uD83D\\uDE00\"\n",
				"a: \"tab\\there\"\n", "a: 'it''s'\n", "a: plain\n",
				"# lead\na: 1 # trail\n\nb: 2\n",
			}),
		},
		{
			name: "complete analys workload",
			src:  workloadText(t),
		},
	})
}

func workloadText(t *testing.T) iter.Seq[string] {
	t.Helper()

	return func(yield func(string) bool) {
		for _, doc := range testscanner.WorkloadDocs(t) {
			if !yield(doc.Text) {
				return
			}
		}
	}
}

func assertOriginsTile(t *testing.T, src string) {
	t.Helper()

	var s scanner.Scanner
	s.Init([]byte(src))

	prev := 0
	for tk := range s.Tokens() {
		end := tk.EndOffset()
		require.GreaterOrEqualf(t, end, prev,
			"a %s token ends before the one before it, at %d after %d", tk.Type, end, prev)
		require.LessOrEqualf(t, end, len(src),
			"a %s token ends past the document, at %d of %d", tk.Type, end, len(src))
		prev = end
	}
	require.NoError(t, s.Err())

	require.Equal(t, len(trimFinalBreak(src)), len(trimFinalBreak(src[:prev])),
		"the extents do not reach the end of the document")
}

// trimFinalBreak drops the line break a document ends on, a '\n' or a CR LF: no token takes it in.
func trimFinalBreak(src string) string {
	if trimmed, cut := strings.CutSuffix(src, "\r\n"); cut {
		return trimmed
	}

	return strings.TrimSuffix(src, "\n")
}
