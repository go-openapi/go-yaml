// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

func TestDecoder_ScientificNotation(t *testing.T) {
	for test := range decoderScientificNotationCases() {
		t.Run(test.source, func(t *testing.T) {
			buf := bytes.NewBufferString(test.source)
			dec := codec.NewDecoder(buf)
			typ := reflect.ValueOf(test.value).Type()
			value := reflect.New(typ)
			if err := dec.Decode(value.Interface()); err != nil {
				if errors.Is(err, io.EOF) {
					return
				}
				require.NoError(t, err)
			}
			actual := fmt.Sprintf("%+v", value.Elem().Interface())
			expect := fmt.Sprintf("%+v", test.value)
			require.Equal(t, expect, actual)
		})
	}
}

// decoderScientificNotationCase holds a number in scientific notation and the value it decodes to.
type decoderScientificNotationCase struct {
	source string
	value  any
}

func decoderScientificNotationCases() iter.Seq[decoderScientificNotationCase] {
	return slices.Values([]decoderScientificNotationCase{
		{
			"v: 1e3",
			map[string]uint{"v": 1000},
		},
		{
			"v: 1e3",
			map[string]int{"v": 1000},
		},
		{
			"v: 1e3",
			map[string]float32{"v": 1000},
		},
		{
			"v: 1.0e3",
			map[string]float64{"v": 1000},
		},
		{
			"v: 1e-3",
			map[string]float64{"v": 0.001},
		},
		{
			"v: 1.0e-3",
			map[string]float64{"v": 0.001},
		},
		{
			"v: 1.0e+3",
			map[string]float64{"v": 1000},
		},
		{
			"v: 1.0e+3",
			map[string]float64{"v": 1000},
		},
	})
}

func decoded(t *testing.T, src string) any {
	t.Helper()

	var v any
	require.NoError(t, codec.NewDecoder(bytes.NewReader([]byte(src))).Decode(&v), "%q", src)

	return v.(map[string]any)["a"]
}

// TestFixedANumberPastBigFloatIsAnInfinity checks a float whose decimal exponent is past +1000.
// The decoder reads it as an infinity of its sign.
// See token.FloatPastRange.
//
// A big.Float keeps its exponent in an int32, so it cannot hold a number past 1e2147483647.
func TestFixedANumberPastBigFloatIsAnInfinity(t *testing.T) {
	for tc := range fixedANumberPastBigFloatIsAnInfinityCases() {
		assert.Equal(t, tc.want, decoded(t, tc.src), "%q", tc.src)
	}
}

// fixedANumberPastBigFloatIsAnInfinityCase holds a document and the infinity its number decodes to.
type fixedANumberPastBigFloatIsAnInfinityCase struct {
	src  string
	want float64
}

func fixedANumberPastBigFloatIsAnInfinityCases() iter.Seq[fixedANumberPastBigFloatIsAnInfinityCase] {
	return slices.Values([]fixedANumberPastBigFloatIsAnInfinityCase{
		{src: "a: -3.96068E4059375226\n", want: math.Inf(-1)},
		{src: "a: -36.74E69647216797\n", want: math.Inf(-1)},
		{src: "a: 1e2147483647\n", want: math.Inf(1)},
	})
}

// TestAWideNumberBelowThatBoundIsKept holds the numbers inside the ±1000 bound,
// which keep the width they need.
func TestAWideNumberBelowThatBoundIsKept(t *testing.T) {
	for tc := range aWideNumberBelowThatBoundIsKeptCases() {
		assert.Equal(t, tc.want, typeName(decoded(t, tc.src)), "%q", tc.src)
	}
}

// aWideNumberBelowThatBoundIsKeptCase holds a document and the Go type its number decodes to.
type aWideNumberBelowThatBoundIsKeptCase struct {
	src, want string
}

func aWideNumberBelowThatBoundIsKeptCases() iter.Seq[aWideNumberBelowThatBoundIsKeptCase] {
	return slices.Values([]aWideNumberBelowThatBoundIsKeptCase{
		{src: "a: 1e308\n", want: "float64"},
		{src: "a: 1e309\n", want: "*big.Float"},
		{src: "a: 1E400\n", want: "*big.Float"},
		{src: "a: 1e-400\n", want: "*big.Float"},
		{src: "a: 123456789012345678901234567890\n", want: "*big.Int"},
	})
}

// TestToJSONKeepsTheNumberWhateverItsWidth checks that ToJSON writes the digits of the document.
// JSON sets no bound on the magnitude of a number.
func TestToJSONKeepsTheNumberWhateverItsWidth(t *testing.T) {
	for tc := range toJSONKeepsTheNumberWhateverItsWidthCases() {
		out, err := codec.ToJSON([]byte(tc.src))
		require.NoError(t, err, "%q", tc.src)
		assert.Equal(t, tc.want, string(out),
			"ToJSON writes what the document said; JSON bounds no number's magnitude")
	}
}

// toJSONKeepsTheNumberWhateverItsWidthCase holds a document and the JSON ToJSON writes for it.
type toJSONKeepsTheNumberWhateverItsWidthCase struct {
	src, want string
}

