// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestLargeMappingsMergeAsSmallOnes merges two sources that share half their keys into a mapping that writes some of
// them itself, at sizes around the 32 keys from which the codec indexes them.
func TestLargeMappingsMergeAsSmallOnes(t *testing.T) {
	for _, size := range []int{4, 30, 32, 34, 200} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			var src strings.Builder
			source := func(anchor string, from, to int) {
				fmt.Fprintf(&src, "%s: &%s\n", anchor, anchor)
				for i := from; i < to; i++ {
					fmt.Fprintf(&src, "  k%d: %s\n", i, anchor)
				}
			}
			source("first", 0, size)
			source("second", size/2, size+size/2)
			fmt.Fprintf(&src, "merged:\n  k%d: own\n  <<: [*first, *second]\n  k0: own\n", size)

			// The mapping's own keys come first, then those of each source in turn.
			want := [][2]string{{"k" + strconv.Itoa(size), "own"}, {"k0", "own"}}
			for i := 1; i < size+size/2; i++ {
				switch {
				case i < size:
					want = append(want, [2]string{"k" + strconv.Itoa(i), "first"})
				case i > size:
					want = append(want, [2]string{"k" + strconv.Itoa(i), "second"})
				}
			}

			merge := codec.WithParserOptions(parser.WithMergeKeys())
			check := func(t *testing.T, got codec.MapSlice) {
				t.Helper()
				entries := make([][2]string, 0, got.Len())
				for key, value := range got.All() {
					entries = append(entries, [2]string{fmt.Sprint(key), fmt.Sprint(value)})
				}
				assert.Equal(t, want, entries)
			}

			t.Run("any, ordered", func(t *testing.T) {
				var got any
				require.NoError(t, codec.Unmarshal([]byte(src.String()), &got, merge, codec.UseOrderedMap()))
				merged, _ := got.(codec.MapSlice).Get("merged")
				check(t, merged.(codec.MapSlice))
			})
			t.Run("any, ordered, from a tree", func(t *testing.T) {
				file, err := parser.ParseBytes([]byte(src.String()), parser.WithMergeKeys())
				require.NoError(t, err)
				var got any
				require.NoError(t, codec.NodeToValue(file.Docs[0].Body, &got, codec.UseOrderedMap()))
				merged, _ := got.(codec.MapSlice).Get("merged")
				check(t, merged.(codec.MapSlice))
			})
			t.Run("MapSlice", func(t *testing.T) {
				var got map[string]codec.MapSlice
				require.NoError(t, codec.Unmarshal([]byte(src.String()), &got, merge))
				check(t, got["merged"])
			})
			t.Run("ToJSON", func(t *testing.T) {
				out, err := codec.ToJSON([]byte(src.String()), parser.WithMergeKeys())
				require.NoError(t, err)
				var got codec.MapSlice
				require.NoError(t, got.UnmarshalJSON(out))
				merged, _ := got.Get("merged")
				check(t, merged.(codec.MapSlice))
			})
			t.Run("ToJSON, through an alias", func(t *testing.T) {
				// The second writing of the mapping is read from the tree.
				doc := strings.Replace(src.String(), "merged:", "merged: &merged", 1) + "again: *merged\n"
				out, err := codec.ToJSON([]byte(doc), parser.WithMergeKeys())
				require.NoError(t, err)
				var got codec.MapSlice
				require.NoError(t, got.UnmarshalJSON(out))
				again, _ := got.Get("again")
				check(t, again.(codec.MapSlice))
			})
		})
	}
}

// BenchmarkMerge merges one mapping of size keys into others. The time for each entry must not grow with size.
func BenchmarkMerge(b *testing.B) {
	const total = 10_000
	for _, size := range []int{10, 100, 1000} {
		var src strings.Builder
		src.WriteString("base: &base\n")
		for i := range size {
			fmt.Fprintf(&src, "  property_%04d: value\n", i)
		}
		for i := range total / size {
			fmt.Fprintf(&src, "use%d:\n  <<: *base\n  own: 1\n", i)
		}
		doc, merge := []byte(src.String()), codec.WithParserOptions(parser.WithMergeKeys())

		b.Run("ordered/"+strconv.Itoa(size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var v any
				require.NoError(b, codec.Unmarshal(doc, &v, merge, codec.UseOrderedMap()))
			}
		})
		b.Run("tojson/"+strconv.Itoa(size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, err := codec.ToJSON(doc, parser.WithMergeKeys())
				require.NoError(b, err)
			}
		})
	}
}
