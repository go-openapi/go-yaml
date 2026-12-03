// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"testing"

	"github.com/go-openapi/go-yaml/codec"
)

// BenchmarkSmallDocument times one call on a document of two lines, where building the parser costs more than the
// parse.
func BenchmarkSmallDocument(b *testing.B) {
	src := []byte("a: 1\nb: [x, y]\n")

	b.Run("Unmarshal any", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var v any
			if err := codec.Unmarshal(src, &v); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("Unmarshal struct", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var v struct {
				A int      `yaml:"a"`
				B []string `yaml:"b"`
			}
			if err := codec.Unmarshal(src, &v); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ToJSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := codec.ToJSON(src); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ToJSONTokens", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			tokens := codec.ToJSONTokens(src)
			for range tokens.Tokens() {
			}
			if err := tokens.Err(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
