// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"encoding/json"
	"iter"
	"slices"
	"strconv"
	"testing"

	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// rebuildJSON writes the JSON a run of tokens stands for, putting back the
// separators the token stream leaves out.
func rebuildJSON(toks []JSONToken) []byte {
	var (
		out   []byte
		comma bool
	)
	for _, tk := range toks {
		switch tk.Kind {
		case JSONObjectStart, JSONArrayStart:
			if comma {
				out = append(out, ',')
			}
			if tk.Kind == JSONObjectStart {
				out = append(out, '{')
			} else {
				out = append(out, '[')
			}
			comma = false
		case JSONObjectEnd, JSONArrayEnd:
			if tk.Kind == JSONObjectEnd {
				out = append(out, '}')
			} else {
				out = append(out, ']')
			}
			comma = true
		case JSONKey:
			if comma {
				out = append(out, ',')
			}
			out = appendJSONString(out, tk.Value)
			out = append(out, ':')
			comma = false
		default:
			if comma {
				out = append(out, ',')
			}
			switch tk.Kind {
			case JSONString:
				out = appendJSONString(out, tk.Value)
			case JSONNumber:
				out = append(out, tk.Value...)
			case JSONBool:
				out = strconv.AppendBool(out, tk.Bool)
			default:
				out = append(out, "null"...)
			}
			comma = true
		}
	}

	return out
}

func collectJSONTokens(src []byte, opts ...parser.Option) ([]JSONToken, error) {
	s := ToJSONTokens(src, opts...)
	var toks []JSONToken
	for tk := range s.Tokens() {
		toks = append(toks, tk)
	}

	return toks, s.Err()
}

// TestJSONTokensRebuildWhatToJSONWrites checks, over every document of the corpus,
// that ToJSON writes valid JSON and that its text matches a rebuild from the tokens.
//
// ToJSON writes from the same tokens, so the comparison covers only the separators:
// rebuildJSON and appendJSONToken each write the commas and colons, which no token carries.
func TestJSONTokensRebuildWhatToJSONWrites(t *testing.T) {
	var compared, refused int

	for _, src := range corpusSources() {
		want, wantErr := ToJSON([]byte(src.text))
		toks, gotErr := collectJSONTokens([]byte(src.text))

		if wantErr != nil {
			if assert.Errorf(t, gotErr, "%s: ToJSON refused %q and the tokens did not", src.name, src.text) {
				// ToJSON and the tokens share one emitter, so they return the same message.
				assert.Equalf(t, wantErr.Error(), gotErr.Error(), "%s: %q", src.name, src.text)
			}
			refused++

			continue
		}
		if !assert.NoErrorf(t, gotErr, "%s: ToJSON converted %q and the tokens did not", src.name, src.text) {
			continue
		}
		assert.Truef(t, json.Valid(want),
			"%s: ToJSON wrote %q for %q, which is not a JSON document", src.name, want, src.text)

		assert.Equalf(t, string(want), string(rebuildJSON(toks)), "%s: %q", src.name, src.text)
		compared++
	}

	t.Logf("%d documents converted alike, %d refused alike", compared, refused)
}

// TestATagDecidesWhetherAnInfinityConverts holds both converters to one answer
// for an infinity or a NaN under a tag.
//
// JSON has no number for either, so an untagged ".inf" and a "!!float .inf" are
// refused. A tag that makes the scalar a string leaves JSON a spelling for it:
// "k: !!str .inf" is the string ".inf", exactly as "k: \".inf\"" is. A "!!int"
// cannot read ".inf" and is refused as the decoder refuses it, unless
// parser.WithLaxTags keeps the text.
func TestATagDecidesWhetherAnInfinityConverts(t *testing.T) {
	convert := func(t *testing.T, src string, opts ...parser.Option) (string, string) {
		t.Helper()

		out, err := ToJSON([]byte(src), opts...)
		toks, tokErr := collectJSONTokens([]byte(src), opts...)
		if err != nil {
			require.Errorf(t, tokErr, "ToJSON refused %q and the tokens did not", src)

			return err.Error(), tokErr.Error()
		}
		require.NoErrorf(t, tokErr, "ToJSON converted %q and the tokens did not", src)

		return string(out), string(rebuildJSON(toks))
	}

	t.Run("a string tag converts", func(t *testing.T) {
		for tc := range anInfinityUnderAStringTagCases() {
			t.Run(tc.src, func(t *testing.T) {
				fromBytes, fromTokens := convert(t, tc.src)
				assert.Equal(t, tc.want, fromBytes)
				assert.Equal(t, tc.want, fromTokens)
			})
		}
	})

	t.Run("a number is refused", func(t *testing.T) {
		for tc := range anInfinityAsANumberCases() {
			t.Run(tc.src, func(t *testing.T) {
				fromBytes, fromTokens := convert(t, tc.src)
				assert.Contains(t, fromBytes, tc.want)
				assert.Contains(t, fromTokens, tc.want)
			})
		}
	})

	t.Run("and WithLaxTags keeps the text", func(t *testing.T) {
		fromBytes, fromTokens := convert(t, "k: !!int .inf\n", parser.WithLaxTags())
		assert.Equal(t, `{"k":".inf"}`, fromBytes)
		assert.Equal(t, `{"k":".inf"}`, fromTokens)
	})
}

// aTagDecidesWhetherAnInfinityConvertsCase holds a document and the JSON or the error text both converters give for it.
type aTagDecidesWhetherAnInfinityConvertsCase struct {
	src  string
	want string
}

func anInfinityUnderAStringTagCases() iter.Seq[aTagDecidesWhetherAnInfinityConvertsCase] {
	return slices.Values([]aTagDecidesWhetherAnInfinityConvertsCase{
		{src: "!!str .inf: v\n", want: `{".inf":"v"}`},
		{src: "[!!str .nan]\n", want: `[".nan"]`},
		{src: "k: !!str &x .inf\n", want: `{"k":".inf"}`},
		{src: "k: !!str &x .inf\nj: *x\n", want: `{"k":".inf","j":".inf"}`},
		{src: "k: !!str -.inf\n", want: `{"k":"-.inf"}`},
		{src: "k: !!str .inf\n", want: `{"k":".inf"}`},
		{src: "k: !!str .nan\n", want: `{"k":".nan"}`},
		{src: "k: !a .inf\n", want: `{"k":".inf"}`},
		{src: "k: \".inf\"\n", want: `{"k":".inf"}`},
		{src: "k: &x !!str .inf\n", want: `{"k":".inf"}`},
		{src: "{!!str .inf: v}\n", want: `{".inf":"v"}`},
	})
}

func anInfinityAsANumberCases() iter.Seq[aTagDecidesWhetherAnInfinityConvertsCase] {
	return slices.Values([]aTagDecidesWhetherAnInfinityConvertsCase{
		{src: "!!float .inf: v\n", want: "JSON has no number for .inf"},
		{src: "k: !!float &x .nan\n", want: "JSON has no number for .nan"},
		{src: "k: !!float -.inf\n", want: "JSON has no number for -.inf"},
		{src: "k: !!float .inf\n", want: "JSON has no number for .inf"},
		{src: "k: !!int .inf\n", want: `cannot read ".inf" as !!int`},
		{src: "k: &x !!float .nan\n", want: "JSON has no number for .nan"},
		{src: "k: .inf\n", want: "JSON has no number for .inf"},
	})
}
