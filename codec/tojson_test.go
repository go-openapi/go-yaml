// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/internal/corpus"
	"github.com/go-openapi/go-yaml/internal/fuzzseeds"
	"github.com/go-openapi/go-yaml/internal/yamltestsuite"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// toJSONViaValues decodes src into an ordered map and encodes the result as JSON.
// The tests compare ToJSON with it.
func toJSONViaValues(src []byte) ([]byte, error) {
	var v any
	if err := codec.Unmarshal(src, &v, codec.UseOrderedMap(), treeOnly()); err != nil {
		return nil, err
	}

	return codec.Marshal(v, codec.JSON())
}

// TestToJSONMatchesTheValueConverter converts every document of the corpus with ToJSON and with toJSONViaValues,
// the value converter, and compares the results.
//
// It compares JSON values and not bytes:
// ToJSON writes compactly, and the value converter writes a space after every ":" and ",".
//
// It skips a document the value converter cannot write as JSON, and a difference that knownJSONDivergence accepts.
func TestToJSONMatchesTheValueConverter(t *testing.T) {
	t.Parallel()

	var compared, skipped, refused int
	for _, src := range jsonSources(t) {
		want, wantErr := toJSONViaValues([]byte(src.text))
		got, gotErr := codec.ToJSON([]byte(src.text))

		if errors.Is(gotErr, yamlerrors.ErrNotJSON) {
			// ToJSON parses with parser.WithJSONCompatible, so it rejects a document JSON cannot hold:
			// a collection used as a mapping key or an alias to one, an infinity or NaN, and a cycle.
			//
			// The value converter may reject the document too,
			// for that reason or for another one, or may write it its own way.
			// Do not compare the reasons:
			// a document can be wrong in two ways, and each converter then reports another one.
			if wantErr != nil {
				t.Logf("%s: ToJSON refuses it as not JSON and the value converter refuses it too: %v",
					src.name, firstLine(wantErr.Error()))
			}
			refused++

			continue
		}
		if gotErr == nil && errors.Is(wantErr, yamlerrors.ErrDuplicateKey) &&
			strings.Contains(wantErr.Error(), "decode to one float64") {
			// The value converter decodes into Go values, where 1.0 and 1.00000000000000000001 are one float64 key.
			// JSON names a key by its text, so ToJSON writes both.
			t.Logf("%s: two keys in JSON and one in Go: %v", src.name, firstLine(wantErr.Error()))
			skipped++

			continue
		}
		if wantErr != nil || gotErr != nil {
			// Both must reject the document.
			assert.Equalf(t, wantErr != nil, gotErr != nil,
				"%s: value converter err=%v, folding converter err=%v", src.name, wantErr, gotErr)

			continue
		}

		wantValue, err := readJSON(want)
		if err != nil {
			// The value converter wrote text that is not JSON:
			// a control character takes YAML's "\a" escape, for example.
			// Only ToJSON has to write JSON.
			_, gotErr := readJSON(got)
			require.NoErrorf(t, gotErr,
				"%s: value converter wrote %q, which is not JSON, and the folding converter wrote %q, which is not JSON either",
				src.name, want, got)
			skipped++

			continue
		}

		gotValue, err := readJSON(got)
		require.NoErrorf(t, err, "%s: folding converter wrote %q, which is not JSON", src.name, got)

		var excused []string
		if !sameJSON(wantValue, gotValue, &excused) {
			if reason, ok := knownJSONDivergence(wantValue, gotValue); ok {
				t.Logf("%s: %s", src.name, reason)
				skipped++

				continue
			}

			assert.Failf(t, "converters disagree",
				"%s\nvalue converter: %s\nfolding converter: %s", src.name, want, got)
		}

		if len(excused) > 0 {
			t.Logf("%s: %s", src.name, excused[0])
			skipped++

			continue
		}

		compared++
	}

	t.Logf("%d documents converted the same way, %d diverge on purpose, %d refused as not JSON",
		compared, skipped, refused)
}

// knownJSONDivergence reports whether two values differ only in a way this test accepts, and returns the reason.
//
// The value converter may write a number too wide for an int64 or a float64 as a quoted string.
// ToJSON writes it as a number.
func knownJSONDivergence(want, got any) (string, bool) {
	wantText, isText := want.(string)

	gotNumber, isNumber := got.(json.Number)
	if !isText || !isNumber {
		return "", false
	}

	// Compare by value and not through a float64, which returns a range error for these numbers:
	// a big.Int of forty digits, or a big.Float of -2.91e+1267.
	if sameNumber(json.Number(wantText), gotNumber) {
		return "a number too wide for a machine word is written as a number, not a string", true
	}

	// Accepts math.MinInt64 from ToJSON for an explicit "!!int" on an integer wider than a machine word.
	// TestFixedAnIntTagOnAWideIntegerKeepsItsDigits checks that ToJSON keeps the digits, so this case should not occur.
	if gotNumber.String() == "-9223372036854775808" && wantText != gotNumber.String() {
		return "an explicit !!int on a wide integer makes ToJSON write MinInt64", true
	}

	return "", false
}

// keyNamingTheSameNumber returns the entry of g whose key spells the same
// number as k, where the two texts are different.
//
// Both keys have to parse as a float for this to fire, so it never rescues a
// pair of keys that merely look alike.
func keyNamingTheSameNumber(g map[string]any, k string) (any, bool) {
	want, err := strconv.ParseFloat(k, 64)
	if err != nil {
		return nil, false
	}

	for other, v := range g {
		got, err := strconv.ParseFloat(other, 64)
		if err == nil && got == want {
			return v, true
		}
	}

	return nil, false
}

// numberBeyondBigFloat accepts a zero from the value converter where ToJSON writes a number past big.Float's exponent.
//
// A big.Float holds its exponent in an int32, so it cannot hold a number past 1e2147483647.
// The decoder reads such a number as an infinity, so this case should not occur.
// ToJSON writes the digits of the document:
// RFC 8259 section 6 lets an implementation set limits on a number, and sets none itself.
func numberBeyondBigFloat(want, got any) (string, bool) {
	gotNumber, isNumber := got.(json.Number)
	if !isNumber {
		return "", false
	}

	if _, ok := new(big.Float).SetPrec(512).SetString(gotNumber.String()); ok {
		return "", false
	}

	wantNumber, wantIsNumber := want.(json.Number)
	if !wantIsNumber {
		return "", false
	}

	if zero, err := wantNumber.Float64(); err != nil || zero != 0 {
		return "", false
	}

	return "the decoder reads a number past big.Float's exponent as zero, where ToJSON writes the text", true
}

// jsonCounterpart returns the value got holds for want's key k:
// under k itself, or under another name of the same number, and it then adds the reason to excused.
func jsonCounterpart(got map[string]any, k string, excused *[]string) (any, bool) {
	if other, found := got[k]; found {
		return other, true
	}

	// Accepts "226" from the value converter where ToJSON writes "226.0" for a key under an explicit "!!float".
	// Both name such a key "226.0", so this case should not occur.
	if float, renamed := got[k+".0"]; renamed {
		*excused = append(*excused,
			"an explicit !!float on a key is named as an integer through the decoder")

		return float, true
	}

	// A float key with more digits than a float64 holds has two names.
	// ToJSON names it by its digits, and the value converter by the float64 it rounds to.
	if number, renamed := keyNamingTheSameNumber(got, k); renamed {
		*excused = append(*excused,
			"a float key written the long way keeps its source text through ToJSON")

		return number, true
	}

	return nil, false
}

// sameJSON compares two decoded documents, with numbers compared by value.
//
// UseNumber keeps a number as the text it was written with,
// and the two converters may write one number two ways, such as 4.810363808109991e-10 and 0.0000000004810363808109991.
// So sameNumber compares them by value.
func sameJSON(want, got any, excused *[]string) bool {
	switch w := want.(type) {
	case json.Number:
		g, ok := got.(json.Number)
		if !ok {
			return false
		}

		if sameNumber(w, g) {
			return true
		}

		// Accept a known difference on this one value, and go on with the rest of the document.
		if reason, known := numberBeyondBigFloat(w, g); known {
			*excused = append(*excused, reason)

			return true
		}

		return false
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(w) != len(g) {
			return false
		}

		for k, v := range w {
			other, found := jsonCounterpart(g, k, excused)
			if !found || !sameJSON(v, other, excused) {
				return false
			}
		}

		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return false
		}

		for i := range w {
			if !sameJSON(w[i], g[i], excused) {
				return false
			}
		}

		return true
	case string:
		if reason, known := knownJSONDivergence(want, got); known {
			*excused = append(*excused, reason)

			return true
		}

		return assert.ObjectsAreEqual(want, got)
	default:
		return assert.ObjectsAreEqual(want, got)
	}
}

