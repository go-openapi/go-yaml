// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlpath

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
)

// TestAReadNodeAnswerKeepsItsPathsAfterLaterReads holds the node ReadNode returns to the paths it was read with,
// after later calls reuse its parser. The walk's path steps live in the parser's slabs, and the next parse refills
// them, so the copy must not point at them.
func TestAReadNodeAnswerKeepsItsPathsAfterLaterReads(t *testing.T) {
	path, err := PathString("$.b")
	require.NoError(t, err)
	node, err := path.ReadNode(bytes.NewReader([]byte("a: 1\nb:\n  c: [x, y]\n  d: {e: f}\n")))
	require.NoError(t, err)
	before := nodePaths(node)
	require.Contains(t, before, "$.b.c[1]")

	for i := range 50 {
		src := fmt.Sprintf("b:\n  other%d: [z, w]\n  more%d: {q: r}\n", i, i)
		_, err := path.ReadNode(bytes.NewReader([]byte(src)))
		require.NoError(t, err)
	}
	assert.Equal(t, before, nodePaths(node))
}

// nodePaths lists the path of every node under node, in walk order.
func nodePaths(node ast.Node) []string {
	var paths []string
	ast.Walk(nodeLister(func(n ast.Node) {
		if !reflect.ValueOf(n).IsNil() {
			paths = append(paths, n.GetPath())
		}
	}), node)

	return paths
}

// BenchmarkReadNodeSmallDocument reads one scalar out of a document of two lines, where building the parser costs
// more than the parse.
func BenchmarkReadNodeSmallDocument(b *testing.B) {
	src := []byte("a: 1\nb: [x, y]\n")
	path, err := PathString("$.b[1]")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := path.ReadNode(bytes.NewReader(src)); err != nil {
			b.Fatal(err)
		}
	}
}
