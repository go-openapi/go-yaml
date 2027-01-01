// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

import (
	"math/big"
	"reflect"
	"strconv"
	"time"

	"github.com/go-openapi/go-yaml/token"
)

// canonicalKey is implemented by a decoded key that returns its own canonical name.
// A Base64 returns its canonical base64 text, so the same bytes written on one line or on several are one key.
type canonicalKey interface {
	Canonical() string
}

// SameMapKey reports whether two decoded keys are one key.
//
// It compares the resolved values, and not the text,
// so the string "1.0" and the float 1.0 are two keys, and a merge cannot override one with the other.
// Only a MapSlice holds both keys: a map[string]any has already lost one of them before SameMapKey runs.
//
// The codec's mapKeyNodeToValue checks that a key is hashable before SameMapKey sees it,
// so == on the interfaces cannot panic. The guard covers a MapSlice that a caller built by hand.
//
// Two Go values that are not == can still be one YAML key, and [KeyIDOf] gives them one name.
// YAML has one integer type, one float type and one timestamp type:
// int(1) and uint64(1) are one key, as are float32(0.5) and 0.5, and one instant in two zones.
// The parser records such a pair in one mapping as a repeated key, and a merge or MapSlice.Set must agree with it.
func SameMapKey(a, b any) bool {
	if !HashableKey(a) || !HashableKey(b) {
		return reflect.DeepEqual(a, b)
	}
	if a == b {
		return true
	}
	aKind, aName, aNamed := KeyIDOf(a)
	if !aNamed {
		return false
	}
	bKind, bName, bNamed := KeyIDOf(b)

	return bNamed && aKind == bKind && aName == bName
}

// KeyIDOf returns the kind and the name that identify a Go key in YAML, and whether v is a scalar with a YAML kind.
//
// It returns for a decoded value the same identity as [ast.ComparedKeyName] for its key node.
// TestAKeyNodeAndItsValueHaveOneIdentity checks that the two agree over the corpus.
//
// The name of a key is:
//
//   - for a string, its text;
//   - for a key with a Canonical method, such as a Base64, what that method returns;
//   - for a time.Time, its instant in UTC;
//   - for a number, the name [NumberKey] returns.
func KeyIDOf(v any) (token.KeyKind, string, bool) {
	switch k := v.(type) {
	case nil:
		return token.KeyNull, "null", true
	case string:
		return token.KeyString, k, true
	case bool:
		return token.KeyBool, strconv.FormatBool(k), true
	case canonicalKey:
		return token.KeyBinary, k.Canonical(), true
	case time.Time:
		return token.KeyTimestamp, k.UTC().Format(time.RFC3339Nano), true
	}

	return NumberKey(v)
}

// ComparesByValue reports whether a Go map lookup can miss a key equal to this one in YAML.
//
// Three kinds of key do:
//
//   - a time.Time, which can name the same instant in another zone;
//   - a *big.Int or a *big.Float, which == compares by address;
//   - a key with a Canonical method, such as a Base64 written across lines.
func ComparesByValue(key any) bool {
	switch key.(type) {
	case time.Time, *big.Int, *big.Float, canonicalKey:
		return true
	default:
		return false
	}
}

// SameKeyIn returns the key of m that equals key in YAML and that a Go map lookup misses, and whether m holds one.
//
// It scans m, but only for a key that ComparesByValue accepts:
// a map lookup finds the uint64, int64 and float64 keys the decoder builds.
// The decoder calls it only for a merge.
func SameKeyIn(m map[any]any, key any) (any, bool) {
	if !ComparesByValue(key) {
		return nil, false
	}
	for held := range m {
		if SameMapKey(held, key) {
			return held, true
		}
	}

	return nil, false
}