// sameNumber compares two JSON numbers.
//
// It compares two numbers a float64 can hold as float64s.
// One converter writes the shortest text of the float64 and the other the digits of the document:
// -18097.449829101555 and -18097.4498291015562 are one float64.
//
// It compares a number too wide for a float64 exactly, as an arbitrary-precision decimal.
// JSON sets no bound on magnitude, and ToJSON writes "1e400" as the document does.
func sameNumber(a, b json.Number) bool {
	const precision = 512

	af, aerr := a.Float64()
	bf, berr := b.Float64()

	if aerr == nil && berr == nil && !math.IsInf(af, 0) && !math.IsInf(bf, 0) {
		return af == bf
	}

	x, okA := new(big.Float).SetPrec(precision).SetString(a.String())
	y, okB := new(big.Float).SetPrec(precision).SetString(b.String())

	if !okA || !okB {
		return a.String() == b.String()
	}

	return x.Cmp(y) == 0
}

// readJSON decodes with UseNumber, so a number keeps the text it was written with.
//
// ToJSON writes the digits of the document, and "1e400" is valid JSON:
// RFC 8259 section 6 lets an implementation set limits on a number, and sets none itself.
// Decoding into an any without UseNumber converts every number to a float64 and rejects that one.
func readJSON(text []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()

	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}

	return out, nil
}

type jsonSource struct{ name, text string }

// jsonSources is every document the converters are held to: the YAML test
// suite, the generated shapes and the fuzz seeds.
func jsonSources(t *testing.T) []jsonSource {
	t.Helper()

	var srcs []jsonSource

	suites, err := yamltestsuite.TestSuites()
	require.NoError(t, err)
	for _, s := range suites {
		srcs = append(srcs, jsonSource{name: "suite/" + s.Name, text: string(s.InYAML)})
	}

	for c := range jsonSourceGeneratorCases() {
		for _, n := range []int{1, 10, 200} {
			srcs = append(srcs, jsonSource{
				name: fmt.Sprintf("corpus/%s-%d", c.name, n),
				text: c.gen(n),
			})
		}
	}

	seeds, err := fuzzseeds.All()
	require.NoError(t, err)
	for i, seed := range seeds {
		srcs = append(srcs, jsonSource{name: fmt.Sprintf("fuzzseed/%04d", i), text: seed})
	}

	return srcs
}

// jsonSourceGeneratorCase holds a corpus generator and the name its documents go by.
type jsonSourceGeneratorCase struct {
	name string
	gen  func(int) string
}

func jsonSourceGeneratorCases() iter.Seq[jsonSourceGeneratorCase] {
	return slices.Values([]jsonSourceGeneratorCase{
		{"flat-map", corpus.FlatMap},
		{"flat-sequence", corpus.FlatSequence},
		{"nested-doc", corpus.NestedDoc},
		{"anchored", corpus.Anchored},
		{"block-scalars", corpus.BlockScalars},
	})
}

// firstLine keeps a log line to the parser's own words, since an error here
// carries the offending source and a caret under it.
func firstLine(text string) string {
	for i := range len(text) {
		if text[i] == '\n' {
			return text[:i]
		}
	}

	return text
}

// TestToJSONSpelling checks the text ToJSON writes.
//
// A float keeps the digits of the document where JSON writes a number the same way:
// "1e3" stays "1e3", and a value of twenty-five significant digits keeps all of them.
// ToJSON rewrites ".5", "5.", "007.5" and "+1.5" to JSON's grammar, digit for digit.
// It writes YAML 1.1's base-60 floats, and its octal integers under "!!float", as their value.
//
// TestToJSONMatchesTheValueConverter cannot check this, because JSON has one number type and 1.0 equals 1 there.
// The fractional part matters: converted back to YAML, a bare "1" reads as an integer.
func TestToJSONSpelling(t *testing.T) {
	for tc := range toJSONSpellingCases() {
		t.Run(tc.src, func(t *testing.T) {
			got, err := codec.ToJSON([]byte(tc.src))
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
		})
	}
}

// toJSONSpellingCase holds a document and the JSON text it converts to.
type toJSONSpellingCase struct {
	src, want string
}

func toJSONSpellingCases() iter.Seq[toJSONSpellingCase] {
	return slices.Values([]toJSONSpellingCase{
		{"a: 1.0\n", `{"a":1.0}`},
		{"a: 1e3\n", `{"a":1e3}`},
		{"a: 1.230\n", `{"a":1.230}`},
		{"a: 0.1234567890123456789012345\n", `{"a":0.1234567890123456789012345}`},
		{"a: .5\n", `{"a":0.5}`},
		{"a: 5.\n", `{"a":5.0}`},
		{"a: 007.5\n", `{"a":7.5}`},
		{"a: +1.5\n", `{"a":1.5}`},
		{"a: +0.12345678901234567890123\n", `{"a":0.12345678901234567890123}`},
		{"a: .5e10\n", `{"a":0.5e10}`},
		{"a: !!float +1.5\n", `{"a":1.5}`},
		{"a: !!float 0.12345678901234567890123\n", `{"a":0.12345678901234567890123}`},
		{"a: !!float .5e10\n", `{"a":0.5e10}`},
		{"%YAML 1.1\n---\na: 1_000.5\n", `{"a":1000.5}`},
		// A key is a string named after its value, as a bare "1e3" key names
		// its entry 1000.0, so an anchored float written from its digits as a
		// value still names the entry an alias keys by its value.
		{"a: &a1 !!float 1e3\n*a1 : v\n", `{"a":1e3,"1000.0":"v"}`},
		{"!!float &a 1e3: x\nb: *a\n", `{"1000.0":"x","b":1e3}`},
		// No text rewrite spells these, so they are written as their value.
		{"%YAML 1.1\n---\na: 190:20:30.15\n", `{"a":685230.15}`},
		{"%YAML 1.1\n---\na: !!float 017\n", `{"a":15.0}`},
		// Past and below what a float64 holds, both written as numbers. JSON
		// bounds neither, and what a reader makes of them is the reader's:
		// encoding/json refuses the first into a float64 and rounds the second
		// to zero, and json.Number reads both.
		{"a: 1e400\n", `{"a":1e400}`},
		{"a: 1e-400\n", `{"a":1e-400}`},
		{"a: 1.5\n", `{"a":1.5}`},
		{"a: -0.0\n", `{"a":-0.0}`},
		{"a: 3\n", `{"a":3}`},
		// "-0" is a JSON number and keeps its sign, as "-0.0" does.
		{"a: -0\n", `{"a":-0}`},
		{"a: -9223372036854775808\n", `{"a":-9223372036854775808}`},
		{"a: 18446744073709551615\n", `{"a":18446744073709551615}`},
		{"a: 0x1F\n", `{"a":31}`},
		{"a: !!float 12\n", `{"a":12.0}`},
		{"a: 18446744073709551616\n", `{"a":18446744073709551616}`},
		{"a: 123456789012345678901234567890\n", `{"a":123456789012345678901234567890}`},
		{"a: 07\n", `{"a":7}`},
		{"a: \"07\"\n", `{"a":"07"}`},
		{"a: yes\n", `{"a":"yes"}`},
		{"a: |\n  x\n", `{"a":"x\n"}`},
	})
}

// TestToJSONRefusesWhatJSONCannotSpell checks the documents that ToJSON rejects with ErrNotJSON.
//
// JSON has no collection as a member name, no infinity, no NaN and no cycle.
// ToJSON parses with parser.WithJSONCompatible, which rejects them.
// Writing the collection's JSON text as the name, or null for the number, would lose the value with no error.
//
// The parser resolves an alias used as a key, however deep its anchor is,
// so "? *x" is rejected where x names a collection.
func TestToJSONRefusesWhatJSONCannotSpell(t *testing.T) {
	for tc := range toJSONRefusesWhatJSONCannotSpellCases() {
		src, want := tc.src, tc.want
		t.Run(src, func(t *testing.T) {
			_, err := codec.ToJSON([]byte(src))
			require.Error(t, err)
			assert.ErrorIs(t, err, yamlerrors.ErrNotJSON)
			assert.Contains(t, err.Error(), want)

			// The same document parses, since it is well-formed YAML and only
			// the conversion is impossible.
			_, err = parser.ParseBytes([]byte(src))
			assert.NoError(t, err)
		})
	}
}

// toJSONRefusesWhatJSONCannotSpellCase holds a document ToJSON refuses and a part of its error message.
type toJSONRefusesWhatJSONCannotSpellCase struct {
	src  string
	want string
}

