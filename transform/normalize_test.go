// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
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

func TestCanonicalScalars(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"1.2 scalars": {
			"a: 0x1F\nb: 0o17\nc: 017\nd: ~\ne: .NaN\nf: -.Inf\ng: 1e3\nh: 1e21\ni: 1e-7\nj: 1.50\nk: True\nl: 1.0e05\nm: -00.500e7\n",
			"a: 31\nb: 15\nc: 17\nd: null\ne: .nan\nf: -.inf\ng: 1.0e+3\nh: 1.0e+21\ni: 1.0e-7\nj: 1.50\nk: true\nl: 1.0e+5\nm: -0.5e+7\n",
		},
		"1.2 strings another version reads otherwise": {
			"a: on\nyes: 2001-12-14\nc: <<\nd: 1_000\n",
			"a: \"on\"\n\"yes\": \"2001-12-14\"\nc: \"<<\"\nd: \"1_000\"\n",
		},
		"1.1 scalars": {
			"%YAML 1.1\n---\na: 017\nb: 0b11\nc: 190:20:30\nd: 1_000.5\ne: yes\nf: Off\ng: 2001-12-14\nh: 1e3\n",
			"%YAML 1.1\n---\na: 15\nb: 3\nc: 685230\nd: 1000.5\ne: true\nf: false\ng: !!timestamp 2001-12-14\nh: \"1e3\"\n",
		},
		"redundant tags go": {
			"a: !!int 0x1F\nb: !!str 123\nc: !!str abc\nd: !!float 1\ne: !!map\n  x: 1\nf: !!seq [1]\ng: &a !!int 3\n",
			"a: 31\nb: \"123\"\nc: abc\nd: 1.0\ne:\n  x: 1\nf: [1]\ng: &a 3\n",
		},
		"in a flow collection": {"- [!!int 0x2, !!bool true, !!str 1]\n", "- [2, true, \"1\"]\n"},
		"tags that carry a meaning stay": {
			"a: !!timestamp 2001-12-14\nb: !foo 0x1F\nc: !!bool \"true\"\nd: !!str\ne: !!binary aGk=\n",
			"a: !!timestamp 2001-12-14\nb: !foo 0x1F\nc: !!bool \"true\"\nd: !!str\ne: !!binary aGk=\n",
		},
		"a tag before its anchor stays with its scalar": {"a: !!str &x 0x10\nb: *x\n", "a: !!str &x 0x10\nb: *x\n"},
		"quoted text stays":                             {"a: \"0x1F\"\nb: 'yes'\n", "a: \"0x1F\"\nb: 'yes'\n"},
		"a tag on a key":                                {"!!str 1: a\n!!int 0x2: b\n", "\"1\": a\n2: b\n"},
		"a tagged merge key stays plain": {
			"b: &b {x: 1}\nd:\n  !!merge <<: *b\ne:\n  !foo\n  !!merge &k <<: *b\n",
			"b: &b {x: 1}\nd:\n  !!merge <<: *b\ne:\n  !foo\n  !!merge &k <<: *b\n",
		},
		"a tag above a mapping stands on the mapping": {"e:\n  !foo\n  <<: 1\n", "e:\n  !foo\n  \"<<\": 1\n"},
		"block content stays":                         {"a: >2-\n  007\nb: !!str |\n  0x1\n", "a: >2-\n  007\nb: |\n  0x1\n"},
		"a comment between a tag and its scalar":      {"a: !!str # c\n  0x1\n", "a: !!str # c\n  0x1\n"},
		"a tag over a comment and a key stands on the mapping": {
			"!foo\n# c\nn: 1\n<<: 2\n", "!foo\n# c\n\"n\": 1\n\"<<\": 2\n",
		},
		"a tag named through a handle": {
			"%TAG !e! tag:yaml.org,2002:\n---\na: !e!int 0o17\n", "%TAG !e! tag:yaml.org,2002:\n---\na: 15\n",
		},
		"a tag that opens its line takes its line": {
			"!!map\n!!str  a: 1\nb:\n  !!seq\n  - !!str  x\n", "a: 1\nb:\n  - x\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, normalize(t, tc.src, transform.CanonicalScalars()))
		})
	}
}

func TestCanonicalScalarsQuoteInTheChosenStyle(t *testing.T) {
	assert.Equal(t, "a: 'on'\nb: 'x'\n", normalize(t, "a: on\nb: \"x\"\n",
		transform.CanonicalScalars(), transform.QuoteStyle(transform.SingleQuote)))
}