func toJSONKeepsTheNumberWhateverItsWidthCases() iter.Seq[toJSONKeepsTheNumberWhateverItsWidthCase] {
	return slices.Values([]toJSONKeepsTheNumberWhateverItsWidthCase{
		{src: "a: 1e2147483647\n", want: `{"a":1e2147483647}`},
		{src: "a: -3.96068E4059375226\n", want: `{"a":-3.96068E4059375226}`},
		{src: "a: 1E400\n", want: `{"a":1E400}`},
	})
}

func typeName(v any) string {
	switch v.(type) {
	case float64:
		return "float64"
	case *big.Float:
		return "*big.Float"
	case *big.Int:
		return "*big.Int"
	default:
		return "other"
	}
}

// TestFixedAnIntTagOnAWideIntegerKeepsItsDigits checks that ToJSON writes an integer wider than a machine word
// with all its digits under "!!int", as it does without the tag.
func TestFixedAnIntTagOnAWideIntegerKeepsItsDigits(t *testing.T) {
	for tc := range fixedAnIntTagOnAWideIntegerKeepsItsDigitsCases() {
		out, err := codec.ToJSON([]byte(tc.src))
		require.NoErrorf(t, err, "%q", tc.src)
		assert.Equal(t, tc.want, string(out), "%q", tc.src)
	}

	t.Run("the decoder reads it as a big.Int either way", func(t *testing.T) {
		for _, src := range []string{"!!int 123456789012345678901\n", "123456789012345678901\n"} {
			var v any
			require.NoError(t, codec.NewDecoder(bytes.NewReader([]byte(src))).Decode(&v))
			assert.IsType(t, new(big.Int), v, "%q", src)
		}
	})
}

// fixedAnIntTagOnAWideIntegerKeepsItsDigitsCase holds an integer document and the JSON ToJSON writes for it.
type fixedAnIntTagOnAWideIntegerKeepsItsDigitsCase struct {
	src, want string
}

func fixedAnIntTagOnAWideIntegerKeepsItsDigitsCases() iter.Seq[fixedAnIntTagOnAWideIntegerKeepsItsDigitsCase] {
	return slices.Values([]fixedAnIntTagOnAWideIntegerKeepsItsDigitsCase{
		{src: "!!int 123456789012345678901\n", want: "123456789012345678901"},
		{src: "!!int -123456789012345678901\n", want: "-123456789012345678901"},
		{src: "!!int 18446744073709551616\n", want: "18446744073709551616"},
		{src: "123456789012345678901\n", want: "123456789012345678901"},
		{src: "-123456789012345678901\n", want: "-123456789012345678901"},
		{src: "!!int -5\n", want: "-5"},
		{src: "!!int 0x1f\n", want: "31"},
	})
}

// TestBigNumberReachesTheDecoder checks a number that no native type can hold.
//
// YAML 1.2 sets no bound on an integer ("arbitrary sized finite mathematical integers"),
// and none on a float beyond the implementation's.
// So the parser reads the number exactly, and the destination decides:
// an any holds a *big.Int, an int64 overflows with an error,
// a float64 takes the nearest value and a string keeps the digits.
func TestBigNumberReachesTheDecoder(t *testing.T) {
	const (
		pastUint64 = "18446744073709551616" // 2^64
		pastInt64  = "-9223372036854775809" // one below the smallest int64
	)

	t.Run("into any, the number arrives whole", func(t *testing.T) {
		var m map[string]any
		require.NoError(t, codec.Unmarshal([]byte("v: !!int "+pastUint64+"\n"), &m))

		n, ok := m["v"].(*big.Int)
		require.Truef(t, ok, "decoded as %T, want *big.Int", m["v"])
		assert.Equal(t, pastUint64, n.String())
	})

	t.Run("into a native integer, it overflows and says so", func(t *testing.T) {
		var m map[string]int64
		err := codec.Unmarshal([]byte("v: !!int "+pastUint64+"\n"), &m)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "overflow")
		assert.Contains(t, err.Error(), pastUint64)
	})

	t.Run("below the smallest int64", func(t *testing.T) {
		var m map[string]any
		require.NoError(t, codec.Unmarshal([]byte("v: !!int "+pastInt64+"\n"), &m))

		n, ok := m["v"].(*big.Int)
		require.Truef(t, ok, "decoded as %T, want *big.Int", m["v"])
		assert.Equal(t, pastInt64, n.String())
	})

	t.Run("into a float, it takes the nearest one", func(t *testing.T) {
		var m map[string]float64
		require.NoError(t, codec.Unmarshal([]byte("v: !!int "+pastUint64+"\n"), &m))
		assert.Equal(t, math.Pow(2, 64), m["v"])
	})

	t.Run("into a string, it keeps its digits", func(t *testing.T) {
		var m map[string]string
		require.NoError(t, codec.Unmarshal([]byte("v: !!int "+pastUint64+"\n"), &m))
		assert.Equal(t, pastUint64, m["v"])
	})
}