func toJSONRefusesWhatJSONCannotSpellCases() iter.Seq[toJSONRefusesWhatJSONCannotSpellCase] {
	return slices.Values([]toJSONRefusesWhatJSONCannotSpellCase{
		{src: "? [a, b]\n: 1\n", want: "a sequence cannot be a JSON key"},
		{src: "? {a: 1}\n: 2\n", want: "a mapping cannot be a JSON key"},
		{src: "{? [a]: 1}\n", want: "a sequence cannot be a JSON key"},
		{src: "? &x [a]\n: 1\n", want: "a sequence cannot be a JSON key"},
		{src: "? !!seq [a]\n: 1", want: "a sequence cannot be a JSON key"},
		{src: "a: .inf\n", want: "JSON has no number for .inf"},
		{src: "a: -.inf\n", want: "JSON has no number for -.inf"},
		{src: "a: .nan\n", want: "JSON has no number for .nan"},
		{src: ".inf: a\n", want: "JSON has no number for .inf"},

		{src: "a: &x [1, 2]\n? *x\n: 3\n", want: "a sequence cannot be a JSON key"},
		{src: "a: &x {p: 1}\n? *x\n: 3\n", want: "a mapping cannot be a JSON key"},
		{src: "a: &x !!seq [1]\n? *x\n: 3\n", want: "a sequence cannot be a JSON key"},
		{src: "outer:\n  inner: &x [1, 2]\n? *x\n: 3\n", want: "a sequence cannot be a JSON key"},
		{src: "a: &x [ *x ]\n", want: "a cycle cannot be written as JSON"},
		{src: "a: &x {b: *x}\n", want: "a cycle cannot be written as JSON"},
		{src: "a: &x\n  - *x\n", want: "a cycle cannot be written as JSON"},
		{src: "a: &x [ &y [ *x ], *y ]\n", want: "a cycle cannot be written as JSON"},
	})
}

// TestToJSONConvertsTheFirstDocument holds ToJSON to the document Unmarshal
// reads, whatever the first document of the stream is.
//
// An empty document has no node,
// so counting the nodes at the root would take "b: 2" for the first document of "---" over "---" over "b: 2".
// The writer reads the document number from parser.Step.Document.
func TestToJSONConvertsTheFirstDocument(t *testing.T) {
	for tc := range toJSONConvertsTheFirstDocumentCases() {
		t.Run(tc.name, func(t *testing.T) {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.writes, string(out), "%q", tc.src)
		})
	}
}

// toJSONConvertsTheFirstDocumentCase holds a stream and the JSON its first document converts to.
type toJSONConvertsTheFirstDocumentCase struct {
	name, src, writes string
}

func toJSONConvertsTheFirstDocumentCases() iter.Seq[toJSONConvertsTheFirstDocumentCase] {
	return slices.Values([]toJSONConvertsTheFirstDocumentCase{
		{
			name:   "an empty first document is a null, not a skip",
			src:    "---\n---\nb: 2\n",
			writes: "null",
		},
		{
			name:   "an explicit null reads the same way",
			src:    "---\nnull\n---\nb: 2\n",
			writes: "null",
		},
		{
			name:   "a first document with a body",
			src:    "---\na: 1\n---\nb: 2\n",
			writes: `{"a":1}`,
		},
		{
			name:   "with no opening marker",
			src:    "a: 1\n---\nb: 2\n",
			writes: `{"a":1}`,
		},
		{
			name:   "a stream of empty documents",
			src:    "---\n---\n",
			writes: "null",
		},
		{
			name:   "one empty document",
			src:    "---\n",
			writes: "null",
		},
		{
			name:   "an empty stream",
			src:    "",
			writes: "null",
		},
		{
			name:   "a stream holding only a comment",
			src:    "# c\n",
			writes: "null",
		},
		{
			name:   "an empty last document does not reach the first",
			src:    "a: 1\n---\n",
			writes: `{"a":1}`,
		},

		// A "%YAML" or "%TAG" line is a document of the parse in its own
		// right, ahead of the one it applies to, so the document to convert is
		// the one past the directives.
		{
			name:   "a version directive",
			src:    "%YAML 1.2\n---\na: 1\n---\nb: 2\n",
			writes: `{"a":1}`,
		},
		{
			name:   "a tag directive",
			src:    "%TAG !e! tag:yaml.org,2002:\n---\na: !e!str 1\n",
			writes: `{"a":"1"}`,
		},
		{
			name:   "two directive lines",
			src:    "%YAML 1.2\n%TAG !e! tag:yaml.org,2002:\n---\na: !e!str 1\n",
			writes: `{"a":"1"}`,
		},
		{
			name:   "a directive over an empty document",
			src:    "%YAML 1.2\n---\n---\nb: 2\n",
			writes: "null",
		},
		{
			name:   "a directive and nothing after it",
			src:    "%YAML 1.2\n---\n",
			writes: "null",
		},
		{
			name:   "a directive on a later document does not move the first",
			src:    "a: 1\n...\n%YAML 1.2\n---\nb: 2\n",
			writes: `{"a":1}`,
		},
		{
			// The version is scoped to the document it opens, and that document
			// is the one converted.
			name:   "a 1.1 directive reaches the document it opens",
			src:    "%YAML 1.1\n---\na: yes\n---\nb: yes\n",
			writes: `{"a":true}`,
		},
	})
}

// TestToJSONReadsThePastTheFirstDocument checks that ToJSON converts the rest of the stream too and drops the result.
// It returns an error for a document JSON cannot hold, wherever it is in the stream.
func TestToJSONReadsThePastTheFirstDocument(t *testing.T) {
	for tc := range toJSONReadsThePastTheFirstDocumentCases() {
		t.Run(tc.says, func(t *testing.T) {
			_, err := codec.ToJSON([]byte(tc.src))
			require.Errorf(t, err, "%q", tc.src)
			assert.Contains(t, err.Error(), tc.says, "%q", tc.src)
		})
	}

	t.Run("a duplicate key past the first document is still refused", func(t *testing.T) {
		_, err := codec.ToJSON([]byte("a: 1\n---\nb: 1\nb: 2\n"))
		require.Error(t, err)
		assert.ErrorIs(t, err, yamlerrors.ErrDuplicateKey)
	})
}

// toJSONReadsThePastTheFirstDocumentCase holds a stream with a later document JSON cannot hold, and the error it gives.
type toJSONReadsThePastTheFirstDocumentCase struct {
	src, says string
}

func toJSONReadsThePastTheFirstDocumentCases() iter.Seq[toJSONReadsThePastTheFirstDocumentCase] {
	return slices.Values([]toJSONReadsThePastTheFirstDocumentCase{
		{src: "a: 1\n---\nb: .inf\n", says: "JSON has no number for .inf"},
		{src: "a: 1\n---\nb: *nope\n", says: `could not find alias "nope"`},
		{src: "a: 1\n---\n&x [ *x ]\n", says: "a cycle cannot be written as JSON"},

		// The first document is empty.
		{src: "---\n---\nb: .inf\n", says: "JSON has no number for .inf"},
		{src: "---\n---\n[a]: 1\n", says: "a sequence cannot be a JSON key"},
	})
}

// TestToJSONReadsTheTagsItKnows records what each tag of the YAML type
// repository converts to, and that a tag it does not know is transparent.
//
// An explicit tag reaches the converter as a node around the value.
// In "!!merge <<: *base", the merge key is inside a tag node, and the converter must still merge.
func TestToJSONReadsTheTagsItKnows(t *testing.T) {
	for tc := range toJSONReadsTheTagsItKnowsCases() {
		t.Run(tc.name, func(t *testing.T) {
			got, err := codec.ToJSON([]byte(tc.src))
			require.NoError(t, err)
			require.Truef(t, json.Valid(got), "wrote %s, which is not JSON", got)
			assert.Equal(t, tc.want, string(got))
		})
	}
}

// toJSONReadsTheTagsItKnowsCase holds a tagged document and the JSON it converts to.
type toJSONReadsTheTagsItKnowsCase struct {
	name, src, want string
}

