// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package testintegration_test

import (
	"bytes"
	"testing"

	yamlembed "github.com/go-openapi/conformance-suites/yaml/corpus"
	"github.com/go-openapi/conformance-suites/yaml/yamlgen/yamlbuild"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

type editCase struct {
	name string
	src  []byte
}

// editCases returns the corpus documents holding marker, and the merge shapes.
func editCases(t *testing.T, marker string) []editCase {
	t.Helper()
	_, cases, err := yamlembed.CompactSuite()
	require.NoError(t, err)

	var out []editCase
	for _, c := range cases {
		if c.WellFormed && !c.Opaque && bytes.Contains(c.Src, []byte(marker)) {
			out = append(out, editCase{c.Name, c.Src})
		}
	}
	for _, s := range yamlbuild.MergeShapes() {
		out = append(out, editCase{s.Name, s.Src})
	}

	return out
}

// checkEdit parses each case, edits every document and renders the tree, and checks that ToJSON reads the same value
// from the rendered text as from the source. It returns the cases checked.
func checkEdit(t *testing.T, cases []editCase, edit func(ast.Node) error, left func(*ast.File) bool) int {
	t.Helper()
	opts := []parser.Option{parser.WithMergeKeys()}

	var checked int
	for _, c := range cases {
		want, err := codec.ToJSON(c.src, opts...)
		if err != nil {
			continue
		}
		file, err := parser.ParseBytes(c.src, opts...)
		if err != nil {
			continue
		}
		var failed bool
		for _, doc := range file.Docs {
			if err := edit(doc); err != nil {
				t.Errorf("%s: %v\n%s", c.name, err, c.src)
				failed = true

				break
			}
		}
		if failed {
			continue
		}
		rendered := file.String()
		assert.Falsef(t, left(file), "%s: the edit left its target in\n%s", c.name, rendered)
		got, err := codec.ToJSON([]byte(rendered), opts...)
		if !assert.NoErrorf(t, err, "%s: the edited tree does not parse\n%s\nrendered\n%s", c.name, c.src, rendered) {
			continue
		}
		assert.Equalf(t, decodeJSON(t, want), decodeJSON(t, got), "%s:\n%s\nrendered\n%s", c.name, c.src, rendered)
		checked++
	}

	return checked
}

func TestExpandAliasesKeepsTheCorpusValue(t *testing.T) {
	checked := checkEdit(t, editCases(t, "*"), ast.ExpandAliases, func(f *ast.File) bool {
		return len(ast.FilterFile(ast.AliasType, f)) > 0 || len(ast.FilterFile(ast.AnchorType, f)) > 0
	})
	t.Logf("%d documents with an alias", checked)
	assert.Greater(t, checked, 100)
}

func TestFoldMergesKeepsTheCorpusValue(t *testing.T) {
	checked := checkEdit(t, editCases(t, "<<"), ast.FoldMerges, func(f *ast.File) bool {
		for _, n := range ast.FilterFile(ast.MappingValueType, f) {
			if entry, ok := n.(*ast.MappingValueNode); ok && ast.MergeOf(entry).Verdict == ast.Folds {
				return true
			}
		}

		return false
	})
	t.Logf("%d documents with a merge", checked)
	assert.Greater(t, checked, 10)
}

func TestSortKeysKeepsTheCorpusValue(t *testing.T) {
	sortKeys := func(n ast.Node) error {
		ast.SortKeys(n)

		return nil
	}
	// Sorting the rendered document again moves nothing. The check compares two renders of the second parse, so a
	// render that changes on a second pass for its own reasons does not count as unsorted.
	unsorted := func(f *ast.File) bool {
		again, err := parser.ParseBytes([]byte(f.String()), parser.WithMergeKeys())
		if err != nil {
			return true
		}
		before := again.String()
		for _, doc := range again.Docs {
			ast.SortKeys(doc)
		}

		return again.String() != before
	}
	checked := checkEdit(t, editCases(t, ""), sortKeys, unsorted)
	t.Logf("%d documents", checked)
	assert.Greater(t, checked, 1000)
}
