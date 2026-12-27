// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"testing"

	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestMergeSourceKeepsItsOwnKeys checks that a source's own key wins over the key its "<<" brings in, on every route.
//
// The tree decoder dropped the own key for a typed map. An anchor or a tag on a source sends a document to the tree.
func TestMergeSourceKeepsItsOwnKeys(t *testing.T) {
	t.Parallel()

	const src = `
base: &base {port: 1}
mid: &mid {port: 2, !!merge <<: *base}
use: {!!merge <<: *mid}
other: {!!merge <<: &o {port: 3}}
`
	for _, opts := range [][]codec.DecodeOption{nil, {codec.CommentToMap(codec.CommentMap{})}} {
		var ints map[string]map[string]int
		require.NoError(t, codec.Unmarshal([]byte(src), &ints, opts...))
		assert.Equal(t, map[string]int{"port": 2}, ints["use"])

		var values map[string]map[string]any
		require.NoError(t, codec.Unmarshal([]byte(src), &values, opts...))
		assert.Equal(t, map[string]any{"port": uint64(2)}, values["use"])

		var value map[string]any
		require.NoError(t, codec.Unmarshal([]byte(src), &value, opts...))
		assert.Equal(t, map[string]any{"port": uint64(2)}, value["use"])
	}
}

// TestAliasOfASourceWrittenInPlace checks that an alias reads a merge source whole, although the mapping it merges
// into reads its entries and its sources apart.
func TestAliasOfASourceWrittenInPlace(t *testing.T) {
	t.Parallel()

	const src = `
a: {!!merge <<: &m {!!merge <<: {x: 1, y: 1}, y: 2}, y: 3, in: *m}
b: *m
`
	want := map[string]any{"x": uint64(1), "y": uint64(2)}
	for _, opts := range [][]codec.DecodeOption{nil, {codec.ShareAliases()}, {codec.CommentToMap(codec.CommentMap{})}} {
		var v any
		require.NoError(t, codec.Unmarshal([]byte(src), &v, opts...))
		assert.Equal(t, map[string]any{
			"a": map[string]any{"x": uint64(1), "y": uint64(3), "in": want},
			"b": want,
		}, v)
	}

	out, err := codec.ToJSON([]byte(src))
	require.NoError(t, err)
	assert.JSONEq(t, `{"a":{"x":1,"y":3,"in":{"x":1,"y":2}},"b":{"x":1,"y":2}}`, string(out))
}

// TestMergedKeysOfOneName checks that the destination decides whether true and "true" are one key. A destination keyed
// by value holds both. One keyed by name holds one, and rejects the pair wherever a "<<" brings it from.
func TestMergedKeysOfOneName(t *testing.T) {
	t.Parallel()

	type target struct {
		True int `yaml:"true"`
	}
	tree := codec.CommentToMap(codec.CommentMap{})

	for _, src := range []string{
		`v: {true: 1, "true": 2}`,
		`v: {!!merge <<: {true: 1, "true": 2}}`,
		`v: {!!merge <<: [{true: 1}, {"true": 2}]}`,
		`v: {true: 1, !!merge <<: {"true": 2}}`,
	} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()

			for _, opts := range [][]codec.DecodeOption{nil, {tree}} {
				var value map[string]any
				require.NoError(t, codec.Unmarshal([]byte(src), &value, opts...))
				assert.Len(t, value["v"], 2)

				var byValue map[string]map[any]int
				require.NoError(t, codec.Unmarshal([]byte(src), &byValue, opts...))
				assert.Equal(t, map[any]int{true: 1, "true": 2}, byValue["v"])

				for _, dst := range []any{new(map[string]map[string]int), new(map[string]target)} {
					require.ErrorIs(t, codec.Unmarshal([]byte(src), dst, opts...), yamlerrors.ErrDuplicateKey)
				}
			}

			_, err := codec.ToJSON([]byte(src))
			require.Error(t, err)
		})
	}
}