func toJSONReadsTheTagsItKnowsCases() iter.Seq[toJSONReadsTheTagsItKnowsCase] {
	return slices.Values([]toJSONReadsTheTagsItKnowsCase{
		{"str", "a: !!str 12\n", `{"a":"12"}`},
		{"int", `a: !!int "12"` + "\n", `{"a":12}`},
		{"float", "a: !!float 12\n", `{"a":12.0}`},
		{"bool", "a: !!bool yes\n", `{"a":true}`},
		{"null", "a: !!null ~\n", `{"a":null}`},
		{"binary", "a: !!binary aGk=\n", `{"a":"aGk="}`},

		// Transparent: the value is written as it stands.
		{"seq", "a: !!seq [1,2]\n", `{"a":[1,2]}`},
		{"map", "a: !!map {x: 1}\n", `{"a":{"x":1}}`},
		{"set", "a: !!set {x, y}\n", `{"a":{"x":null,"y":null}}`},
		// Not transparent: the tag names an ordered map, and JSON has no
		// ordering to lose, so the entries are written as one object holding
		// the order the sequence gave them.
		{"omap", "a: !!omap [{x: 1},{y: 2}]\n", `{"a":[{"x":1},{"y":2}]}`},

		// A timestamp is written as the instant it names, in RFC 3339, which is
		// what the value converter writes for the time.Time the decoder builds.
		// yaml.org/type/timestamp.html spells one several ways this does not.
		{"timestamp", "a: !!timestamp 2001-12-14\n", `{"a":"2001-12-14T00:00:00Z"}`},
		// ⚠️ A tag the core schema does not resolve leaves its scalar as text,
		// digits and all. The scanner types a scalar by its own grammar and a
		// tag it cannot resolve is not that grammar, so "!thing 12" is the
		// string "12" and not the number.
		{"local", "a: !thing 12\n", `{"a":"12"}`},
		{"unknown namespace", "a: !<tag:example.com,2020:thing> 12\n", `{"a":"12"}`},

		// ⚠️ And so are the three tags of the 1.1 type repository nothing here
		// resolves. They are parsed and carried on the node; the value under
		// them stands as it was written.
		{"pairs", "a: !!pairs [{x: 1},{x: 2}]\n", `{"a":[{"x":1},{"x":2}]}`},
		{"value", "a: !!value =\n", `{"a":"="}`},
		{"yaml", "a: !!yaml '!'\n", `{"a":"!"}`},

		// The long form of a tag the core schema resolves. "!!int" is
		// shorthand for tag:yaml.org,2002:int, so the two mean the same.
		{"long form int", "a: !<tag:yaml.org,2002:int> \"12\"\n", `{"a":12}`},
		{"long form str", "a: !<tag:yaml.org,2002:str> 12\n", `{"a":"12"}`},
		{"long form bool", "a: !<tag:yaml.org,2002:bool> yes\n", `{"a":true}`},
		{"long form seq", "a: !<tag:yaml.org,2002:seq> [1,2]\n", `{"a":[1,2]}`},
		{"long form map", "a: !<tag:yaml.org,2002:map> {x: 1}\n", `{"a":{"x":1}}`},
		{"long form merge", "b: &b {x: 1}\na:\n  !<tag:yaml.org,2002:merge> <<: *b\n", `{"b":{"x":1},"a":{"x":1}}`},

		// The merge tag written out reads as the "<<" it stands on.
		{"merge", "b: &b {x: 1}\na:\n  !!merge <<: *b\n", `{"b":{"x":1},"a":{"x":1}}`},
		{"merge overridden", "b: &b {x: 1}\na:\n  !!merge <<: *b\n  x: 9\n", `{"b":{"x":1},"a":{"x":9}}`},
	})
}

// TestAFloatPastTheExponentBoundIsAnInfinityOrZero covers a float whose
// decimal exponent is past ±1000, which every path reads as an infinity of its
// sign, or zero.
//
// A key past the bound is named by the digits of its text, so "1e10000000" and ".inf" are two keys.
// Do not write such a number as a decimal to name it: the time grows with about the square of the exponent.
func TestAFloatPastTheExponentBoundIsAnInfinityOrZero(t *testing.T) {
	inf := math.Inf(1)

	for tc := range aFloatPastTheExponentBoundIsAnInfinityOrZeroCases() {
		src, want := tc.src, tc.want
		// An any goes down the walk, a MapSlice under treeOnly builds the
		// tree, and a struct takes the typed walk.
		var walked any
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &walked), "the walk: %q", src)
		asMap, isMap := walked.(map[string]any)
		require.Truef(t, isMap, "the walk: %q", src)
		assert.Equalf(t, want, asMap["a"], "the walk: %q", src)

		var tree codec.MapSlice
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &tree, codec.UseOrderedMap(), treeOnly()), "the tree: %q", src)
		v, _ := tree.Get("a")
		assert.Equalf(t, want, v, "the tree: %q", src)

		var typed struct{ A float64 }
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &typed), "the typed walk: %q", src)
		assert.Equalf(t, want, typed.A, "the typed walk: %q", src)
	}

	t.Run("inside the bound a float too wide for a float64 stays a *big.Float", func(t *testing.T) {
		var walked any
		require.NoError(t, codec.Unmarshal([]byte("a: 1e1000\n"), &walked))
		asMap, isMap := walked.(map[string]any)
		require.True(t, isMap)
		assert.IsType(t, (*big.Float)(nil), asMap["a"], "the walk")
	})

	t.Run("as a key it keeps its digits and decodes to an infinity or zero", func(t *testing.T) {
		var named map[string]string
		require.NoError(t, codec.Unmarshal([]byte("1e10000000: a\n"), &named))
		assert.Equal(t, map[string]string{"1e+10000000": "a"}, named)

		var keyed map[float64]string
		require.NoError(t, codec.Unmarshal([]byte("1e10000000: a\n"), &keyed))
		assert.Equal(t, map[float64]string{inf: "a"}, keyed)

		for _, src := range []string{"1e10000000: a\n.inf: b\n", "1e2000: a\n1e3000: b\n", "1e-2000: a\n0.0: b\n"} {
			file, err := parser.ParseBytes([]byte(src))
			require.NoErrorf(t, err, "%q", src)
			assert.Emptyf(t, file.Docs[0].Body.(*ast.MappingNode).Duplicates, "two keys to YAML: %q", src)

			var names map[string]string
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &names), "%q", src)
			assert.Lenf(t, names, 2, "%q", src)

			// The two keys are one float64 in Go.
			var walked any
			assert.ErrorIsf(t, codec.Unmarshal([]byte(src), &walked), yamlerrors.ErrDuplicateKey, "the walk: %q", src)
			var tree codec.MapSlice
			assert.ErrorIsf(t, codec.Unmarshal([]byte(src), &tree, codec.UseOrderedMap(), treeOnly()),
				yamlerrors.ErrDuplicateKey, "the tree: %q", src)
		}
	})
}

// aFloatPastTheExponentBoundIsAnInfinityOrZeroCase holds a document with a float past the bound and the float it reads as.
type aFloatPastTheExponentBoundIsAnInfinityOrZeroCase struct {
	src  string
	want float64
}

func aFloatPastTheExponentBoundIsAnInfinityOrZeroCases() iter.Seq[aFloatPastTheExponentBoundIsAnInfinityOrZeroCase] {
	return slices.Values([]aFloatPastTheExponentBoundIsAnInfinityOrZeroCase{
		{src: "a: !!float -1e2000\n", want: math.Inf(-1)},
		{src: "a: !!float 1e2000\n", want: math.Inf(1)},
		{src: "a: -1e1001\n", want: math.Inf(-1)},
		{src: "a: -1e2147483647\n", want: math.Inf(-1)},
		{src: "a: 1e-1001\n", want: 0},
		{src: "a: 1e-2147483647\n", want: 0},
		{src: "a: 1e10000000\n", want: math.Inf(1)},
		{src: "a: 1e1001\n", want: math.Inf(1)},
		{src: "a: 1e2147483647\n", want: math.Inf(1)},
	})
}

