// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"iter"
	"slices"
	"testing"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestWithParserOptionsReachesTheParser checks
// that a parser option passed through WithParserOptions applies to a decode.
//
// parser.WithYAMLVersion selects the schema that resolves a plain scalar.
// Without the option, only a "%YAML" directive in the document can select 1.1.
func TestWithParserOptionsReachesTheParser(t *testing.T) {
	t.Run("the version selects the schema", func(t *testing.T) {
		for tc := range withParserOptionsVersionCases() {
			t.Run(tc.name, func(t *testing.T) {
				var got map[string]any
				require.NoError(t, codec.Unmarshal([]byte(tc.src), &got,
					codec.WithParserOptions(parser.WithYAMLVersion(tc.version))))
				assert.Equal(t, tc.want, got["a"])
			})
		}
	})

	t.Run("both decode paths honor it", func(t *testing.T) {
		// Both destinations must take the parser options.
		// The next subtest covers a struct.
		var walked any
		require.NoError(t, codec.Unmarshal([]byte("a: yes\n"), &walked,
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML11))))
		assert.Equal(t, map[string]any{"a": true}, walked, "the walking path")

		var treed map[string]any
		require.NoError(t, codec.Unmarshal([]byte("a: yes\n"), &treed,
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML11))))
		assert.Equal(t, map[string]any{"a": true}, treed, "the gathering path")
	})

	t.Run("a struct decode honors it", func(t *testing.T) {
		// A struct decode walks the source into the Go type, and its parser must take the same options:
		// WithYAMLVersion, WithMergeKeys and WithAnchors.
		for tc := range withParserOptionsStructCases() {
			t.Run(tc.name, func(t *testing.T) {
				var got withParserOptionsTarget
				require.NoError(t, codec.Unmarshal([]byte(tc.src), &got, codec.WithParserOptions(tc.opt)))
				assert.Equal(t, tc.want, got)
			})
		}
	})

	t.Run("without it the default reading stands", func(t *testing.T) {
		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte("a: yes\n"), &got))
		assert.Equal(t, "yes", got["a"], "the core schema, as before")
	})

	t.Run("a document's own directive still works", func(t *testing.T) {
		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte("%YAML 1.1\n---\na: yes\n"), &got))
		assert.Equal(t, true, got["a"])
	})

	t.Run("applied in order, so the last one setting a field wins", func(t *testing.T) {
		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte("a: yes\n"), &got,
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML12)),
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML11))))
		assert.Equal(t, true, got["a"], "the second call wins")
	})

	t.Run("it sits beside the options a decode option asks for", func(t *testing.T) {
		// AllowDuplicateMapKey turns the parser's duplicate check off, and the
		// version comes through at the same time.
		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte("a: yes\na: no\n"), &got,
			codec.AllowDuplicateMapKey(),
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML11))))
		assert.Equal(t, map[string]any{"a": false}, got, "the repeat is allowed and 1.1 reads both")
	})
}

// withParserOptionsVersionCase holds a document, a YAML version, and the value it reads as.
type withParserOptionsVersionCase struct {
	name    string
	src     string
	version parser.YAMLVersion
	want    any
}

func withParserOptionsVersionCases() iter.Seq[withParserOptionsVersionCase] {
	return slices.Values([]withParserOptionsVersionCase{
		// 1.1 reads the legacy booleans and 1.2's core schema does not.
		{"1.1 reads yes", "a: yes\n", parser.YAML11, true},
		{"1.2 reads the text", "a: yes\n", parser.YAML12, "yes"},
		// 1.1 has no "0o" prefix, so the core spelling is a string there.
		{"1.1 leaves 0o17 alone", "a: 0o17\n", parser.YAML11, "0o17"},
		{"1.2 reads 0o17", "a: 0o17\n", parser.YAML12, uint64(15)},
	})
}

// withParserOptionsStructCase holds a document, a parser option, and the struct it decodes into.
type withParserOptionsStructCase struct {
	name string
	src  string
	opt  parser.Option
	want withParserOptionsTarget
}

// withParserOptionsTarget is the struct a withParserOptionsStructCase decodes into.
type withParserOptionsTarget struct {
	I int
	N map[string]any
	S string
}

func withParserOptionsStructCases() iter.Seq[withParserOptionsStructCase] {
	return slices.Values([]withParserOptionsStructCase{
		{"1.1 reads 010 in octal", "i: 010\n", parser.WithYAMLVersion(parser.YAML11), withParserOptionsTarget{I: 8}},
		{
			"WithMergeKeys merges",
			"n: {<<: {a: 1}}\n", parser.WithMergeKeys(),
			withParserOptionsTarget{N: map[string]any{"a": uint64(1)}},
		},
		{
			"WithAnchors resolves an alias",
			"s: *x\n", parser.WithAnchors(map[string]ast.Node{"x": &ast.StringNode{Value: "given"}}),
			withParserOptionsTarget{S: "given"},
		},
	})
}

// TestADeclaredAnchorReachesTheWalk holds an alias to an anchor passed with parser.WithAnchors to the value the
// anchor names, when the document is read by walking.
//
// The walk passes the nodes of the stream only, so it has to look up a declared anchor among those WithAnchors passed.
// The parser, ToJSON and the tree decoder accept such an alias too.
func TestADeclaredAnchorReachesTheWalk(t *testing.T) {
	declared, err := parser.ParseBytes([]byte("base: &x {k: v}\nname: &n given\n"))
	require.NoError(t, err)
	anchors := declared.Docs[0].Anchors

	const src = "a: *x\nb: *x\nc: *n\n"
	want := map[string]any{"a": map[string]any{"k": "v"}, "b": map[string]any{"k": "v"}, "c": "given"}

	decode := func(t *testing.T, opts ...codec.DecodeOption) map[string]any {
		t.Helper()
		var got any
		opts = append(opts, codec.WithParserOptions(parser.WithAnchors(anchors)))
		require.NoError(t, codec.Unmarshal([]byte(src), &got, opts...))
		require.Equal(t, want, got)
		m, ok := got.(map[string]any)
		require.True(t, ok)

		return m
	}

	t.Run("each alias is its own value by default", func(t *testing.T) {
		got := decode(t)
		got["a"].(map[string]any)["k"] = "changed"
		assert.Equal(t, "v", got["b"].(map[string]any)["k"])
	})

	t.Run("ShareAliases shares one value", func(t *testing.T) {
		got := decode(t, codec.ShareAliases())
		got["a"].(map[string]any)["k"] = "changed"
		assert.Equal(t, "changed", got["b"].(map[string]any)["k"])
	})

	t.Run("the document's own anchor hides the declared one", func(t *testing.T) {
		docs := decodeStream(t, "own: &x 1\na: *x\n", codec.WithParserOptions(parser.WithAnchors(anchors)))
		assert.Equal(t, map[string]any{"own": uint64(1), "a": uint64(1)}, docs[0])
	})

	t.Run("every document of the stream reaches it", func(t *testing.T) {
		docs := decodeStream(t, "a: *n\n---\nb: *n\n", codec.WithParserOptions(parser.WithAnchors(anchors)))
		assert.Equal(t, []any{map[string]any{"a": "given"}, map[string]any{"b": "given"}}, docs)
	})
}
