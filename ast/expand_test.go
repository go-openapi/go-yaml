// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/internal/yamltestsuite"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

func expandAll(t *testing.T, file *ast.File) error {
	t.Helper()
	for _, doc := range file.Docs {
		if err := ast.ExpandAliases(doc); err != nil {
			return err
		}
	}

	return nil
}

func TestExpandAliasesCopiesEachTarget(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{"mapping", "a: &x {b: 1}\nc: *x\n", "a: {b: 1}\nc: {b: 1}\n"},
		{"scalar", "a: &x v\nc: [*x, *x]\n", "a: v\nc: [v, v]\n"},
		{"key", "x: &k name\n*k : 2\n", "x: name\nname: 2\n"},
		{"nested anchor", "a: &x {b: &y 1, c: *y}\nd: *x\n", "a: {b: 1, c: 1}\nd: {b: 1, c: 1}\n"},
		{"tagged", "a: &x !!str 1\nb: *x\n", "a: !!str 1\nb: !!str 1\n"},
		{"anchor comment", "a: &x # c\n  b: 1\nd: *x\n", "a: # c\n  b: 1\nd:\n  b: 1\n"},
		{"sequence", "- &x # c\n  b: 1\n- *x\n", "- # c\n  b: 1\n- b: 1\n"},
		{"inner comment kept", "a: &x\n  b: 1 # c\nd: *x\n", "a:\n  b: 1 # c\nd:\n  b: 1 # c\n"},
		{"implicit null in flow", "[a, &x , *x]\n", "[a, null, null]\n"},
		{"block literal as a key", "a: &k |-\n  x\n*k : 2\n", "a: |-\n  x\n? |-\n  x\n: 2\n"},
		{"block mapping in flow", "a: &x\n  b: 1\n  c: 2\nd: [*x]\n", "a:\n  b: 1\n  c: 2\nd: [{b: 1, c: 2}]\n"},
		{"scalar comment", "a: &x v # c\nb: *x # d\nc: *x\n", "a: v # c\nb: v # d\nc: v\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.doc), parser.WithComments())
			require.NoError(t, err)
			require.NoError(t, expandAll(t, file))

			assert.Equal(t, tc.want, file.String())
		})
	}
}

func TestExpandAliasesGivesEachAliasItsOwnCopy(t *testing.T) {
	file, err := parser.ParseBytes([]byte("a: &x {b: 1}\nc: *x\n"))
	require.NoError(t, err)
	require.NoError(t, expandAll(t, file))

	body, ok := file.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)
	assert.NotSame(t, body.Values[0].Value, body.Values[1].Value)
}

func TestExpandAliasesKeepsAMergeAMerge(t *testing.T) {
	const doc = "base: &b {a: 1}\nx:\n  <<: *b\n  c: 2\n"
	file, err := parser.ParseBytes([]byte(doc), parser.WithMergeKeys())
	require.NoError(t, err)
	require.NoError(t, expandAll(t, file))

	assert.Equal(t, "base: {a: 1}\nx:\n  <<: {a: 1}\n  c: 2\n", file.String())
	body, ok := file.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)
	x, ok := body.Values[1].Value.(*ast.MappingNode)
	require.True(t, ok)
	assert.Equal(t, ast.Folds, ast.MergeOf(x.Values[0]).Verdict)
}

func TestExpandAliasesRejectsACycle(t *testing.T) {
	file, err := parser.ParseBytes([]byte("a: &x [1, *x]\n"))
	require.NoError(t, err)

	require.ErrorIs(t, expandAll(t, file), ast.ErrAliasCycle)
}

// laughs returns nine levels of aliases, each naming the one above ten times: a billion scalars in 400 bytes.
func laughs() []byte {
	var doc strings.Builder
	doc.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i <= 9; i++ {
		prev := fmt.Sprintf("*a%d", i-1)
		fmt.Fprintf(&doc, "a%d: &a%d [%s%s]\n", i, i, strings.Repeat(prev+", ", 9), prev)
	}

	return []byte(doc.String())
}

func TestExpandAliasesStopsAtTheBudget(t *testing.T) {
	file, err := parser.ParseBytes(laughs())
	require.NoError(t, err)

	require.ErrorIs(t, expandAll(t, file), ast.ErrAliasBudget)
}

func TestExpandAliasesRejectsAnAliasWithNoTarget(t *testing.T) {
	alias := ast.Alias(token.New("*", "*", token.Position{}))
	alias.Value = ast.String(token.New("x", "x", token.Position{}))
	seq := ast.Sequence(token.New("[", "[", token.Position{}), true)
	seq.Values = append(seq.Values, alias)

	require.Error(t, ast.ExpandAliases(seq))
}

// Over the YAML test suite, every document holding an alias converts to the same JSON once expanded and rendered.
func TestExpandAliasesKeepsTheValue(t *testing.T) {
	suites, err := yamltestsuite.TestSuites()
	require.NoError(t, err)

	var checked int
	for _, suite := range suites {
		if suite.Error || !bytes.Contains(suite.InYAML, []byte("*")) {
			continue
		}
		want, err := codec.ToJSON(suite.InYAML)
		if err != nil {
			continue
		}
		file, err := parser.ParseBytes(suite.InYAML)
		if err != nil {
			continue
		}
		if err := expandAll(t, file); err != nil {
			t.Errorf("%s: %v", suite.Name, err)

			continue
		}
		for _, doc := range file.Docs {
			var left propertyFinder
			ast.Walk(&left, doc)
			assert.Zerof(t, left, "%s: %d anchors or aliases are left", suite.Name, int(left))
		}
		rendered := file.String()
		got, err := codec.ToJSON([]byte(rendered))
		if !assert.NoErrorf(t, err, "%s: the expansion does not parse\n%s", suite.Name, rendered) {
			continue
		}
		assert.JSONEqf(t, string(want), string(got), "%s:\n%s\nexpanded to\n%s", suite.Name, suite.InYAML, rendered)
		checked++
	}
	t.Logf("%d documents with an alias", checked)
	assert.GreaterOrEqual(t, checked, 20)
}

// propertyFinder counts the anchors and aliases a walk meets.
type propertyFinder int

func (f *propertyFinder) Visit(n ast.Node) ast.Visitor {
	switch n.(type) {
	case *ast.AnchorNode, *ast.AliasNode:
		*f++
	}

	return f
}