// TestFixedAMergedKeyIsNotFoldedIntoAJSONMember merges a key that writes the JSON member of a key of another kind,
// 1 and "1", under both forms of a merge: a bare "<<" under %YAML 1.1, and "!!merge <<" under 1.2.
//
// YAML holds both keys and a JSON object cannot,
// so ToJSON rejects the document with ErrNotJSON, as it does when one mapping writes both keys.
// A merged key of the same kind is overridden.
func TestFixedAMergedKeyIsNotFoldedIntoAJSONMember(t *testing.T) {
	const clash = `two keys write the JSON member "1", first defined at`
	spellings := []struct{ header, merge string }{
		{"%YAML 1.1\n---\n", "<<"},
		{"", "!!merge <<"},
	}

	for _, tc := range []struct {
		src     string
		want    string // the JSON, where the document converts
		allowed string // the JSON under parser.WithAllowDuplicateMapKey, where it does not
	}{
		// From an alias, the own key after the merge and before it.
		{src: "a: &m {\"1\": merged}\nb: {M: *m, 1: own}\n", allowed: `{"a":{"1":"merged"},"b":{"1":"own"}}`},
		{src: "a: &m {\"1\": merged}\nb: {1: own, M: *m}\n", allowed: `{"a":{"1":"merged"},"b":{"1":"own"}}`},
		// From a mapping written in place.
		{src: "b: {M: {\"1\": merged}, 1: own}\n", allowed: `{"b":{"1":"own"}}`},
		// Between two sources of one merge.
		{src: "b: {M: [{1: first}, {\"1\": second}]}\n", allowed: `{"b":{"1":"first"}}`},
		// From a source that brings the key in by a merge of its own.
		{src: "a: &a {\"1\": m}\nc: &c {M: *a}\nb: {M: *c, 1: own}\n", allowed: `{"a":{"1":"m"},"c":{"1":"m"},"b":{"1":"own"}}`},
		// Inside a source the converter reads whole from the tree.
		{src: "b: {M: &k {M: {\"1\": m}, 1: own}}\n", allowed: `{"b":{"1":"own"}}`},
		// Keys of one kind: the own key overrides, and an earlier source a later one.
		{src: "a: &m {1: merged}\nb: {M: *m, 1: own}\n", want: `{"a":{"1":"merged"},"b":{"1":"own"}}`},
		{src: "b: {M: {\"1\": merged}, \"1\": own}\n", want: `{"b":{"1":"own"}}`},
		{src: "b: {M: [{1: first}, {1: second}]}\n", want: `{"b":{"1":"first"}}`},
	} {
		for _, spelling := range spellings {
			src := []byte(spelling.header + strings.ReplaceAll(tc.src, "M", spelling.merge))

			out, err := codec.ToJSON(src)
			tokens := codec.ToJSONTokens(src)
			for range tokens.Tokens() {
			}
			if tc.want != "" {
				require.NoErrorf(t, err, "%q", src)
				assert.JSONEqf(t, tc.want, string(out), "%q", src)
				require.NoErrorf(t, tokens.Err(), "%q: ToJSONTokens", src)

				continue
			}

			require.ErrorIsf(t, err, yamlerrors.ErrNotJSON, "%q", src)
			assert.Containsf(t, err.Error(), clash, "%q", src)
			require.ErrorIsf(t, tokens.Err(), yamlerrors.ErrNotJSON, "%q: ToJSONTokens", src)
			assert.Containsf(t, tokens.Err().Error(), clash, "%q: ToJSONTokens", src)

			out, err = codec.ToJSON(src, parser.WithAllowDuplicateMapKey())
			require.NoErrorf(t, err, "%q: allowed", src)
			assert.JSONEqf(t, tc.allowed, string(out), "%q: allowed", src)
		}
	}
}

func TestAFloatPastTheExponentBoundConvertsToTheNumberWritten(t *testing.T) {
	// TestAFloatPastTheExponentBoundConvertsToTheNumberWritten checks ToJSON and ToJSONTokens on a float
	// whose decimal exponent is past +1000 or -1000.
	//
	// The decoder reads one as an infinity or zero, as Go's types require.
	// JSON sets no bound on a number, so both converters write the digits of the document, rewritten to JSON's grammar.
	for tc := range aFloatPastTheExponentBoundConvertsToTheNumberWrittenCases() {
		src, want := tc.src, tc.want
		t.Run(src, func(t *testing.T) {
			out, err := codec.ToJSON([]byte(src))
			require.NoError(t, err)
			assert.Equal(t, `{"k":`+want+`}`, string(out), "the digits as written")

			s := codec.ToJSONTokens([]byte(src))
			var got []string
			for tk := range s.Tokens() {
				got = append(got, fmt.Sprintf("%v:%s", tk.Kind, tk.Value))
			}
			require.NoError(t, s.Err())
			assert.Contains(t, got, "number:"+want)
		})
	}
}

// aFloatPastTheExponentBoundConvertsToTheNumberWrittenCase holds a document with a float past the bound and its JSON digits.
type aFloatPastTheExponentBoundConvertsToTheNumberWrittenCase struct {
	src  string
	want string
}

func aFloatPastTheExponentBoundConvertsToTheNumberWrittenCases() iter.Seq[aFloatPastTheExponentBoundConvertsToTheNumberWrittenCase] {
	return slices.Values([]aFloatPastTheExponentBoundConvertsToTheNumberWrittenCase{
		{src: "k: !!float 1e1001\n", want: "1e1001"},
		{src: "k: !!float -1e1001\n", want: "-1e1001"},
		{src: "k: +1e1001\n", want: "1e1001"},
		{src: "k: !!float +1e1001\n", want: "1e1001"},
		{src: "k: 1.e1001\n", want: "1e1001"},
		{src: "k: -1.e1001\n", want: "-1e1001"},
		{src: "k: !!float 1e-1001\n", want: "1e-1001"},
		{src: "k: !!float 1.5e1001\n", want: "1.5e1001"},
		{src: "k: !!float 007e1001\n", want: "7e1001"},

		// JSON writes these as the document does.
		{src: "k: 1e1001\n", want: "1e1001"},
		{src: "k: 1E+1001\n", want: "1E+1001"},
	})
}

// TestFixedBothConvertersTakeTheFirstDocument checks that ToJSON
// and the decoder both take the first document of a stream, empty or not.
//
// "---" over "---" over "b: 2" is a stream of two documents, and the first is empty, so both give null.
// TestToJSONConvertsTheFirstDocument checks more streams.
func TestFixedBothConvertersTakeTheFirstDocument(t *testing.T) {
	t.Run("an empty first document is a null to both", func(t *testing.T) {
		const src = "---\n---\nb: 2\n"

		out, err := codec.ToJSON([]byte(src))
		require.NoError(t, err)
		assert.Equal(t, "null", string(out), "ToJSON takes the first")

		assert.Equal(t, "null\n", throughValues(t, src), "and so does the decoder")
	})

	t.Run("a first document with content is taken by both", func(t *testing.T) {
		for tc := range fixedBothConvertersTakeTheFirstDocumentCases() {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equalf(t, tc.writes, string(out), "%q", tc.src)
		}
	})
}

// fixedBothConvertersTakeTheFirstDocumentCase holds a stream whose first document has content, and the JSON it converts to.
type fixedBothConvertersTakeTheFirstDocumentCase struct {
	src, writes string
}

func fixedBothConvertersTakeTheFirstDocumentCases() iter.Seq[fixedBothConvertersTakeTheFirstDocumentCase] {
	return slices.Values([]fixedBothConvertersTakeTheFirstDocumentCase{
		{src: "a: 1\n---\nb: 2\n", writes: `{"a":1}`},
		{src: "a: 1\n...\n---\nb: 2\n", writes: `{"a":1}`},
		{src: "1\n---\n2\n---\n3\n", writes: "1"},
	})
}

// throughValues is the converter ToJSON is held against: decode, then marshal.
func throughValues(t *testing.T, src string) string {
	t.Helper()

	var v any
	require.NoError(t, codec.Unmarshal([]byte(src), &v, codec.UseOrderedMap()))

	out, err := codec.Marshal(v, codec.JSON())
	require.NoError(t, err)

	return string(out)
}

// TestAKeyIsNamedByItsType checks the name a non-string mapping key gets in a map keyed by string and in JSON.
//
// The name is the canonical form of the key's type.
// An integer is written in decimal whatever its base, so "0x10" is named 16 and "007" is named 7.
// A float always has a "." or an exponent, so "1" and "1.0" are two keys with two names.
// With one name for both, ToJSON would write {"1":"a","1":"b"} and a reader would lose an entry.
func TestAKeyIsNamedByItsType(t *testing.T) {
	for tc := range aKeyIsNamedByItsTypeCases() {
		t.Run(tc.src, func(t *testing.T) {
			var decoded map[string]any
			require.NoError(t, codec.Unmarshal([]byte(tc.src), &decoded))
			assert.Equal(t, tc.want, decoded, "the decoder")

			var stringKeyed map[string]any
			require.NoError(t, codec.Unmarshal([]byte(tc.src), &stringKeyed, codec.UseStringKeys()))
			assert.Equal(t, tc.want, stringKeyed, "UseStringKeys")

			converted, err := codec.ToJSON([]byte(tc.src))
			require.NoError(t, err)

			var fromJSON map[string]any
			require.NoError(t, json.Unmarshal(converted, &fromJSON))
			assert.Equal(t, tc.want, fromJSON, "ToJSON wrote %s", converted)

			// One name for each key of the document.
			assert.Len(t, fromJSON, len(tc.want), "ToJSON wrote %s", converted)
		})
	}
}