// TestAWideNumberIsRefusedAndAnInfinityIsNot checks that a float64 accepts an infinity the document writes,
// and rejects a number too wide for it.
//
// ".inf" resolves to an ast.InfinityNode, which holds a float64.
// "1e400" resolves to a *big.Float, and converting it to a float64 would give +Inf and lose the number.
func TestAWideNumberIsRefusedAndAnInfinityIsNot(t *testing.T) {
	t.Run("an infinity the document named", func(t *testing.T) {
		for _, src := range []string{"a: .inf\n", "a: .Inf\n", "a: -.inf\n", "a: !!float .inf\n"} {
			var into struct{ A float64 }
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &into), "%q", src)
			assert.Truef(t, math.IsInf(into.A, 0), "%q read as %v", src, into.A)
		}
	})

	t.Run("a number no float64 holds", func(t *testing.T) {
		for _, src := range []string{"a: 1e400\n", "a: -1e400\n", "a: 1e-400\n"} {
			var f64 struct{ A float64 }
			assert.Errorf(t, codec.Unmarshal([]byte(src), &f64), "%q read as %v", src, f64.A)

			var f32 struct{ A float32 }
			assert.Errorf(t, codec.Unmarshal([]byte(src), &f32), "%q read as %v", src, f32.A)

			// A *big.Float holds the number.
			var wide struct{ A *big.Float }
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &wide), "%q", src)
			assert.Falsef(t, wide.A.IsInf(), "%q read as %v", src, wide.A)
		}
	})

	t.Run("a number a float64 only rounds", func(t *testing.T) {
		var into struct{ A float64 }
		require.NoError(t, codec.Unmarshal([]byte("a: 123456789012345678901234567890\n"), &into))
		assert.InEpsilon(t, 1.2345678901234568e+29, into.A, 1e-15)
	})

	t.Run("a wide integer whole", func(t *testing.T) {
		var into struct{ A *big.Int }
		require.NoError(t, codec.Unmarshal([]byte("a: 123456789012345678901234567890\n"), &into))
		assert.Equal(t, "123456789012345678901234567890", into.A.String())
	})
}

// TestFixedAFloatUnderAnIntegerTagIsRefused checks that the decoder and ToJSON reject a float under "!!int".
//
// tag:yaml.org,2002:int names the whole numbers.
// Truncating "1.9" to 1 would lose the fraction, and an infinity or a NaN has no integer to truncate to:
// the Go specification leaves the result of int(v) to the implementation there.
func TestFixedAFloatUnderAnIntegerTagIsRefused(t *testing.T) {
	for tc := range fixedAFloatUnderAnIntegerTagIsRefusedCases() {
		var v any
		err := codec.NewDecoder(strings.NewReader(tc.src)).Decode(&v)
		require.Errorf(t, err, "%q should be refused", tc.src)
		assert.Containsf(t, err.Error(), tc.says, "%q", tc.src)
	}

	t.Run("and a whole number under the tag still reads, in any base", func(t *testing.T) {
		for tc := range wholeNumberUnderAnIntTagCases() {
			var v map[string]any
			require.NoErrorf(t, codec.NewDecoder(strings.NewReader(tc.src)).Decode(&v), "%q", tc.src)
			assert.Equalf(t, tc.want, v["k"], "%q", tc.src)
		}
	})

	t.Run("and a tagged and an untagged integer are one key", func(t *testing.T) {
		// Both must decode to one Go type.
		// An int(1) and a uint64(1) are two keys of a Go map, and the own key would not override the merged one.
		for _, pair := range [][2]string{{"1", "!!int 1"}, {"!!int 1", "1"}, {"-1", "!!int -1"}} {
			src := "%YAML 1.1\n---\na: &m\n  ? " + pair[0] + "\n  : merged\n" +
				"b:\n  <<: *m\n  ? " + pair[1] + "\n  : own\n"

			var v map[string]any
			require.NoErrorf(t, codec.NewDecoder(strings.NewReader(src)).Decode(&v), "%q", src)
			b, isMap := v["b"].(map[any]any)
			require.Truef(t, isMap, "%q: b is %T", src, v["b"])
			assert.Lenf(t, b, 1, "%q", src)
			for _, value := range b {
				assert.Equalf(t, "own", value, "%q", src)
			}
		}
	})

	t.Run("and WithLaxTags reads the text instead", func(t *testing.T) {
		for tc := range laxIntTagReadsTheTextCases() {
			f, err := parser.ParseBytes([]byte(tc.src), parser.WithLaxTags())
			require.NoErrorf(t, err, "%q", tc.src)

			var v map[string]any
			require.NoErrorf(t,
				codec.NewDecoder(bytes.NewReader(nil)).DecodeFromNode(f.Docs[0].Body, &v), "%q", tc.src)
			assert.Equalf(t, tc.want, v["k"], "%q", tc.src)
		}
	})

	// ToJSON rejects the same documents, and parser.WithLaxTags relaxes both readers.
	t.Run("and the JSON converter refuses them too", func(t *testing.T) {
		for _, src := range []string{"k: !!int 1.9\n", "k: !!int 1e3\n", "k: !!int 1e400\n"} {
			_, err := codec.ToJSON([]byte(src))
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), "as !!int", "%q", src)

			got, laxErr := codec.ToJSON([]byte(src), parser.WithLaxTags())
			require.NoErrorf(t, laxErr, "%q under WithLaxTags", src)
			assert.Containsf(t, string(got), `"k":"`, "%q reads the text under WithLaxTags", src)
		}
	})
}

