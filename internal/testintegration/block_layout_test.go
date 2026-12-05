// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package testintegration_test

import (
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// TestLayoutBlockKeepsTheCorpusValue renders every corpus document with LayoutBlock. The output converts to the
// same JSON as the source, holds no flow collection with entries outside a key, and holds the same comments as the
// default render of the same tree.
func TestLayoutBlockKeepsTheCorpusValue(t *testing.T) {
	opts := []parser.Option{parser.WithMergeKeys(), parser.WithComments()}
	block := ast.NewRenderer(ast.WithLayout(ast.LayoutBlock))
	plain := ast.NewRenderer()

	var checked, withFlow, withFlowComments int
	for _, c := range editCases(t, "") {
		want, err := codec.ToJSON(c.src, opts...)
		if err != nil {
			continue
		}
		file, err := parser.ParseBytes(c.src, opts...)
		if err != nil {
			continue
		}
		if flowEntries(file) > 0 {
			withFlow++
			if len(comments(t, plain.File(file))) > 0 {
				withFlowComments++
			}
		}
		rendered := block.File(file)
		assert.ElementsMatchf(t, comments(t, plain.File(file)), comments(t, rendered),
			"%s: the comments differ from the default render\n%s\nrendered\n%s", c.name, plain.File(file), rendered)
		got, err := codec.ToJSON([]byte(rendered), opts...)
		if !assert.NoErrorf(t, err, "%s: the block render does not parse\n%s\nrendered\n%s", c.name, c.src, rendered) {
			continue
		}
		assert.Equalf(t, decodeJSON(t, want), decodeJSON(t, got), "%s:\n%s\nrendered\n%s", c.name, c.src, rendered)

		again, err := parser.ParseBytes([]byte(rendered), opts...)
		if assert.NoError(t, err) {
			assert.Zerof(t, flowEntries(again), "%s: flow collections left\n%s", c.name, rendered)
		}
		checked++
	}
	t.Logf("%d documents, %d with a flow collection, %d of them with comments", checked, withFlow, withFlowComments)
	assert.Greater(t, withFlow, 100)
	assert.Positive(t, withFlowComments)
}

// flowEntries counts the flow collections of f that hold entries and stand outside a key.
func flowEntries(f *ast.File) int {
	var n int
	for _, doc := range f.Docs {
		ast.Walk(flowCounter{&n}, doc)
	}

	return n
}

type flowCounter struct{ n *int }

func (c flowCounter) Visit(node ast.Node) ast.Visitor {
	switch node := node.(type) {
	case *ast.MappingKeyNode:
		return nil
	case *ast.MappingValueNode:
		// A collection used as a key stays in flow style: walk the value alone.
		ast.Walk(c, node.Value)

		return nil
	case *ast.MappingNode:
		if node.IsFlowStyle && len(node.Values) > 0 {
			*c.n++
		}
	case *ast.SequenceNode:
		if node.IsFlowStyle && len(node.Values) > 0 {
			*c.n++
		}
	}

	return c
}

// comments returns the text of every comment in src, or nil where src does not parse.
func comments(t *testing.T, src string) []string {
	t.Helper()

	var texts []string
	_, err := parser.ParseBytes([]byte(src), parser.WithMergeKeys(), parser.WithTokens(func(tk token.Token) {
		if tk.Type == token.CommentType {
			texts = append(texts, strings.TrimSpace(tk.Value))
		}
	}))
	if err != nil {
		return nil
	}

	return texts
}