// aKeyIsNamedByItsTypeCase holds a document and the string-keyed map every path reads it as.
type aKeyIsNamedByItsTypeCase struct {
	src  string
	want map[string]any
}

func aKeyIsNamedByItsTypeCases() iter.Seq[aKeyIsNamedByItsTypeCase] {
	return slices.Values([]aKeyIsNamedByItsTypeCase{
		// An integer and a float.
		{src: "1: a\n1.0: b\n", want: map[string]any{"1": "a", "1.0": "b"}},

		// An integer in decimal, whatever base the document wrote.
		{src: "0x10: a\n", want: map[string]any{"16": "a"}},
		{src: "007: a\n", want: map[string]any{"7": "a"}},
		// ⚠️ "-0x1" is a string and not an integer: the core schema writes a
		// hexadecimal as "0x" and digits with no sign in front of the prefix,
		// so it resolves as text and is named by it. That is a separate open
		// question about the resolver, not about naming.
		{src: "-0x1: a\n", want: map[string]any{"-0x1": "a"}},

		// A float in the shortest text that reads back as the same float64,
		// with ".0" where that text has neither a point nor an exponent.
		{src: "1e3: a\n", want: map[string]any{"1000.0": "a"}},
		{src: "1.5e3: a\n", want: map[string]any{"1500.0": "a"}},
		{src: "1.00: a\n", want: map[string]any{"1.0": "a"}},
		{src: "0.1: a\n", want: map[string]any{"0.1": "a"}},

		// And the exponent stays where the shortest text keeps one, so a wide
		// float is not expanded to precision it never had.
		{src: "1e30: a\n", want: map[string]any{"1e+30": "a"}},
		{src: "1e23: a\n", want: map[string]any{"1e+23": "a"}},
		{src: "1e300: a\n", want: map[string]any{"1e+300": "a"}},
		{src: "1e-6: a\n", want: map[string]any{"1e-06": "a"}},

		// Every spelling of a null and of a boolean names one entry.
		{src: "~: a\n", want: map[string]any{"null": "a"}},
		{src: "NULL: a\n", want: map[string]any{"null": "a"}},
		{src: "True: a\n", want: map[string]any{"true": "a"}},
		{src: "FALSE: a\n", want: map[string]any{"false": "a"}},

		// A key written empty is a null, and a quoted empty key is not.
		{src: "\"\": a\nnull: b\n", want: map[string]any{"": "a", "null": "b"}},
	})
}

// TestAnInfinityKeyTakesYAMLsSpelling covers the floats that are not finite.
//
// §10.2.1.4 gives ".inf" and ".nan" as the canonical forms, and they read back
// into YAML as the same value. Go's fmt gives "+Inf" and libfyaml gives
// "Infinity", which is JavaScript's spelling and follows no standard.
//
// codec.ToJSON never reaches them: parser.WithJSONCompatible refuses a document
// holding one, since JSON has no number for it either.
func TestAnInfinityKeyTakesYAMLsSpelling(t *testing.T) {
	for tc := range anInfinityKeyTakesYAMLsSpellingCases() {
		src, want := tc.src, tc.want
		t.Run(src, func(t *testing.T) {
			var decoded map[string]any
			require.NoError(t, codec.Unmarshal([]byte(src), &decoded))
			assert.Equal(t, map[string]any{want: "a"}, decoded)

			_, err := codec.ToJSON([]byte(src))
			assert.Error(t, err, "JSON has no number for it")
		})
	}
}

// anInfinityKeyTakesYAMLsSpellingCase holds a document with a non-finite float key and the name it decodes to.
type anInfinityKeyTakesYAMLsSpellingCase struct {
	src  string
	want string
}

func anInfinityKeyTakesYAMLsSpellingCases() iter.Seq[anInfinityKeyTakesYAMLsSpellingCase] {
	return slices.Values([]anInfinityKeyTakesYAMLsSpellingCase{
		{src: "-.inf: a\n", want: "-.inf"},
		{src: ".Inf: a\n", want: ".inf"},
		{src: ".NAN: a\n", want: ".nan"},
		{src: ".inf: a\n", want: ".inf"},
		{src: ".nan: a\n", want: ".nan"},
	})
}

// TestFixedATypedKeyKeepsItsOwnNamespace decodes two keys that resolve to different nodes and have one name,
// such as 1 and "1", into every kind of destination.
//
// YAML 1.2.2 section 3.2.1.1 makes two keys equal when they resolve to the same node, so these are two keys.
// A reader that names a key by the canonical form of its type gives both one name:
// 0x1f and "31" are both named "31", and an empty key and "null" are both named "null".
//
//   - A map[any]any, an any and a MapSlice hold both entries, under the values the keys resolve to.
//   - A map[string]any cannot hold both, and rejects the pair as a duplicate key.
//   - ToJSON rejects the pair with ErrNotJSON, because both keys write one member name
//     and RFC 8259 section 4 says the names of an object SHOULD be unique.
func TestFixedATypedKeyKeepsItsOwnNamespace(t *testing.T) {
	for tc := range fixedATypedKeyKeepsItsOwnNamespaceCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("a map[any]any keeps both, and is the only one that does", func(t *testing.T) {
				var got map[any]any
				require.NoError(t, codec.Unmarshal([]byte(tc.src), &got))
				assert.Len(t, got, 2)
				assert.Contains(t, got, tc.merged, "the quoted key stays a string")
			})

			t.Run("a typed string map refuses it as a duplicate", func(t *testing.T) {
				var got map[string]any
				err := codec.Unmarshal([]byte(tc.src), &got)
				require.ErrorIs(t, err, yamlerrors.ErrDuplicateKey)
				assert.Contains(t, err.Error(), `"`+tc.merged+`"`)
			})

			t.Run("an `any` keeps both, under the values they resolve to", func(t *testing.T) {
				var got any
				require.NoError(t, codec.Unmarshal([]byte(tc.src), &got))
				assert.Equal(t, map[any]any{tc.resolved: "x", tc.merged: "y"}, got)
			})

			t.Run("an ordered map keeps both entries, under the keys they resolve to", func(t *testing.T) {
				var got any
				require.NoError(t, codec.Unmarshal([]byte(tc.src), &got, codec.UseOrderedMap()))
				assert.Equal(t, mapSliceOf(
					item(tc.resolved, "x"),
					item(tc.merged, "y"),
				), got)
			})

			t.Run("ToJSON refuses it rather than writing the name twice", func(t *testing.T) {
				_, err := codec.ToJSON([]byte(tc.src))
				require.Error(t, err)
				assert.ErrorIs(t, err, yamlerrors.ErrNotJSON)
				assert.Contains(t, err.Error(), `two keys write the JSON member "`+tc.merged+`"`)
			})
		})
	}
}

// fixedATypedKeyKeepsItsOwnNamespaceCase holds two keys that name themselves alike, the name, and what the plain key resolves to.
type fixedATypedKeyKeepsItsOwnNamespaceCase struct {
	name string
	src  string
	// merged is the one name of the two keys, where a destination names a key by the canonical form of its type.
	merged string
	// resolved is the value the plain key resolves to.
	resolved any
}

func fixedATypedKeyKeepsItsOwnNamespaceCases() iter.Seq[fixedATypedKeyKeepsItsOwnNamespaceCase] {
	return slices.Values([]fixedATypedKeyKeepsItsOwnNamespaceCase{
		{name: "a boolean and a string", src: "true: x\n\"true\": y\n", merged: "true", resolved: true},
		{name: "a float and a string", src: "1.0: x\n\"1.0\": y\n", merged: "1.0", resolved: float64(1)},
		// 0x1f resolves to the integer 31, which is named "31".
		{name: "a hexadecimal integer and the decimal string", src: "0x1f: x\n\"31\": y\n", merged: "31", resolved: uint64(31)},
		{name: "a null and a string", src: "~: x\n\"null\": y\n", merged: "null", resolved: nil},
		// The empty key resolves to null, which is named "null".
		{name: "an empty key and the string \"null\"", src: ": x\n\"null\": y\n", merged: "null", resolved: nil},
		{name: "an integer and a string", src: "1: x\n\"1\": y\n", merged: "1", resolved: uint64(1)},
	})
}