// fixedAFloatUnderAnIntegerTagIsRefusedCase holds a float under !!int and the text its error contains.
type fixedAFloatUnderAnIntegerTagIsRefusedCase struct {
	src, says string
}

func fixedAFloatUnderAnIntegerTagIsRefusedCases() iter.Seq[fixedAFloatUnderAnIntegerTagIsRefusedCase] {
	return slices.Values([]fixedAFloatUnderAnIntegerTagIsRefusedCase{
		{src: "k: !!int 1.9\n", says: `cannot read "1.9" as !!int`},
		{src: "k: !!int -1.9\n", says: `cannot read "-1.9" as !!int`},
		{src: "k: !!int 1e3\n", says: `cannot read "1e3" as !!int`},
		{src: "k: !!int 1e400\n", says: `cannot read "1e400" as !!int`},
		{src: "k: !!int .inf\n", says: `cannot read ".inf" as !!int`},
		{src: "k: !!int -.inf\n", says: `cannot read "-.inf" as !!int`},
		{src: "k: !!int .nan\n", says: `cannot read ".nan" as !!int`},
		{src: "!!int .inf: v\n", says: `cannot read ".inf" as !!int`},
		{src: "!!int 1.9: v\n", says: `cannot read "1.9" as !!int`},
	})
}

// wholeNumberUnderAnIntTagCase holds a whole number under !!int and the value it decodes to.
type wholeNumberUnderAnIntTagCase struct {
	src  string
	want any
}

func wholeNumberUnderAnIntTagCases() iter.Seq[wholeNumberUnderAnIntTagCase] {
	return slices.Values([]wholeNumberUnderAnIntTagCase{
		// The Go type the untagged number decodes to.
		{src: "k: !!int 16\n", want: uint64(16)},
		{src: "k: !!int 0x10\n", want: uint64(16)},
		{src: "k: !!int 0o17\n", want: uint64(15)},
		{src: "k: !!int -5\n", want: int64(-5)},
	})
}

// laxIntTagReadsTheTextCase holds a float under !!int and the text WithLaxTags reads it as.
type laxIntTagReadsTheTextCase struct {
	src, want string
}

func laxIntTagReadsTheTextCases() iter.Seq[laxIntTagReadsTheTextCase] {
	return slices.Values([]laxIntTagReadsTheTextCase{
		{src: "k: !!int 1.9\n", want: "1.9"},
		{src: "k: !!int .inf\n", want: ".inf"},
		{src: "k: !!int .nan\n", want: ".nan"},
		{src: "k: !!int 1e400\n", want: "1e400"},
	})
}

// TestTheTwoReadersAgreeOnATaggedNumber checks that ToJSON writes the number the decoder reads from a tagged scalar,
// for each form of a YAML 1.1 number.
//
// The version of the document sets the base of the digits:
// under %YAML 1.1, "!!int 0b101" is 5, "!!int 190:20:30" is 685230 and "!!int 017" is 15.
func TestTheTwoReadersAgreeOnATaggedNumber(t *testing.T) {
	const under11 = "%YAML 1.1\n---\n"

	for tc := range theTwoReadersAgreeOnATaggedNumberCases() {
		src := under11 + tc.body + "\n"

		var v map[string]any
		require.NoErrorf(t, codec.NewDecoder(strings.NewReader(src)).Decode(&v), "%q", src)
		assert.Equalf(t, tc.value, fmt.Sprintf("%v", v["k"]), "decoded %q", tc.body)

		got, err := codec.ToJSON([]byte(src))
		require.NoErrorf(t, err, "%q", src)
		assert.Equalf(t, `{"k":`+tc.json+"}", strings.TrimSpace(string(got)), "ToJSON %q", tc.body)
	}

	// ToJSON writes the digits of the document, so a number no float64 holds keeps its magnitude.
	t.Run("and a number past float64 keeps its magnitude", func(t *testing.T) {
		got, err := codec.ToJSON([]byte("k: !!float 1e400\n"))
		require.NoError(t, err)
		assert.Equal(t, `{"k":1e400}`, strings.TrimSpace(string(got)))
	})
}

// theTwoReadersAgreeOnATaggedNumberCase holds a tagged number under 1.1, the value it decodes to and the JSON ToJSON writes.
type theTwoReadersAgreeOnATaggedNumberCase struct {
	body        string
	value, json string
}

func theTwoReadersAgreeOnATaggedNumberCases() iter.Seq[theTwoReadersAgreeOnATaggedNumberCase] {
	return slices.Values([]theTwoReadersAgreeOnATaggedNumberCase{
		{body: "k: !!int 017", value: "15", json: "15"},
		{body: "k: !!int 0b101", value: "5", json: "5"},
		{body: "k: !!int 1_000", value: "1000", json: "1000"},
		{body: "k: !!int 190:20:30", value: "685230", json: "685230"},
		{body: "k: !!float 190:20:30.5", value: "685230.5", json: "685230.5"},
		{body: "k: !!float 1_0.5", value: "10.5", json: "10.5"},
		{body: "k: !!float 017", value: "15", json: "15.0"},
	})
}

