// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package token_test

import (
	"math"
	"math/big"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/go-openapi/go-yaml/token"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestANumberKeyIsNamedByItsValue holds that two spellings of one number name
// one key, which is what the parser's duplicate check compares.
//
// YAML has one integer type and one float type, and 10.2.1.3 and 10.2.1.4
// give zero a canonical form without a sign. So "-0" is the key "0", "-0.0"
// the key "0.0", and a float too wide for a float64 is named by its value
// and not by the characters that spelled it.
func TestANumberKeyIsNamedByItsValue(t *testing.T) {
	for _, group := range []struct {
		typ   token.Type
		kind  token.KeyKind
		texts []string
	}{
		{token.IntegerType, token.KeyInt, []string{"0", "-0", "+0", "000"}},
		{token.IntegerType, token.KeyInt, []string{"-1", "-01"}},
		{token.FloatType, token.KeyFloat, []string{"0.0", "-0.0", "+0.0", "0e5", "-0e-5"}},
		{token.FloatType, token.KeyFloat, []string{"1e400", "10e399", "1.0e400", "0.1e401"}},
		{token.FloatType, token.KeyFloat, []string{"-1e400", "-10e399"}},
	} {
		first, kind := token.KeyName(group.texts[0], group.typ)
		if kind != group.kind {
			t.Errorf("%q: kind %v, want %v", group.texts[0], kind, group.kind)
		}
		for _, text := range group.texts[1:] {
			if name, _ := token.KeyName(text, group.typ); name != first {
				t.Errorf("%q names %q, where %q names %q", text, name, group.texts[0], first)
			}
		}
	}

	if name, _ := token.KeyName("-0", token.IntegerType); name != "0" {
		t.Errorf(`"-0" names %q, want "0"`, name)
	}
	if name, _ := token.KeyName("-0.0", token.FloatType); name != "0.0" {
		t.Errorf(`"-0.0" names %q, want "0.0"`, name)
	}
	if a, b := token.KeyNameOfFloat(float64(float32(0.1)), 32), token.KeyNameOfFloat(0.1, 64); a != b {
		t.Errorf("float32(0.1) names %q and float64 0.1 names %q", a, b)
	}
}

// TestNegativeZeroReadsAsZero holds that "-0" is the Go value "0" is, so a Go
// map keys the two as one.
func TestNegativeZeroReadsAsZero(t *testing.T) {
	for _, text := range []string{"-0", "-00", "0"} {
		v, ok := token.ParseInteger(text, token.IntegerType)
		if !ok || v != any(uint64(0)) {
			t.Errorf("%q reads %#v (%v), want uint64(0)", text, v, ok)
		}
	}
	if v, _ := token.ParseInteger("-1", token.IntegerType); v != any(int64(-1)) {
		t.Errorf(`"-1" reads %#v, want int64(-1)`, v)
	}
}

// TestKeyNameNamesEachTypeBySpelling gives the name and the kind of a key of each scalar type: an integer in
// decimal, every null as "null", a boolean as "true" or "false", an infinity and a NaN by their canonical
// spelling, and a string or anything unresolved as written.
func TestKeyNameNamesEachTypeBySpelling(t *testing.T) {
	type named struct {
		name string
		kind token.KeyKind
	}
	for _, tc := range []struct {
		text string
		typ  token.Type
		want named
	}{
		{"a", token.StringType, named{"a", token.KeyString}},
		{"1", token.DoubleQuoteType, named{"1", token.KeyString}},
		{"~", token.NullType, named{"null", token.KeyNull}},
		{"", token.ImplicitNullType, named{"null", token.KeyNull}},
		{"TRUE", token.BoolType, named{"true", token.KeyBool}},
		{"off", token.BoolType, named{"false", token.KeyBool}},
		{"0x10", token.HexIntegerType, named{"16", token.KeyInt}},
		{"-0", token.IntegerType, named{"0", token.KeyInt}},
		{"1e3", token.FloatType, named{"1000.0", token.KeyFloat}},
		{"-.Inf", token.InfinityType, named{"-.inf", token.KeyFloat}},
		{"+.inf", token.InfinityType, named{".inf", token.KeyFloat}},
		{".NaN", token.NanType, named{".nan", token.KeyFloat}},
		{"&a", token.AnchorType, named{"&a", token.KeyOther}},
	} {
		name, kind := token.KeyName(tc.text, tc.typ)
		assert.Equalf(t, tc.want, named{name, kind}, "%q as %s", tc.text, tc.typ)
		assert.NotEmptyf(t, kind.String(), "%q as %s", tc.text, tc.typ)
	}
}

// TestKeyNameOfFloatNeverSpellsAnInteger names floats of both widths, and a big.Float past float64's range.
func TestKeyNameOfFloatNeverSpellsAnInteger(t *testing.T) {
	for _, tc := range []struct {
		f       float64
		bitSize int
		want    string
	}{
		{1000, 64, "1000.0"},
		{1e30, 64, "1e+30"},
		{0.5, 32, "0.5"},
		{math.Copysign(0, -1), 64, "0.0"},
	} {
		assert.Equalf(t, tc.want, token.KeyNameOfFloat(tc.f, tc.bitSize), "%v", tc.f)
	}

	big1e400, _, err := big.ParseFloat("1e400", 10, 64, big.ToNearestEven)
	require.NoError(t, err)
	assert.Equal(t, "1e+400", token.KeyNameOfBigFloat(big1e400))
	big1000 := new(big.Float).SetFloat64(1000)
	assert.Equal(t, "1000.0", token.KeyNameOfBigFloat(big1000))
}

// TestCanonicalBase64DropsTheBlanks removes the spaces, tabs and line breaks RFC 2045 lets a writer put in base64.
func TestCanonicalBase64DropsTheBlanks(t *testing.T) {
	assert.Equal(t, "AAECAw==", token.CanonicalBase64(" AAEC\n\tAw==\r\n"))
	assert.Equal(t, "AAECAw==", token.CanonicalBase64("AAECAw=="))
}

// TestKeyNameOfDecimalKeepsTheNameOfAFloat64 names the shortest spellings of a float64, written in every layout
// strconv has, and expects the name KeyNameOfFloat gives the float64 itself.
func TestKeyNameOfDecimalKeepsTheNameOfAFloat64(t *testing.T) {
	floats := []float64{
		0.1, 0.5, 1, 10, 1000, 1e5, 1e6, 1234567, 1.5e-4, 1e-5, 123.456, 1e21, 1e22, 1e23, 1e30, 1e300,
		5e-324, math.MaxFloat64, math.SmallestNonzeroFloat64, 9007199254740993, 0.30000000000000004,
	}
	rnd := rand.New(rand.NewPCG(243, 243)) //nolint:gosec // a fixed seed, so a failure reproduces; nothing secret
	for range 2000 {
		floats = append(floats, math.Float64frombits(rnd.Uint64()))
	}

	for _, f := range floats {
		if math.IsInf(f, 0) || math.IsNaN(f) {
			continue
		}
		for _, f := range []float64{f, -f} {
			want := token.KeyNameOfFloat(f, 64)
			for _, format := range []byte{'g', 'e', 'E', 'f'} {
				text := strconv.FormatFloat(f, format, -1, 64)
				got, ok := token.KeyNameOfDecimal(text)
				require.Truef(t, ok, "%q", text)
				assert.Equalf(t, want, got, "%q", text)
			}
		}
	}
}

// TestKeyNameOfDecimalKeepsEveryDigit names keys that a float64 would round to one value, or to an infinity.
func TestKeyNameOfDecimalKeepsEveryDigit(t *testing.T) {
	for _, tc := range []struct {
		text, want string
	}{
		{"1.00000000000000000001", "1.00000000000000000001"},
		{"0.10000000000000000001", "0.10000000000000000001"},
		{"1.0", "1.0"},
		{"1.000", "1.0"},
		{"0.30000000000000000", "0.3"},
		{"-0.0", "0.0"},
		{"0e99", "0.0"},
		{"1e2000", "1e+2000"},
		{"-1e2000", "-1e+2000"},
		{"10e1999", "1e+2000"},
		{"0.001e1002", "1e+999"},
		{"1e-2000", "1e-2000"},
		{"1e99999999999999999999999", "1e+99999999999999999999999"},
		{"1_000.5", "1000.5"},
		{".5", "0.5"},
		{"5.", "5.0"},
		{"+12.5e+1", "125.0"},
	} {
		got, ok := token.KeyNameOfDecimal(tc.text)
		require.Truef(t, ok, "%q", tc.text)
		assert.Equalf(t, tc.want, got, "%q", tc.text)
	}

	for _, text := range []string{"", "-", ".", "e5", "1e", "1e+", "0x10", "1.5.5", ".inf", "1:30.5"} {
		_, ok := token.KeyNameOfDecimal(text)
		assert.Falsef(t, ok, "%q", text)
	}
}