// TestFixedAnAnchoredFloatKeyIsNamedByYAMLOnBothPaths checks that an anchor does not change the name of a float key:
// "&a .inf" is named ".inf" and "&a 1e3" is named "1000.0", on the walk and on the tree.
//
// Go's formatting would name them "+Inf" and "1000", and "1000" is the name of the integer key 1000.
// The parser must set ast.AnchorNode.Value before it passes the anchor to a walk, which reads the key's token from it.
func TestFixedAnAnchoredFloatKeyIsNamedByYAMLOnBothPaths(t *testing.T) {
	t.Run("an anchor leaves the name alone", func(t *testing.T) {
		for tc := range anchoredFloatKeyLeftAloneCases() {
			// A destination keyed by string names the key.
			var typed map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &typed), "%q", tc.src)
			assert.Equalf(t, map[string]any{tc.name: "c"}, typed, "the tree: %q", tc.src)

			// An `any` keeps what the key resolves to, so the mapping widens.
			var walked any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &walked), "%q", tc.src)
			assert.Equalf(t, map[any]any{tc.resolved: "c"}, walked, "the walk: %q", tc.src)
		}
	})

	t.Run("and a NaN key is held but cannot be looked up", func(t *testing.T) {
		// NaN is not equal to itself, so a Go map keyed by one never gives the
		// entry back. The value is there and a range reaches it.
		// go.yaml.in/yaml/v3 v3.0.5 builds the same map for the same document.
		var typed map[string]any
		require.NoError(t, codec.Unmarshal([]byte("&a .nan: c\n"), &typed))
		assert.Equal(t, map[string]any{".nan": "c"}, typed)

		var walked any
		require.NoError(t, codec.Unmarshal([]byte("&a .nan: c\n"), &walked))
		widened, ok := walked.(map[any]any)
		require.True(t, ok)
		require.Len(t, widened, 1)
		for key, value := range widened {
			assert.True(t, math.IsNaN(key.(float64)))
			assert.Equal(t, "c", value)
		}
	})

	t.Run("a string-keyed destination names every one of them the same way", func(t *testing.T) {
		for tc := range anchoredFloatKeyStringKeyedCases() {
			var typed map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &typed), "%q", tc.src)
			assert.Equalf(t, map[string]any{tc.name: "c"}, typed, "%q", tc.src)
		}
	})

	t.Run("and a string key leaves the mapping keyed by string", func(t *testing.T) {
		var walked any
		require.NoError(t, codec.Unmarshal([]byte("&a x: c\n"), &walked))
		assert.Equal(t, map[string]any{"x": "c"}, walked)
	})
}

// anchoredFloatKeyLeftAloneCase holds an anchored float key, its name, and the float it resolves to.
type anchoredFloatKeyLeftAloneCase struct {
	src, name string
	resolved  float64
}

func anchoredFloatKeyLeftAloneCases() iter.Seq[anchoredFloatKeyLeftAloneCase] {
	return slices.Values([]anchoredFloatKeyLeftAloneCase{
		{"&a .inf: c\n", ".inf", math.Inf(1)},
		{"&a 1e3: c\n", "1000.0", 1000},
		{"&a 1.0: c\n", "1.0", 1},
	})
}

// anchoredFloatKeyStringKeyedCase holds a document and the name a string-keyed map gives its key.
type anchoredFloatKeyStringKeyedCase struct {
	src, name string
}

func anchoredFloatKeyStringKeyedCases() iter.Seq[anchoredFloatKeyStringKeyedCase] {
	return slices.Values([]anchoredFloatKeyStringKeyedCase{
		{".inf: c\n", ".inf"},
		{".nan: c\n", ".nan"},
		{"&a 1: c\n", "1"},
		{"&a true: c\n", "true"},
		{"&a x: c\n", "x"},
	})
}

// TestToJSONNamesAFloatKeyTheSameBothWays checks that ToJSON gives one name to "? 1e3" and to "1e3: x".
//
// Section 3.2.1.1 makes two keys equal when they resolve to the same node,
// so a key takes the canonical form of its type, "1000.0" here.
// A value keeps the digits of the document, and the scalar under a "?" must not be written as one.
// libfyaml 1.0.0b1 and go.yaml.in/yaml/v3 v3.0.5 give both forms one name too.
//
// Only a float can show the difference: an integer, a null and a boolean have one text as a key and as a value.
func TestToJSONNamesAFloatKeyTheSameBothWays(t *testing.T) {
	t.Run("the float, in every spelling of the key", func(t *testing.T) {
		for _, src := range []string{
			"? 1e3\n: x\n", "{? 1e3\n: x}\n", "1e3: x\n", "? &a 1e3\n: x\n", "&a 1e3: x\n",
		} {
			out, err := codec.ToJSON([]byte(src))
			require.NoErrorf(t, err, "%q", src)
			assert.Equal(t, `{"1000.0":"x"}`, string(out), "%q", src)
		}
	})

	// An alias names its entry as the node it refers to would as a bare key, and the anchored value keeps its digits.
	t.Run("an alias to the float", func(t *testing.T) {
		for _, tc := range []struct{ src, want string }{
			{"a: &a 1e3\n*a : x\n", `{"a":1e3,"1000.0":"x"}`},
			{"a: &a 1.0e+00\n*a : x\n", `{"a":1.0e+00,"1.0":"x"}`},
		} {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.want, string(out), "%q", tc.src)
		}
	})

	t.Run("a float JSON spells the same way is unchanged", func(t *testing.T) {
		// The canonical name and the text of the document agree here.
		// A float64 would lose the last of the long digits.
		// A key keeps them, because token.KeyName reads the text.
		for tc := range toJSONNamesAFloatKeyUnchangedCases() {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.folds, string(out), "%q", tc.src)
		}
	})

	t.Run("the decoder agrees with both spellings", func(t *testing.T) {
		for _, src := range []string{"1e3: x\n", "? 1e3\n: x\n"} {
			var got map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equalf(t, map[string]any{"1000.0": "x"}, got, "%q", src)
		}
	})

	t.Run("and every other scalar kind is named the same both ways", func(t *testing.T) {
		for tc := range toJSONNamesEveryScalarKindCases() {
			for _, src := range []string{tc.long, tc.short} {
				out, err := codec.ToJSON([]byte(src))
				require.NoErrorf(t, err, "%q", src)
				assert.Equalf(t, tc.folds, string(out), "%q", src)
			}
		}
	})
}

// toJSONNamesAFloatKeyUnchangedCase holds a float key JSON spells the same way, and the JSON it converts to.
type toJSONNamesAFloatKeyUnchangedCase struct {
	src, folds string
}

func toJSONNamesAFloatKeyUnchangedCases() iter.Seq[toJSONNamesAFloatKeyUnchangedCase] {
	return slices.Values([]toJSONNamesAFloatKeyUnchangedCase{
		{src: "1.5: x\n", folds: `{"1.5":"x"}`},
		{src: "? 1.5\n: x\n", folds: `{"1.5":"x"}`},
		{
			src:   "? 0.000000000000000000000000000000000022811873366677198\n: x\n",
			folds: `{"2.2811873366677198e-35":"x"}`,
		},
	})
}

// toJSONNamesEveryScalarKindCase holds a key written under a "?" and bare, and the JSON both convert to.
type toJSONNamesEveryScalarKindCase struct {
	long, short, folds string
}

func toJSONNamesEveryScalarKindCases() iter.Seq[toJSONNamesEveryScalarKindCase] {
	return slices.Values([]toJSONNamesEveryScalarKindCase{
		{long: "? 007\n: x\n", short: "007: x\n", folds: `{"7":"x"}`},
		{long: "? 0x1f\n: x\n", short: "0x1f: x\n", folds: `{"31":"x"}`},
		{long: "? ~\n: x\n", short: "~: x\n", folds: `{"null":"x"}`},
		{long: "? true\n: x\n", short: "true: x\n", folds: `{"true":"x"}`},
	})
}