// TestQuotingAScalarDoesNotChangeWhatItsTagMakesOfIt checks that `!!int "017"` and `!!int 017` read alike.
//
// YAML 1.2.2 section 3.3.2 gives a non-specific tag,
// "!" for a non-plain scalar and "?" for any other node, only to a node that has no explicit tag.
// So the two are one node: the same tag over the same content.
//
// The scanner types a plain scalar and not a quoted one, so a reader that relied on that type would tell them apart.
func TestQuotingAScalarDoesNotChangeWhatItsTagMakesOfIt(t *testing.T) {
	texts := []string{
		"0x10", "0o17", "017", "09", "0b101", "1_000", "190:20:30", "0X10", "-0x10",
		"1", "1.9", "1e3", "1.0e3", "1.0e+3", "1e400", "1_0.5", "0x1p-2", ".inf", ".nan", "-0",
	}

	for _, prefix := range []string{"", "%YAML 1.1\n---\n"} {
		for _, tag := range []string{"!!int", "!!float"} {
			for _, text := range texts {
				plain := prefix + "k: " + tag + " " + text + "\n"
				quoted := prefix + "k: " + tag + ` "` + text + "\"\n"

				var got, want any
				plainErr := codec.NewDecoder(strings.NewReader(plain)).Decode(&want)
				quotedErr := codec.NewDecoder(strings.NewReader(quoted)).Decode(&got)

				require.Equalf(t, plainErr == nil, quotedErr == nil,
					"%q and its quoted spelling must both read or both be refused", plain)
				if plainErr != nil {
					continue
				}
				assert.Equalf(t, fmt.Sprintf("%v", want), fmt.Sprintf("%v", got),
					"quoting %q under %q changed what the tag made of it", text, tag)
			}
		}
	}
}

// TestAnInfinityUnderAFloatTagKeepsItsValue checks the infinities and NaN under "!!float".
//
// token.ParseFloat returns false for InfinityType and NanType, so they need a branch of their own.
func TestAnInfinityUnderAFloatTagKeepsItsValue(t *testing.T) {
	for tc := range anInfinityUnderAFloatTagKeepsItsValueCases() {
		var v map[string]any
		require.NoErrorf(t, codec.NewDecoder(strings.NewReader(tc.src)).Decode(&v), "%q", tc.src)

		f, ok := v["k"].(float64)
		require.Truef(t, ok, "%q should read as a float64, got %T", tc.src, v["k"])
		assert.Truef(t, tc.want(f), "%q read as %v", tc.src, f)
	}
}

// anInfinityUnderAFloatTagKeepsItsValueCase holds an infinity or NaN under !!float and a check on the float it decodes to.
type anInfinityUnderAFloatTagKeepsItsValueCase struct {
	src  string
	want func(float64) bool
}

func anInfinityUnderAFloatTagKeepsItsValueCases() iter.Seq[anInfinityUnderAFloatTagKeepsItsValueCase] {
	return slices.Values([]anInfinityUnderAFloatTagKeepsItsValueCase{
		{src: "k: !!float .inf\n", want: func(f float64) bool { return math.IsInf(f, 1) }},
		{src: "k: !!float .Inf\n", want: func(f float64) bool { return math.IsInf(f, 1) }},
		{src: "k: !!float -.inf\n", want: func(f float64) bool { return math.IsInf(f, -1) }},
		{src: `k: !!float ".inf"` + "\n", want: func(f float64) bool { return math.IsInf(f, 1) }},
		{src: "k: !!float .nan\n", want: math.IsNaN},
		{src: `k: !!float ".nan"` + "\n", want: math.IsNaN},
	})
}

type (
	ratio   float64
	ratio32 float32
)

// TestAStringFillsANamedFloatType checks that a quoted "1e3" fills a float field through strconv.ParseFloat,
// where the field has a named float type.
//
// The value must be converted to the named type: reflect.Set panics on a plain float64.
func TestAStringFillsANamedFloatType(t *testing.T) {
	for _, src := range []string{`v: "1e3"`, `v: !!str 1e3`} {
		t.Run(src, func(t *testing.T) {
			var named struct{ V ratio }
			require.NoError(t, codec.Unmarshal([]byte(src), &named))
			assert.Equal(t, ratio(1000), named.V)

			var named32 struct{ V ratio32 }
			require.NoError(t, codec.Unmarshal([]byte(src), &named32))
			assert.Equal(t, ratio32(1000), named32.V)

			var plain struct{ V float64 }
			require.NoError(t, codec.Unmarshal([]byte(src), &plain))
			assert.InDelta(t, 1000.0, plain.V, 0)
		})
	}

	// A string ParseFloat does not read is still a type mismatch.
	var named struct{ V ratio }
	require.Error(t, codec.Unmarshal([]byte(`v: "abc"`), &named))
}