func TestCanonicalScalarsAcrossAStrippedComment(t *testing.T) {
	assert.Equal(t, "-\n  foo: bar\n-\n  x: 1\n", normalize(t, "- !!map # c\n  foo: bar\n- !!map\n  # c\n  x: 1\n",
		transform.StripComments(), transform.CanonicalScalars()))
}

// TestCanonicalScalarsKeepsTheCorpusValue rewrites every corpus document the walk accepts. The output converts to
// the same JSON as the source, converts alike under YAML 1.1 and YAML 1.2 where it carries no %YAML directive, and
// does not change on a second pass.
func TestCanonicalScalarsKeepsTheCorpusValue(t *testing.T) {
	t.Parallel()

	for name, rewrites := range map[string][]transform.Rewrite{
		"alone": {transform.CanonicalScalars()},
		"with the other rewrites": {
			transform.StripComments(), transform.QuoteStyle(transform.SingleQuote), transform.CanonicalScalars(),
		},
	} {
		t.Run(name, func(t *testing.T) {
			canonicalKeepsTheCorpusValue(t, rewrites)
		})
	}
}

func canonicalKeepsTheCorpusValue(t *testing.T, rewrites []transform.Rewrite) {
	t.Helper()

	var checked, changed, bothVersions int
	for _, src := range corpusSources(t) {
		var out bytes.Buffer
		if err := transform.Walk(&out, []byte(src.text), transform.Normalize(rewrites...)); err != nil {
			continue
		}
		checked++
		if out.String() != src.text {
			changed++
		}

		want, wantErr := codec.ToJSON([]byte(src.text))
		got, gotErr := codec.ToJSON(out.Bytes())
		if !assert.Equalf(t, wantErr == nil, gotErr == nil, "%s: %v, then %v\n%s", src.name, wantErr, gotErr, out.String()) {
			continue
		}
		assert.Equalf(t, jsonValue(t, want), jsonValue(t, got), "%s\n%s", src.name, out.String())

		var again bytes.Buffer
		require.NoErrorf(t, transform.Walk(&again, out.Bytes(), transform.Normalize(rewrites...)),
			"%s: the output does not walk\n%s", src.name, out.String())
		assert.Equalf(t, out.String(), again.String(), "%s: a second pass changed the output", src.name)

		if gotErr != nil || bytes.Contains(out.Bytes(), []byte("%YAML")) {
			continue
		}
		v11, err11 := codec.ToJSON(out.Bytes(), parser.WithYAMLVersion(parser.YAML11))
		v12, err12 := codec.ToJSON(out.Bytes(), parser.WithYAMLVersion(parser.YAML12))
		if assert.Equalf(t, err11 == nil, err12 == nil, "%s: %v under 1.1, %v under 1.2\n%s", src.name, err11, err12, out.String()) {
			bothVersions++
			assert.Equalf(t, jsonValue(t, v12), jsonValue(t, v11), "%s: 1.2, then 1.1\n%s", src.name, out.String())
		}
	}
	t.Logf("%d documents, %d changed, %d read under both versions", checked, changed, bothVersions)
	require.Positive(t, changed)
}

// jsonValue decodes the JSON a conversion writes, so two spellings of one number compare equal: ToJSON copies a
// float's text, and "1e3" and "1000.0" are one value. A number is held as a big.Float, which reaches past the range
// of a float64.
func jsonValue(t *testing.T, data []byte) []any {
	t.Helper()

	var values []any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	for {
		var v any
		err := dec.Decode(&v)
		if errors.Is(err, io.EOF) {
			return values
		}
		require.NoError(t, err)
		values = append(values, numbersAsText(v))
	}
}

func numbersAsText(v any) any {
	switch v := v.(type) {
	case json.Number:
		if !strings.ContainsAny(string(v), ".eE") {
			// An integer has no negative zero: "-0" and "0" are one value.
			if i, ok := new(big.Int).SetString(string(v), 10); ok {
				return i.String()
			}
		}
		f, _, err := big.ParseFloat(string(v), 10, 512, big.ToNearestEven)
		if err != nil {
			return string(v)
		}

		return f.Text('g', -1)
	case []any:
		for i := range v {
			v[i] = numbersAsText(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = numbersAsText(v[k])
		}
	}

	return v
}
