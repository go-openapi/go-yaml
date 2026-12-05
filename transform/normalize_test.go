// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/token"
	"github.com/go-openapi/go-yaml/transform"
)

func normalize(t *testing.T, src string, rewrites ...transform.Rewrite) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, transform.Walk(&out, []byte(src), transform.Normalize(rewrites...)))

	return out.String()
}

func TestNormalizeWithNoRewriteCopies(t *testing.T) {
	src := "# head\na: 1 # line\nb: [x, 'y'] # end\n# foot\n"
	assert.Equal(t, src, normalize(t, src))
}

func TestStripComments(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"on their own lines and after values": {
			"%YAML 1.1\n---\n# head\na: 1 # line\nf: [yes, 'q'] # end\n# foot\n",
			"%YAML 1.1\n---\na: 1\nf: [yes, 'q']\n",
		},
		"indented, blank lines kept": {
			"a:\n  # inner\n  b: 1   # x\n\n  c: 2\n",
			"a:\n  b: 1\n\n  c: 2\n",
		},
		"no blank line opens the output": {"# c\n\na: 1\n", "a: 1\n"},
		"its indentation held by the value before": {
			"hr:\n  - a\n  # next\n  - &SS b\nrbi:\n  - *SS # again\n",
			"hr:\n  - a\n  - &SS b\nrbi:\n  - *SS\n",
		},
		"a block scalar's '#' line is content": {
			"e: |\n  body\n  # not a comment\n",
			"e: |\n  body\n  # not a comment\n",
		},
		"inside a flow collection":         {"- [a, # c\n   b]\n", "- [a,\n   b]\n"},
		"at the end, with no line break":   {"a: 1 # c", "a: 1"},
		"on the last line, no line break":  {"a: 1\n# c", "a: 1\n"},
		"CR LF":                            {"a: 1\r\n# c\r\nb: 2 # d\r\n", "a: 1\r\nb: 2\r\n"},
		"after markers and a directive":    {"%YAML 1.2 # d\n--- # m\na # v\n... # e\n", "%YAML 1.2\n---\na\n...\n"},
		"after the indicators of an entry": {"? # k\n  a\n: # v\n  b\n", "?\n  a\n:\n  b\n"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, normalize(t, tc.src, transform.StripComments()))
		})
	}
}

// TestStripCommentsKeepsTheCorpusValue strips the comments of every corpus document the walk accepts. The output
// holds no comment, and converts to the same JSON as the source, or fails to as the source does.
func TestStripCommentsKeepsTheCorpusValue(t *testing.T) {
	t.Parallel()

	var checked, commented int
	for _, src := range corpusSources(t) {
		var out bytes.Buffer
		if err := transform.Walk(&out, []byte(src.text), transform.Normalize(transform.StripComments())); err != nil {
			continue
		}
		checked++
		if out.String() != src.text {
			commented++
		}

		comments := 0
		err := transform.Walk(io.Discard, out.Bytes(), transform.Func(func(_ io.Writer, p transform.Piece) error {
			if p.Role == transform.RoleComment {
				comments++
			}

			return nil
		}))
		require.NoErrorf(t, err, "%s: the output does not parse\n%s", src.name, out.String())
		assert.Zerof(t, comments, "%s: comments left in\n%s", src.name, out.String())

		want, wantErr := codec.ToJSON([]byte(src.text))
		got, gotErr := codec.ToJSON(out.Bytes())
		if !assert.Equalf(t, wantErr == nil, gotErr == nil, "%s: %v, then %v\n%s", src.name, wantErr, gotErr, out.String()) {
			continue
		}
		assert.Equalf(t, string(want), string(got), "%s\n%s", src.name, out.String())
	}

	t.Logf("%d documents, %d with comments", checked, commented)
	require.Positive(t, commented)
}