// TestASignedInfinityResolves checks that "+.inf", "+.Inf" and "+.INF" resolve to +Inf under the 1.2 core schema.
//
// The float production is `[-+]?(\.inf|\.Inf|\.INF)`.
// go.yaml.in/yaml/v3 v3.0.5 and libfyaml 1.0.0b1 both read +.inf and +.INF as an infinity.
// A NaN takes no sign: 1.2 writes it `\.nan | \.NaN | \.NAN`, so "+.nan" is a string in all three.
func TestASignedInfinityResolves(t *testing.T) {
	t.Run("into an any", func(t *testing.T) {
		for tc := range aSignedInfinityResolvesCases() {
			var got map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, tc.want, got["a"], "%q", tc.src)
		}
	})

	t.Run("into a float64", func(t *testing.T) {
		var into struct {
			A float64 `yaml:"a"`
		}
		require.NoError(t, codec.Unmarshal([]byte("a: +.inf\n"), &into))
		assert.Equal(t, math.Inf(1), into.A)
	})

	t.Run("ToJSON refuses it, as it refuses the unsigned spelling", func(t *testing.T) {
		for _, src := range []string{"a: +.inf\n", "a: .inf\n", "a: +.INF\n"} {
			_, err := codec.ToJSON([]byte(src))
			require.Errorf(t, err, "%q", src)
			assert.ErrorIsf(t, err, yamlerrors.ErrNotJSON, "%q", src)
		}
	})

	t.Run("and it is the same key as the unsigned spelling", func(t *testing.T) {
		// 3.2.1.1 keys on the resolved node, and both spell +Inf.
		var got any
		err := codec.Unmarshal([]byte("+.inf: a\n.inf: b\n"), &got)
		require.Error(t, err)
		assert.ErrorIs(t, err, yamlerrors.ErrDuplicateKey)
	})
}

// aSignedInfinityResolvesCase holds an infinity spelling and the value it decodes to in an any.
type aSignedInfinityResolvesCase struct {
	src  string
	want any
}

func aSignedInfinityResolvesCases() iter.Seq[aSignedInfinityResolvesCase] {
	return slices.Values([]aSignedInfinityResolvesCase{
		{"a: +.inf\n", math.Inf(1)},
		{"a: +.Inf\n", math.Inf(1)},
		{"a: +.INF\n", math.Inf(1)},
		{"a: .inf\n", math.Inf(1)},
		{"a: -.inf\n", math.Inf(-1)},

		// The control: a NaN admits no sign, so this one stays text.
		{"a: +.nan\n", "+.nan"},
		{"a: -.nan\n", "-.nan"},

		// And a quoted infinity is text whatever it spells.
		{"a: \"+.inf\"\n", "+.inf"},
	})
}

// decodeNumberFormCases covers the number forms of the YAML 1.2 core schema, and the YAML 1.1 forms it reads as strings.
func decodeNumberFormCases() iter.Seq[decodeCase] {
	return slices.Values([]decodeCase{
		// YAML 1.1 writes binary integers as "0b...".
		// The 1.2 core schema has no such form, so these resolve to strings.
		{
			name:   "number/binary-is-string",
			source: "v: 0b10",
			value:  map[string]any{"v": "0b10"},
		},
		{
			name:   "number/negative-binary-is-string",
			source: "v: -0b101010",
			value:  map[string]any{"v": "-0b101010"},
		},
		{
			name:   "number/long-negative-binary-is-string",
			source: "v: -0b1000000000000000000000000000000000000000000000000000000000000000",
			value:  map[string]any{"v": "-0b1000000000000000000000000000000000000000000000000000000000000000"},
		},
		{
			name:   "number/hex",
			source: "v: 0xA",
			value:  map[string]any{"v": 10},
		},
		// The "_" digit separator is YAML 1.1's. The 1.2 core schema has no
		// separator, so a number written with one is a string.
		{
			name:   "number/separator-in-float-is-string",
			source: "v: 685.230_15e+03",
			value:  map[string]any{"v": "685.230_15e+03"},
		},
		{
			name:   "number/separator-in-decimal-float-is-string",
			source: "v: 685_230.15",
			value:  map[string]any{"v": "685_230.15"},
		},
		{
			name:   "number/separator-into-string",
			source: "v: 685_230.15",
			value:  map[string]string{"v": "685_230.15"},
		},
		{
			name:   "number/decimal",
			source: "v: 685230",
			value:  map[string]any{"v": 685230},
		},
		{
			name:   "number/signed-separator-is-string",
			source: "v: +685_230",
			value:  map[string]any{"v": "+685_230"},
		},
		// A leading zero made a number octal in YAML 1.1. In 1.2 the decimal
		// form is "[-+]? [0-9]+", which reads the zero and nothing into it.
		{
			name:   "number/leading-zero-is-decimal",
			source: "v: 02472256",
			value:  map[string]any{"v": 2472256},
		},
		{
			name:   "number/octal",
			source: "v: 0o2472256",
			value:  map[string]any{"v": 685230},
		},
		{
			name:   "number/hex-with-separator-is-string",
			source: "v: 0x_0A_74_AE",
			value:  map[string]any{"v": "0x_0A_74_AE"},
		},
		{
			name:   "number/hex-uppercase",
			source: "v: 0x0A74AE",
			value:  map[string]any{"v": 685230},
		},
		{
			name:   "number/binary-with-separators-is-string",
			source: "v: 0b1010_0111_0100_1010_1110",
			value:  map[string]any{"v": "0b1010_0111_0100_1010_1110"},
		},
		{
			name:   "number/signed-separator-into-string",
			source: "v: +685_230",
			value:  map[string]string{"v": "+685_230"},
		},
	})
}

