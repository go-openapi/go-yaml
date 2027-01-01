// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package testscanner

import (
	"iter"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/token"
)

// MaxScanCalls is the maximum number of NextToken calls a test makes on one source.
//
// Scanner.NextToken returns false only at the end of the source or after an error.
//
// A loop that calls it until then ends only if the scanner always makes progress.
//
// Nothing enforces that, so this limit turns an endless loop into a test failure instead of a fuzzing timeout.
const MaxScanCalls = 1 << 16

// maxPrint is the maximum length of the source in a failure message, in bytes.
const maxPrint = 512

// Doc is the type constraint of the helpers that accept either a string or a []byte.
type Doc interface {
	string | []byte
}

// WantToken describes an expected token: its type, its value, and its text in the document.
//
// Origin is not a field of [token.Token], because it would cost every token two registers.
// [OriginsOf] reads it from the source with the token's extent.
type WantToken struct {
	Type   token.Type
	Value  string
	Origin string
}

// Case holds a document and the tokens a scan of it must return.
//
// Name is the name of the subtest, in the form "theme/what", such as "folded/more-indented-line".
// go test -run 'TestTokenizeBlockScalars/folded/' then runs one theme.
type Case struct {
	Name   string
	YAML   string
	Tokens []WantToken
}

// Concat yields the cases of each table in turn.
func Concat(tables ...iter.Seq[Case]) iter.Seq[Case] {
	return func(yield func(Case) bool) {
		for _, table := range tables {
			for test := range table {
				if !yield(test) {
					return
				}
			}
		}
	}
}

// ScanFunc scans src and returns its tokens, or the error that stopped the scan.
//
// The caller provides it, because this package cannot import the scanner:
// plain_test.go and printable_test.go are package scanner files that import this one, so that would close a cycle.
type ScanFunc func(src string) ([]token.Token, error)

// RunCases scans each case and compares the type, the value and the source text of every token it returns.
//
// It names each subtest after [Case.Name], and fails if a case has no name or the same name as an earlier one.
// A failure message quotes the YAML of the case.
func RunCases(t *testing.T, scan ScanFunc, cases iter.Seq[Case]) {
	t.Helper()

	seen := make(map[string]bool)
	for test := range cases {
		require.NotEmptyf(t, test.Name, "a case has no name: %q", test.YAML)
		require.Falsef(t, seen[test.Name], "two cases are named %q", test.Name)
		seen[test.Name] = true

		t.Run(test.Name, func(t *testing.T) {
			tokens, err := scan(test.YAML)
			require.NoErrorf(t, err,
				"scanning %q: %v",
				test.YAML[:min(len(test.YAML), maxPrint)], err,
			)
			require.Lenf(t, tokens, len(test.Tokens),
				"tokenize(%q) token count mismatch, expected: %d got: %d",
				test.YAML, len(test.Tokens), len(tokens),
			)

			origins := OriginsOf(test.YAML, tokens)
			for i := range test.Tokens {
				assert.EqualTf(t, test.Tokens[i].Type, tokens[i].Type,
					"tokenize(%q)[%d] token.Type mismatch, expected: %s got: %s",
					test.YAML, i, test.Tokens[i].Type, tokens[i].Type,
				)
				assert.EqualTf(t, test.Tokens[i].Value, tokens[i].Value,
					"tokenize(%q)[%d] token.Value mismatch, expected: %q got: %q",
					test.YAML, i, test.Tokens[i].Value, tokens[i].Value,
				)
				assert.EqualTf(t, test.Tokens[i].Origin, origins[i],
					"tokenize(%q)[%d] origin mismatch, expected: %q got: %q",
					test.YAML, i, test.Tokens[i].Origin, origins[i],
				)
			}
		})
	}
}

// OriginsOf returns the text of each token in src.
//
// [token.Token] does not hold that text.
// The extents of the tokens cover the source without gaps, which TestOriginsTileTheSource checks.
// So the text of token i runs from the end of the previous token to its own end, and includes leading whitespace.
func OriginsOf(src string, tokens []token.Token) []string {
	origins := make([]string, len(tokens))
	prev := 0

	for i, tk := range tokens {
		end := tk.EndOffset()
		if end < prev || end > len(src) {
			origins[i] = ""
			prev = min(max(end, prev), len(src))

			continue
		}

		origins[i] = src[prev:end]
		prev = end
	}

	return origins
}

// EstimateTokens returns a capacity for the slice of tokens of src.
func EstimateTokens[V Doc](src V) int {
	// Four bytes a token is a good enough estimate: the corpus has 2.4 to 12 bytes a token.
	// The slice is a little too large for the dense documents, and grows once or twice for the sparse ones.
	return len(src) / 4
}
