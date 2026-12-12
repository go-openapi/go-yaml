// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package ast_test

import (
	"bytes"
	"testing"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// The tests of this file count allocations. The race detector makes sync.Pool drop objects at random, and allocates on
// its own, so the counts hold only without it.

// TestFixedACloneOfANestedSequenceSharesEachEntrysValue clones block sequences nested 10 and 20 deep, parsed with
// comments, so each sequence carries Entries beside Values.
//
// An entry holds the same node as Values does at its index. Clone cloned it twice, so each level doubled the work
// and the copy held two different nodes for one value: keeping the root of the 3.8 MB golang_source workload
// with WithComments ran past 11 GB.
func TestFixedACloneOfANestedSequenceSharesEachEntrysValue(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	nested := func(depth int) ast.Node {
		var src bytes.Buffer
		for i := range depth {
			src.WriteString(string(bytes.Repeat([]byte("  "), i)) + "-\n")
		}
		src.WriteString(string(bytes.Repeat([]byte("  "), depth)) + "- leaf\n")
		file, err := parser.ParseBytes(src.Bytes(), parser.WithComments())
		require.NoError(t, err)

		return file.Docs[0].Body
	}

	shallow, deep := nested(10), nested(20)
	cloned, ok := ast.Clone(deep).(*ast.SequenceNode)
	require.True(t, ok)
	require.Len(t, cloned.Entries, 1)
	assert.Same(t, cloned.Values[0], cloned.Entries[0].Value, "the copy's entry holds the copy's value")
	assert.NotSame(t, deep.(*ast.SequenceNode).Values[0], cloned.Values[0], "the copy holds a node of its own")
	assert.Equal(t, deep.String(), cloned.String())

	shallowAllocs := testing.AllocsPerRun(5, func() { ast.Clone(shallow) })
	deepAllocs := testing.AllocsPerRun(5, func() { ast.Clone(deep) })
	assert.Less(t, deepAllocs, 3*shallowAllocs, "twice as deep costs about twice the allocations: %v and %v", shallowAllocs, deepAllocs)
}

// Building a number node reads nothing: the text is converted only when a
// caller asks for the value.
func TestNumberNodeDefersItsConversion(t *testing.T) {
	tk := token.New("1234567890", "1234567890", token.Position{})

	allocs := testing.AllocsPerRun(200, func() {
		intSink = ast.Integer(tk)
	})
	assert.Zerof(t, allocs-1, "ast.Integer allocated %.1f times, where only the node itself should", allocs)
}

var intSink *ast.IntegerNode