// decodeIntegerRangeCases covers the bounds of each integer type, and an integer written with an exponent.
func decodeIntegerRangeCases() iter.Seq[decodeCase] {
	return slices.Values([]decodeCase{
		{
			name:   "uint/into-uint",
			source: "v: 42",
			value:  map[string]uint{"v": 42},
		},
		{
			name:   "uint/uint64-above-32-bits",
			source: "v: 4294967296",
			value:  map[string]uint64{"v": uint64(4294967296)},
		},
		{
			name:   "int/max-int32",
			source: "v: 2147483647",
			value:  map[string]int{"v": math.MaxInt32},
		},
		{
			name:   "int/min-int32",
			source: "v: -2147483648",
			value:  map[string]int{"v": math.MinInt32},
		},
		{
			name:   "int64/max",
			source: "v: 9223372036854775807",
			value:  map[string]int64{"v": math.MaxInt64},
		},
		// The 1.2 core schema writes a base-16 integer as "0x [0-9a-fA-F]+",
		// with no sign in front of the prefix, so "-0x7F" is a string.
		{
			name:   "int64/max-as-hex",
			source: "v: 0x7FFFFFFFFFFFFFFF",
			value:  map[string]int64{"v": math.MaxInt64},
		},
		{
			name:   "int64/negative-hex-is-string",
			source: "v: -0x7FFFFFFFFFFFFFFF",
			value:  map[string]string{"v": "-0x7FFFFFFFFFFFFFFF"},
		},
		{
			name:   "int64/min",
			source: "v: -9223372036854775808",
			value:  map[string]int64{"v": math.MinInt64},
		},
		{
			name:   "uint/zero",
			source: "v: 0",
			value:  map[string]uint{"v": 0},
		},
		{
			name:   "uint/max-uint32",
			source: "v: 4294967295",
			value:  map[string]uint{"v": math.MaxUint32},
		},
		{
			name:   "uint/exponent",
			source: "v: 1e3",
			value:  map[string]uint{"v": 1000},
		},
		{
			name:   "uint64/zero",
			source: "v: 0",
			value:  map[string]uint64{"v": 0},
		},
		{
			name:   "uint64/max",
			source: "v: 18446744073709551615",
			value:  map[string]uint64{"v": math.MaxUint64},
		},
		{
			name:   "uint64/max-as-hex",
			source: "v: 0xFFFFFFFFFFFFFFFF",
			value:  map[string]uint64{"v": math.MaxUint64},
		},
		{
			name:   "uint64/max-int64",
			source: "v: 9223372036854775807",
			value:  map[string]uint64{"v": math.MaxInt64},
		},
		{
			name:   "uint64/exponent",
			source: "v: 1e3",
			value:  map[string]uint64{"v": 1000},
		},
	})
}

