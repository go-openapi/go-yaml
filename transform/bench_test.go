// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform_test

import (
	"io"
	"testing"

	"github.com/go-openapi/go-yaml/internal/corpus"
	"github.com/go-openapi/go-yaml/internal/scanner"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/transform"
)

// BenchmarkAgainstTheTree reads a document through transform,
// which keeps nothing, and through parser.ParseBytes, which builds the tree.
//
// A transform holds one token, the labels not yet written and whatever the caller keeps.
// A parse holds every node of the document.
// The gap between the two is the saving of the walk.
//
// The third arm is a bare scan, the part that the other two share.
// Each of them scans the document once: transform receives the tokens of the parse through parser.WithTokens.
func BenchmarkAgainstTheTree(b *testing.B) {
	for _, n := range []int{100, 1_000, 10_000} {
		src := []byte(corpus.FlatMap(n))

		b.Run("transform/"+sizeName(n), func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			b.ReportAllocs()
			for b.Loop() {
				if err := transform.Walk(io.Discard, src, transform.Func(transform.Copy)); err != nil {
					b.Fatal(err)
				}
			}
		})

		b.Run("scan/"+sizeName(n), func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			b.ReportAllocs()
			for b.Loop() {
				var sc scanner.Scanner
				sc.Init(src)
				for {
					if _, ok := sc.NextToken(); !ok {
						break
					}
				}
				if err := sc.Err(); err != nil {
					b.Fatal(err)
				}
			}
		})

		b.Run("tree/"+sizeName(n), func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := parser.ParseBytes(src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func sizeName(n int) string {
	switch n {
	case 100:
		return "100keys"
	case 1_000:
		return "1kkeys"
	default:
		return "10kkeys"
	}
}

// BenchmarkSmallDocument walks a document of two lines, where building the parser costs more than the parse.
func BenchmarkSmallDocument(b *testing.B) {
	src := []byte("a: 1\nb: [x, y]\n")
	b.ReportAllocs()
	for b.Loop() {
		if err := transform.Walk(io.Discard, src, transform.Func(transform.Copy)); err != nil {
			b.Fatal(err)
		}
	}
}