// TestToJSONWritesATimestampAsTheInstantItNames checks that ToJSON and the value converter write a "!!timestamp"
// as its instant in RFC 3339, and a "!!binary" as its base64 text.
//
// Two forms of one instant convert to one JSON text.
// go.yaml.in/yaml/v3 v3.0.5 writes the normalized instant too, and libfyaml 1.0.0b1 writes the text of the document.
func TestToJSONWritesATimestampAsTheInstantItNames(t *testing.T) {
	t.Run("every spelling converts to the instant", func(t *testing.T) {
		for tc := range toJSONTimestampSpellingCases() {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.writes, string(out), "%q", tc.src)

			var v any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &v, codec.UseOrderedMap()), "%q", tc.src)
			through, err := codec.Marshal(v, codec.JSON())
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, strings.ReplaceAll(tc.writes, `":"`, `": "`)+"\n", string(through),
				"%q: the value converter agrees", tc.src)
		}
	})

	t.Run("a binary value is the base64 text on both paths", func(t *testing.T) {
		const src = "a: !!binary aGVsbG8=\n"

		// JSON has no binary type and a JSON string is UTF-8, so the encoded
		// text travels -- the same thing encoding/json writes for a []byte.
		out, err := codec.ToJSON([]byte(src))
		require.NoError(t, err)
		assert.Equal(t, `{"a":"aGVsbG8="}`, string(out))

		// The decoder reads a codec.Base64, which holds the same text.
		var v any
		require.NoError(t, codec.Unmarshal([]byte(src), &v, codec.UseOrderedMap()))
		through, err := codec.Marshal(v, codec.JSON())
		require.NoError(t, err)
		assert.Equal(t, `{"a": "aGVsbG8="}`+"\n", string(through))
	})

	t.Run("a binary written over lines is canonical in JSON", func(t *testing.T) {
		// RFC 2045 lets the encoded stream carry line breaks; JSON takes the
		// canonical spelling, which is the same characters without them.
		out, err := codec.ToJSON([]byte("a: !!binary |\n  aGVs\n  bG8=\n"))
		require.NoError(t, err)
		assert.Equal(t, `{"a":"aGVsbG8="}`, string(out))

		empty, err := codec.ToJSON([]byte("a: !!binary\n"))
		require.NoError(t, err)
		assert.Equal(t, `{"a":""}`, string(empty))
	})

	t.Run("as a key a timestamp and a binary both agree now, which closes defect 30", func(t *testing.T) {
		// A MapItem.Key holds the value the key resolves to:
		// a time.Time, which the encoder writes in RFC 3339, or a codec.Base64, which it writes as its text.
		for tc := range toJSONTimestampKeyCases() {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.folds, string(out), "%q", tc.src)

			var v any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &v, codec.UseOrderedMap()), "%q", tc.src)
			through, err := codec.Marshal(v, codec.JSON())
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.values+"\n", string(through), "%q", tc.src)
		}
	})
}

// toJSONTimestampSpellingCase holds a spelling of a timestamp and the JSON it converts to.
type toJSONTimestampSpellingCase struct {
	src, writes string
}

func toJSONTimestampSpellingCases() iter.Seq[toJSONTimestampSpellingCase] {
	return slices.Values([]toJSONTimestampSpellingCase{
		{src: "a: !!timestamp 2001-12-14\n", writes: `{"a":"2001-12-14T00:00:00Z"}`},
		{src: "a: !!timestamp 2001-12-14t21:59:43.1Z\n", writes: `{"a":"2001-12-14T21:59:43.1Z"}`},
		{src: "a: !!timestamp 2001-12-14T21:59:43.1Z\n", writes: `{"a":"2001-12-14T21:59:43.1Z"}`},
		{src: "a: !!timestamp 2001-12-14 21:59:43.1\n", writes: `{"a":"2001-12-14T21:59:43.1Z"}`},
	})
}

// toJSONTimestampKeyCase holds a tagged key, the JSON ToJSON writes, and the JSON the value converter writes.
type toJSONTimestampKeyCase struct {
	src, folds, values string
}

func toJSONTimestampKeyCases() iter.Seq[toJSONTimestampKeyCase] {
	return slices.Values([]toJSONTimestampKeyCase{
		{
			src:    "!!timestamp 2001-12-14: x\n",
			folds:  `{"2001-12-14T00:00:00Z":"x"}`,
			values: `{"2001-12-14T00:00:00Z": "x"}`,
		},
		{
			src:    "!!binary aGVsbG8=: x\n",
			folds:  `{"aGVsbG8=":"x"}`,
			values: `{"aGVsbG8=": "x"}`,
		},
	})
}

// TestFixedATaggedNegativeZeroKeyIsNamedZero names "!!float -0.0" "0.0" in the JSON, as "-0.0" is named.
//
// Zero's canonical form has no sign (section 10.2.1.4), and the duplicate check names both "0.0" too.
func TestFixedATaggedNegativeZeroKeyIsNamedZero(t *testing.T) {
	for _, src := range []string{
		"!!float -0.0: a\n",
		"{!!float -0.0: a}\n",
		"&k !!float -0.0: a\n",
		"!!float -0: a\n",
		"-0.0: a\n",
	} {
		out, err := codec.ToJSON([]byte(src))
		require.NoErrorf(t, err, "%q", src)
		assert.JSONEqf(t, `{"0.0":"a"}`, string(out), "%q", src)
	}
}

// TestFixedAnAliasedMergeAppliesTheMergesOfWhatItMerges writes an alias to a mapping whose "<<" names a mapping that
// merges in turn, and compares the JSON with what the decoder reads.
//
// ToJSON writes the target of the alias from the tree.
// It must merge the second mapping's own "<<", and not write it as a member named "<<".
func TestFixedAnAliasedMergeAppliesTheMergesOfWhatItMerges(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{
			"a: &a {!!merge <<: {x: 1}, y: 2}\nc: &c {!!merge <<: *a}\nd: *c\n",
			`{"a":{"y":2,"x":1},"c":{"y":2,"x":1},"d":{"y":2,"x":1}}`,
		},
		{
			"m: &m {x: 1}\na: &a {!!merge <<: *m, x: 3}\nc: &c {!!merge <<: *a, z: 4}\nd: *c\n",
			`{"m":{"x":1},"a":{"x":3},"c":{"z":4,"x":3},"d":{"z":4,"x":3}}`,
		},
		{
			"a: &a {!!merge <<: [{x: 1}, {w: 0}], y: 2}\nc: &c {!!merge <<: *a}\nd: *c\n",
			`{"a":{"y":2,"x":1,"w":0},"c":{"y":2,"x":1,"w":0},"d":{"y":2,"x":1,"w":0}}`,
		},
	} {
		out, err := codec.ToJSON([]byte(tc.src))
		require.NoErrorf(t, err, "%q", tc.src)
		assert.JSONEqf(t, tc.want, string(out), "%q", tc.src)
	}
}

// TestFixedAnInPlaceMergeAppliesTheMergesOfWhatItMerges writes a "<<" whose mapping, written in place, has a "<<" of
// its own, and compares the JSON with what the decoder reads.
//
// The converter collects the tokens of an in-place source in a buffer.
// The inner source needs its own, so that the outer one keeps the tokens it has before the inner "<<".
func TestFixedAnInPlaceMergeAppliesTheMergesOfWhatItMerges(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"!!merge <<: {!!merge <<: {x: 1}, y: 2}\nz: 3\n", `{"z":3,"y":2,"x":1}`},
		{"- !!merge <<: {!!merge <<: {x: 1}, y: 2}\n  z: 3\n", `[{"z":3,"y":2,"x":1}]`},
		{"a: {!!merge <<: {!!merge <<: {x: 1}, y: 2}, z: 3}\n", `{"a":{"z":3,"y":2,"x":1}}`},
		{"!!merge <<:\n  !!merge <<:\n    x: 1\n  y: 2\nz: 3\n", `{"z":3,"y":2,"x":1}`},
		{"!!merge <<: {!!merge <<: {!!merge <<: {w: 0}, x: 1}, y: 2}\nz: 3\n", `{"z":3,"y":2,"x":1,"w":0}`},
		{"!!merge <<: {!!merge <<: {x: 1, y: 1}, y: 2, z: 2}\nz: 3\n", `{"z":3,"y":2,"x":1}`},
		{"!!merge <<: {!!merge <<: [{x: 1}, {x: 2, w: 2}], y: 2}\nz: 3\n", `{"z":3,"y":2,"x":1,"w":2}`},
		{"m: &m {x: 1}\nd:\n  !!merge <<: {!!merge <<: *m, y: 2}\n  z: 3\n", `{"m":{"x":1},"d":{"z":3,"y":2,"x":1}}`},
		{"!!merge <<: [{!!merge <<: {x: 1}, y: 2}, {w: 0}]\nz: 3\n", `{"z":3,"y":2,"x":1,"w":0}`},
		{"!!merge <<: {a: {!!merge <<: {x: 1}}, y: 2}\nz: 3\n", `{"z":3,"a":{"x":1},"y":2}`},
	} {
		out, err := codec.ToJSON([]byte(tc.src))
		require.NoErrorf(t, err, "%q", tc.src)
		require.Truef(t, json.Valid(out), "%q gave %s", tc.src, out)
		assert.JSONEqf(t, tc.want, string(out), "%q", tc.src)

		var decoded any
		require.NoError(t, codec.Unmarshal([]byte(tc.src), &decoded))
		fromDecoder, err := json.Marshal(decoded)
		require.NoError(t, err)
		assert.JSONEqf(t, string(fromDecoder), string(out), "%q: the decoder reads otherwise", tc.src)
	}
}