// decodeFloatRangeCases covers the bounds of float32 and float64, and the spellings of infinity and NaN.
func decodeFloatRangeCases() iter.Seq[decodeCase] {
	return slices.Values([]decodeCase{
		{
			name:   "float32/max",
			source: "v: 3.40282346638528859811704183484516925440e+38",
			value:  map[string]float32{"v": math.MaxFloat32},
		},
		{
			name:   "float32/smallest-nonzero",
			source: "v: 1.401298464324817070923729583289916131280e-45",
			value:  map[string]float32{"v": math.SmallestNonzeroFloat32},
		},
		{
			name:   "float32/max-uint64",
			source: "v: 18446744073709551615",
			value:  map[string]float32{"v": float32(math.MaxUint64)},
		},
		{
			name:   "float32/above-max-uint64",
			source: "v: 18446744073709551616",
			value:  map[string]float32{"v": float32(math.MaxUint64 + 1)},
		},
		{
			name:   "float32/small-exponent",
			source: "v: 1e-06",
			value:  map[string]float32{"v": 1e-6},
		},
		{
			name:   "float64/max",
			source: "v: 1.797693134862315708145274237317043567981e+308",
			value:  map[string]float64{"v": math.MaxFloat64},
		},
		{
			name:   "float64/smallest-nonzero",
			source: "v: 4.940656458412465441765687928682213723651e-324",
			value:  map[string]float64{"v": math.SmallestNonzeroFloat64},
		},
		{
			name:   "float64/max-uint64",
			source: "v: 18446744073709551615",
			value:  map[string]float64{"v": float64(math.MaxUint64)},
		},
		{
			name:   "float64/above-max-uint64",
			source: "v: 18446744073709551616",
			value:  map[string]float64{"v": float64(math.MaxUint64 + 1)},
		},
		{
			name:   "float64/small-exponent",
			source: "v: 1e-06",
			value:  map[string]float64{"v": 1e-06},
		},
		{
			name:   "inf/lowercase",
			source: "v: .inf\n",
			value:  map[string]any{"v": math.Inf(0)},
		},
		{
			name:   "inf/capitalized",
			source: "v: .Inf\n",
			value:  map[string]any{"v": math.Inf(0)},
		},
		{
			name:   "inf/uppercase",
			source: "v: .INF\n",
			value:  map[string]any{"v": math.Inf(0)},
		},
		{
			name:   "inf/negative-lowercase",
			source: "v: -.inf\n",
			value:  map[string]any{"v": math.Inf(-1)},
		},
		{
			name:   "inf/negative-capitalized",
			source: "v: -.Inf\n",
			value:  map[string]any{"v": math.Inf(-1)},
		},
		{
			name:   "inf/negative-uppercase",
			source: "v: -.INF\n",
			value:  map[string]any{"v": math.Inf(-1)},
		},
		{
			name:   "nan/lowercase",
			source: "v: .nan\n",
			value:  map[string]any{"v": math.NaN()},
		},
		{
			name:   "nan/mixed-case",
			source: "v: .NaN\n",
			value:  map[string]any{"v": math.NaN()},
		},
		{
			name:   "nan/uppercase",
			source: "v: .NAN\n",
			value:  map[string]any{"v": math.NaN()},
		},
	})
}

// TestFixedAFloatIntoAnIntegerIsExactOrRefused checks a float decoded into a Go integer.
//
// A whole float inside the range of the type keeps its value.
// A fraction is a type mismatch, and a whole float outside the range is an overflow.
//
// math.MaxInt64 and math.MaxUint64 round up to 2^63 and 2^64 as floats,
// so comparing a float with them would accept 2^63, which wraps to math.MinInt64 on amd64.
func TestFixedAFloatIntoAnIntegerIsExactOrRefused(t *testing.T) {
	t.Run("a whole float in range keeps its value", func(t *testing.T) {
		var v struct {
			I  int64
			N  int64
			U  uint64
			I8 int8
		}
		src := "i: 9.223372036854774784e18\nn: -9223372036854775808.0\nu: 1.8446744073709549568e19\ni8: -128.0\n"
		require.NoError(t, codec.Unmarshal([]byte(src), &v))
		assert.Equal(t, int64(9223372036854774784), v.I)
		assert.Equal(t, int64(math.MinInt64), v.N)
		assert.Equal(t, uint64(18446744073709549568), v.U)
		assert.Equal(t, int8(math.MinInt8), v.I8)
	})

	for tc := range floatIntoAnIntegerRefusedCases() {
		t.Run(tc.src, func(t *testing.T) {
			dst := reflect.New(reflect.TypeOf(tc.into))
			err := codec.Unmarshal([]byte(tc.src), dst.Interface())
			require.ErrorIsf(t, err, tc.want, "decoded %v", dst.Elem().Interface())
		})
	}
}

// floatIntoAnIntegerRefusedCase holds a float, the integer type it is decoded
// into, and the error that refuses it.
type floatIntoAnIntegerRefusedCase struct {
	src  string
	into any
	want error
}

func floatIntoAnIntegerRefusedCases() iter.Seq[floatIntoAnIntegerRefusedCase] {
	type i64 = struct{ V int64 }
	type u64 = struct{ V uint64 }
	type i32 = struct{ V int32 }

	return slices.Values([]floatIntoAnIntegerRefusedCase{
		{"v: 9223372036854775808.0", i64{}, yamlerrors.ErrOverflow},   // 2^63
		{"v: 9.223372036854775807e18", i64{}, yamlerrors.ErrOverflow}, // rounds to 2^63
		{"v: -9223372036854777856.0", i64{}, yamlerrors.ErrOverflow},  // the float below -2^63
		{"v: -1e300", i64{}, yamlerrors.ErrOverflow},
		{"v: 18446744073709551616.0", u64{}, yamlerrors.ErrOverflow}, // 2^64
		{"v: -1.0", u64{}, yamlerrors.ErrOverflow},
		{"v: 2147483648.0", i32{}, yamlerrors.ErrOverflow},
		{"v: .inf", i64{}, yamlerrors.ErrOverflow},
		{"v: -.inf", u64{}, yamlerrors.ErrOverflow},
		{"v: 1.5", i64{}, yamlerrors.ErrTypeMismatch},
		{"v: -0.5", i64{}, yamlerrors.ErrTypeMismatch},
		{"v: 1.5", u64{}, yamlerrors.ErrTypeMismatch},
		{"v: 1e-3", i64{}, yamlerrors.ErrTypeMismatch},
		{"v: .nan", i64{}, yamlerrors.ErrTypeMismatch},
		{"v: .nan", u64{}, yamlerrors.ErrTypeMismatch},
	})
}