func TestQuoteStyle(t *testing.T) {
	for name, tc := range map[string]struct {
		src            string
		double, single string
	}{
		"keys and values": {
			"'a': \"x\\ty\"\nb: 'it''s'\nc: plain\n",
			"\"a\": \"x\\ty\"\nb: \"it's\"\nc: plain\n",
			"'a': 'x\ty'\nb: 'it''s'\nc: plain\n",
		},
		"an escape single quotes cannot hold":    {"c: \"\\x01\"\n", "c: \"\\x01\"\n", "c: \"\\x01\"\n"},
		"a line break single quotes cannot hold": {"e: \"a\\nb\"\n", "e: \"a\\nb\"\n", "e: \"a\\nb\"\n"},
		"over two lines becomes a folded block": {
			"d: \"long\n  folded\"\n", "d: \"long\n  folded\"\n", "d: >-\n  long\n  folded\n",
		},
		"a blank line in the block": {
			"a:\n  - b: 'long\n\n      para'\n", "a:\n  - b: >-\n      long\n\n      para\n", "a:\n  - b: 'long\n\n      para'\n",
		},
		"nested entries":               {"- - 'one\n    two'\n", "- - >-\n    one\n    two\n", "- - 'one\n    two'\n"},
		"after a tag and anchor":       {"x: !!str &a 'one\n  two'\nw: *a\n", "x: !!str &a >-\n  one\n  two\nw: *a\n", "x: !!str &a 'one\n  two'\nw: *a\n"},
		"a comment on its line":        {"- 'one\n  two' # c\n", "- \"one two\" # c\n", "- 'one\n  two' # c\n"},
		"in a flow collection":         {"- [\"x\", 'y\n  z']\n", "- [\"x\", \"y z\"]\n", "- ['x', 'y\n  z']\n"},
		"an escaped line break":        {"y: \"esc\\\n  aped\"\n", "y: \"esc\\\n  aped\"\n", "y: 'escaped'\n"},
		"spaces the block cannot keep": {"z: \"  lead\n  x\"\n", "z: \"  lead\n  x\"\n", "z: '  lead x'\n"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.double, normalize(t, tc.src, transform.QuoteStyle(transform.DoubleQuote)), "double")
			assert.Equal(t, tc.single, normalize(t, tc.src, transform.QuoteStyle(transform.SingleQuote)), "single")
		})
	}
}

// TestQuoteStyleKeepsTheCorpusValue writes every corpus document the walk accepts in each quote style. The output
// converts to the same JSON as the source, and holds no scalar in the other style unless that style cannot hold it.
func TestQuoteStyleKeepsTheCorpusValue(t *testing.T) {
	t.Parallel()

	for _, q := range []transform.Quote{transform.DoubleQuote, transform.SingleQuote} {
		var checked, changed int
		for _, src := range corpusSources(t) {
			var out bytes.Buffer
			if err := transform.Walk(&out, []byte(src.text), transform.Normalize(transform.QuoteStyle(q))); err != nil {
				continue
			}
			checked++
			if out.String() != src.text {
				changed++
			}

			var stray []string
			err := transform.Walk(io.Discard, out.Bytes(), transform.Func(func(_ io.Writer, p transform.Piece) error {
				if p.Token == nil {
					return nil
				}
				switch {
				case q == transform.DoubleQuote && p.Token.Type == token.SingleQuoteType:
					stray = append(stray, string(p.Text))
				case q == transform.SingleQuote && p.Token.Type == token.DoubleQuoteType && transform.SingleQuotable(p.Token.Value):
					stray = append(stray, string(p.Text))
				}

				return nil
			}))
			require.NoErrorf(t, err, "%s: the output does not parse\n%s", src.name, out.String())
			assert.Emptyf(t, stray, "%s: scalars left in the other style\n%s", src.name, out.String())

			want, wantErr := codec.ToJSON([]byte(src.text))
			got, gotErr := codec.ToJSON(out.Bytes())
			if !assert.Equalf(t, wantErr == nil, gotErr == nil, "%s: %v, then %v\n%s", src.name, wantErr, gotErr, out.String()) {
				continue
			}
			assert.Equalf(t, string(want), string(got), "%s\n%s", src.name, out.String())
		}
		t.Logf("quote %d: %d documents, %d changed", q, checked, changed)
		require.Positive(t, changed)
	}
}
