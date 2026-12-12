// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package codec

import (
	"iter"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/internal/corpus"
	"github.com/go-openapi/go-yaml/internal/parserpool"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
)

// The tests of this file count allocations. The race detector makes sync.Pool drop objects at random, and allocates on
// its own, so the counts hold only without it.

// TestCanEncodeByMarshalerDoesNotBoxAString covers the allocation canEncodeByMarshaler made on every value it was
// asked about: v.Interface() boxes a string into 16 bytes.
func TestCanEncodeByMarshalerDoesNotBoxAString(t *testing.T) {
	e := &Encoder{}
	v := reflect.ValueOf([]string{"key"}).Index(0)
	_ = e.canEncodeByMarshaler(v)

	assert.Zero(t, testing.AllocsPerRun(100, func() { _ = e.canEncodeByMarshaler(v) }))
}

// TestJSONTokensAllocateNothingPerValue holds the token walk to a fixed number
// of allocations on top of its parse, whatever the document's length.
//
// A fresh buffer for every number and a keys slice grown from nothing for every
// mapping made the token walk allocate 166,790 times on golang_source, where
// ToJSON allocates 207. ToJSON is to run on this walk, so an allocation per
// value here is one in every conversion. The parse allocates in proportion to
// the document by itself, so a walk handing its nodes to a visitor that does
// nothing is measured on the same source and taken away. ToJSONTokens takes its
// parser from the pool, so the walk measured takes and returns its own the same way.
func TestJSONTokensAllocateNothingPerValue(t *testing.T) {
	overWalk := func(src []byte) float64 {
		tokens := testing.AllocsPerRun(5, func() {
			s := ToJSONTokens(src)
			for range s.Tokens() {
			}
		})
		walk := testing.AllocsPerRun(5, func() {
			p := parserpool.Take(parser.WithOmitNodePaths(), parser.WithJSONCompatible())
			if _, err := p.Walk(src, discardVisitor{}); err == nil {
				parserpool.Put(p, src)
			}
		})

		return tokens - walk
	}

	for gen := range jsonTokensAllocateNothingPerValueCases() {
		t.Run(gen.name, func(t *testing.T) {
			small := overWalk([]byte(gen.doc(10)))
			large := overWalk([]byte(gen.doc(2000)))
			t.Logf("allocations over the walk: %.0f at 10, %.0f at 2000", small, large)

			// A few frames and a buffer grow once as the document widens; one per
			// value would add thousands.
			assert.LessOrEqualf(t, large-small, 16.0,
				"the token walk allocates %.0f more at 2000 than at 10", large-small)
		})
	}
}

// jsonTokensAllocateNothingPerValueCase holds a generator of documents of n values.
type jsonTokensAllocateNothingPerValueCase struct {
	name string
	doc  func(int) string
}

func jsonTokensAllocateNothingPerValueCases() iter.Seq[jsonTokensAllocateNothingPerValueCase] {
	return slices.Values([]jsonTokensAllocateNothingPerValueCase{
		{"flat mapping", corpus.FlatMap},
		{"flat sequence", corpus.FlatSequence},
		{"nested mappings", corpus.NestedDoc},
		{"numbers, bools and nulls", scalarSequence},
	})
}

// scalarSequence is a block sequence of n entries cycling through an integer, a
// float, a bool and a null, each spelled as JSON spells it.
//
// The corpus generators write strings, which the token walk takes from the node
// and never writes out, so they leave the scalar path unmeasured. A number JSON
// spells differently -- "0x1F" is 31 -- costs its token a string of its own.
func scalarSequence(n int) string {
	spellings := [...]string{"- 12\n", "- 1.5\n", "- true\n", "- null\n"}

	var b strings.Builder
	for i := range n {
		b.WriteString(spellings[i%len(spellings)])
	}

	return b.String()
}

// discardVisitor is handed a walk's nodes and does nothing with them.
type discardVisitor struct{}

func (discardVisitor) Enter(ast.Node, parser.Cursor) error { return nil }

func (discardVisitor) Leave(ast.Node, parser.Closing) error { return nil }
