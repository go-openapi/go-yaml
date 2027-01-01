// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlcorpus_test

import (
	"math"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestFixedATypedKeyStandsBesideTheStringThatSpellsIt: a typed key and the
// string that spells it are two keys and two entries.
//
// Rejecting them would be wrong, because the types differ.
// A map[any]any holds both entries.
func TestFixedATypedKeyStandsBesideTheStringThatSpellsIt(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want map[any]any
	}{
		{src: "1: a\n\"1\": b\n", want: map[any]any{uint64(1): "a", "1": "b"}},
		{src: "1.0: a\n\"1.0\": b\n", want: map[any]any{float64(1): "a", "1.0": "b"}},
		{src: "true: a\n\"true\": b\n", want: map[any]any{true: "a", "true": "b"}},
		{src: "~: a\n\"null\": b\n", want: map[any]any{nil: "a", "null": "b"}},
	} {
		assert.Equal(t, tc.want, read(t, tc.src), "%q is two entries", tc.src)
	}

	t.Run("three keys, three entries", func(t *testing.T) {
		assert.Equal(t, map[any]any{uint64(1): "a", float64(1): "b", "1": "c"},
			read(t, "1: a\n1.0: b\n\"1\": c\n"),
			"an int, a float and a string are three keys")
	})
}

// TestFixedAPositiveInfinityIsOneKeyHoweverItIsSpelled:
// "+.inf" and ".inf" are one key, and the library rejects the pair.
//
// Both write one value, so 3.2.1.1 makes them one key, as "+1" and "1" are.
// The sign is optional in the 1.2 core schema's production for an infinity.
//
// Quoted, "+.inf" is text and not an infinity, so it is a key of its own.
func TestFixedAPositiveInfinityIsOneKeyHoweverItIsSpelled(t *testing.T) {
	assert.Contains(t, refuses(t, "+.inf: a\n.inf: b\n"), "already defined")

	t.Run("as the same shape on an integer already was", func(t *testing.T) {
		assert.Contains(t, refuses(t, "+1: a\n1: b\n"), "already defined")
	})

	t.Run("and the upper-case spelling with it", func(t *testing.T) {
		assert.Contains(t, refuses(t, "+.INF: a\n.inf: b\n"), "already defined")
	})

	t.Run("where the quoted spelling stays a string", func(t *testing.T) {
		assert.Equal(t, map[any]any{math.Inf(1): "b", "+.inf": "a"},
			read(t, "\"+.inf\": a\n.inf: b\n"),
			"a quoted +.inf is text, so it is a key of its own")
	})

	t.Run("and a NaN takes no sign at all", func(t *testing.T) {
		got, ok := read(t, "+.nan: a\n.nan: b\n").(map[any]any)
		require.True(t, ok, "the NaN key widens the mapping")
		require.Len(t, got, 2)
		assert.Equal(t, "a", got["+.nan"],
			"1.2 spells a NaN `\\.nan | \\.NaN | \\.NAN` with no sign, so +.nan is a string")

		// A NaN key never finds itself in a Go map, so the entries are walked.
		var nans int
		for key, value := range got {
			if f, isFloat := key.(float64); isFloat && math.IsNaN(f) {
				nans++
				assert.Equal(t, "b", value)
			}
		}
		assert.Equal(t, 1, nans, ".nan is the float")
	})
}
