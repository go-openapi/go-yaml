// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/go-openapi/testify/v2/assert"
)

// TestKeyIndexAgreesWithAScan looks up every kind of key, on both sides of indexFrom, and compares the position with
// the one a scan by SameMapKey finds.
func TestKeyIndexAgreesWithAScan(t *testing.T) {
	noon := time.Date(2001, 12, 14, 12, 0, 0, 0, time.UTC)
	wide, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	same, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	type custom struct{ a, b int }

	// Each key equals the one on its right, or differs from it by its type alone.
	special := []any{
		"1", uint64(1), int64(1), 1.0, float32(1),
		math.Copysign(0, -1), 0.0, math.NaN(), math.NaN(),
		nil, "null", true, "true",
		noon, noon.In(time.FixedZone("there", 3600)), wide, same,
		custom{1, 2},
		custom{1, 2},
		custom{2, 1},
	}

	for _, padding := range []int{0, indexFrom - 1, indexFrom, 3 * indexFrom} {
		var (
			index KeyIndex
			keys  []any
		)
		for i := range padding {
			keys = append(keys, "key"+strconv.Itoa(i))
		}
		for _, key := range append(slices.Clone(keys), special...) {
			want := slices.IndexFunc(keys, func(held any) bool { return SameMapKey(held, key) })
			got := index.Find(len(keys), func(i int) any { return keys[i] }, key)
			assert.Equalf(t, want, got, "key %v (%T) after %d keys", key, key, len(keys))
			if got < 0 {
				keys = append(keys, key)
			}
		}
	}
}

// TestIndexesReadEachKeyOnce counts the keys read while a large mapping is built. A scan reads n²/2 of them.
func TestIndexesReadEachKeyOnce(t *testing.T) {
	const size = 10_000
	// The scans below indexFrom, then one read for each key.
	const most = indexFrom*indexFrom/2 + size

	t.Run("KeyIndex", func(t *testing.T) {
		var (
			index KeyIndex
			reads int
		)
		for i := range size {
			found := index.Find(i, func(at int) any { reads++; return at }, i)
			assert.Equal(t, -1, found)
		}
		assert.LessOrEqual(t, reads, most)
	})

	t.Run("NameIndex", func(t *testing.T) {
		var (
			index NameIndex
			reads int
		)
		for i := range size {
			held := index.Holds(i, func(at int) string { reads++; return strconv.Itoa(at) }, strconv.Itoa(i))
			assert.False(t, held)
		}
		assert.LessOrEqual(t, reads, most)
		assert.True(t, index.Holds(size, strconv.Itoa, "0"))
		assert.True(t, index.Holds(size, strconv.Itoa, strconv.Itoa(size-1)))
	})
}
