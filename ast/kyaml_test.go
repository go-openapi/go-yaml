// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml"
	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

func renderKYAML(t *testing.T, doc string, layout ast.Layout, opts ...parser.Option) (string, error) {
	t.Helper()
	file, err := parser.ParseBytes([]byte(doc), opts...)
	require.NoError(t, err)
	var out bytes.Buffer
	err = ast.NewRenderer(ast.WithLayout(layout)).RenderFile(&out, file)

	return out.String(), err
}

// The cases below are where the layout leaves sigs.k8s.io/yaml/kyaml: each time the reference writes a document
// that does not read back, or reads back as something else. internal/testintegration compares the rest byte for byte.
func TestKYAMLWritesNullForAnEmptySequenceEntry(t *testing.T) {
	// The reference writes "[\n  ,\n  1,\n]", which does not parse.
	got, err := renderKYAML(t, "-\n- 1\n", ast.LayoutKYAML)
	require.NoError(t, err)
	assert.Equal(t, "---\n[\n  null,\n  1,\n]\n", got)
	assertReadsAs(t, got, `[null,1]`)
}

func TestKYAMLRejectsACyclicAlias(t *testing.T) {
	// The reference recurses until the stack overflows.
	got, err := renderKYAML(t, "a: &a [*a]\n", ast.LayoutKYAML)
	require.ErrorIs(t, err, ast.ErrKYAML)
	assert.Empty(t, got)
}

func TestKYAMLRejectsACollectionKey(t *testing.T) {
	// The reference writes the key as "", and the document reads back with another key.
	got, err := renderKYAML(t, "? [a]\n: 1\n", ast.LayoutKYAML)
	require.ErrorIs(t, err, ast.ErrKYAML)
	assert.Empty(t, got)
}

func TestKYAMLQuotesANumberKeyPastGoRange(t *testing.T) {
	// The reference quotes a key strconv.ParseInt or strconv.ParseFloat accepts, and leaves bare a number both
	// rejects as out of range, which then reads back as a number. Each key below is a string in the source.
	for name, key := range map[string]string{
		"hex past 64 bits":          "0xFFFFFFFFFFFFFFFFFF",
		"decimal past float range":  "1" + strings.Repeat("0", 320),
		"exponent past float range": "1e400",
		"1.1 binary past 64 bits":   "0b1_" + strings.Repeat("0", 70),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := renderKYAML(t, `"`+key+`": 1`+"\n", ast.LayoutKYAMLCompact)
			require.NoError(t, err)
			assert.Equal(t, "---\n{\""+key+"\": 1}\n", got)
			assertReadsAs(t, got, `{"`+key+`": 1}`)
		})
	}
}

func TestKYAMLRejectsATagOutsideTheCoreSchema(t *testing.T) {
	_, err := renderKYAML(t, "x: !!binary aGk=\n", ast.LayoutKYAML)
	require.ErrorIs(t, err, ast.ErrKYAML)
}

func TestKYAMLWritesAnEmptyMappingValueAsNothing(t *testing.T) {
	got, err := renderKYAML(t, "a:\nb: 1\n", ast.LayoutKYAMLCompact)
	require.NoError(t, err)
	assert.Equal(t, "---\n{a: , b: 1}\n", got)
	assertReadsAs(t, got, `{"a":null,"b":1}`)
}

func TestKYAMLExpandsAMergeUnderWithMergeKeys(t *testing.T) {
	const doc = "base: &b {a: 1, b: 2}\nx:\n  b: 9\n  <<: *b\n  c: 3\n"
	got, err := renderKYAML(t, doc, ast.LayoutKYAMLCompact, parser.WithMergeKeys())
	require.NoError(t, err)
	// The mapping's own keys come first and win; the merged ones follow, as ToJSON writes them.
	assert.Equal(t, "---\n{base: {a: 1, b: 2}, x: {b: 9, c: 3, a: 1}}\n", got)
}

func TestKYAMLWritesABareMergeKeyAsAStringWithoutTheOption(t *testing.T) {
	got, err := renderKYAML(t, "<<: {a: 1}\nb: 2\n", ast.LayoutKYAMLCompact)
	require.NoError(t, err)
	assert.Equal(t, "---\n{\"<<\": {a: 1}, b: 2}\n", got)
}

func TestKYAMLExpandsAnExplicitMergeWithoutTheOption(t *testing.T) {
	got, err := renderKYAML(t, "x:\n  !!merge <<: [{a: 1}, {a: 2, b: 2}]\n  c: 3\n", ast.LayoutKYAMLCompact)
	require.NoError(t, err)
	// An earlier source wins over a later one.
	assert.Equal(t, "---\n{x: {c: 3, a: 1, b: 2}}\n", got)
}

func TestKYAMLLeavesAMergedEntrysCommentsAtTheAnchor(t *testing.T) {
	const doc = "base: &b\n  # about a\n  a: 1 # one\nx:\n  <<: *b\n"
	got, err := renderKYAML(t, doc, ast.LayoutKYAML, parser.WithMergeKeys(), parser.WithComments())
	require.NoError(t, err)
	assert.Equal(t, "---\n{\n  base: {\n    # about a\n    a: 1, # one\n  },\n  x: {\n    a: 1,\n  },\n}\n", got)
}

func TestKYAMLRejectsAMergeIntoItself(t *testing.T) {
	got, err := renderKYAML(t, "a: &a\n  b: 1\n  !!merge <<: *a\n", ast.LayoutKYAML)
	require.ErrorIs(t, err, ast.ErrKYAML)
	assert.Empty(t, got)
}

func TestKYAMLJoinsTheKeyAndValueLineComments(t *testing.T) {
	// The reference returns an error for this document.
	got, err := renderKYAML(t, "a: # c\n  1 # d\n", ast.LayoutKYAML, parser.WithComments())
	require.NoError(t, err)
	assert.Equal(t, "---\n{\n  a: 1, # c # d\n}\n", got)
}

func TestKYAMLKeepsATrailingCommentInsideTheSequence(t *testing.T) {
	// go.yaml.in/yaml/v3 gives "# f" to the sequence after a list of mappings and to the last item after a list
	// of scalars, and the reference writes it after "]" in the first case. This parser gives it to the sequence
	// both times, and the layout writes it before "]" both times.
	got, err := renderKYAML(t, "- a: 1\n- b: 2\n# f\n", ast.LayoutKYAML, parser.WithComments())
	require.NoError(t, err)
	assert.Equal(t, "---\n[\n  {\n    a: 1,\n  },\n  {\n    b: 2,\n  },\n  # f\n]\n", got)
}

func assertReadsAs(t *testing.T, doc, want string) {
	t.Helper()
	got, err := yaml.ToJSON([]byte(doc))
	require.NoError(t, err)
	assert.JSONEq(t, want, string(got))
}

func TestKYAMLStopsAtTheAliasBudget(t *testing.T) {
	file, err := parser.ParseBytes(laughs())
	require.NoError(t, err)

	var out bytes.Buffer
	err = ast.NewRenderer(ast.WithLayout(ast.LayoutKYAML)).RenderFile(&out, file)
	require.ErrorIs(t, err, ast.ErrKYAML)
	require.ErrorIs(t, err, ast.ErrAliasBudget)
	assert.Zero(t, out.Len())
}
