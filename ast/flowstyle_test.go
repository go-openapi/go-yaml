// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// TestSetIsFlowStyleReachesUnderAnchorsAndTags sets flow style on a parsed collection and requires every collection
// under it to turn flow, including one standing under an anchor or a tag.
func TestSetIsFlowStyleReachesUnderAnchorsAndTags(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		src  string
		want string
	}{
		{src: "a:\n  b: 1\n  c: [2]\n", want: "{a: {b: 1, c: [2]}}\n"},
		{src: "a: &x\n  b: 1\n", want: "{a: &x {b: 1}}\n"},
		{src: "a: !!map\n  b: 1\n", want: "{a: !!map {b: 1}}\n"},
		{src: "a: &x !!map\n  b: 1\n", want: "{a: &x !!map {b: 1}}\n"},
		{src: "- &x\n  b: 1\n", want: "[&x {b: 1}]\n"},
		{src: "- !!seq\n  - 1\n", want: "[!!seq [1]]\n"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			t.Parallel()

			file, err := parser.ParseBytes([]byte(tc.src))
			require.NoError(t, err)
			switch body := file.Docs[0].Body.(type) {
			case *ast.MappingNode:
				body.SetIsFlowStyle(true)
			case *ast.SequenceNode:
				body.SetIsFlowStyle(true)
			default:
				require.Failf(t, "unexpected body", "%T", body)
			}

			got := file.String()
			assert.Equal(t, tc.want, got)
			_, err = parser.ParseBytes([]byte(got))
			require.NoError(t, err, "the flow rendering reads back")
		})
	}
}

// TestFlowStyleQuotesAFlowIndicator writes a string holding a flow indicator into a flow collection and reads it
// back.
//
// A plain scalar ends at ',' inside "[...]" and "{...}", and '[' or '{' opens a collection there.
// [ast.Text] quotes for a block context, and a parsed block scalar may be plain, so the renderer adds the quotes.
// Without them, "a, b" in a sequence switched to flow would render as "[a, b]" and read back as two values.
func TestFlowStyleQuotesAFlowIndicator(t *testing.T) {
	t.Parallel()

	built := []string{
		"a, b", "a,b", "{x}", "x}", "[a", "a]", "a{b}", "a[b]", `a "b" {c}, d`,
		"a:b", "a:", "a #b", "plain",
	}
	// Each of these is plain in a block sequence, "- " followed by it.
	parsed := []string{"a, b", "a,b", "x}", "a]", "a{b}", "a[b]", "a:b", "plain"}

	render := func(t *testing.T, n ast.Node) any {
		t.Helper()

		var out bytes.Buffer
		require.NoError(t, ast.NewRenderer().Render(&out, n))
		var got any
		require.NoErrorf(t, codec.Unmarshal(out.Bytes(), &got), "rendered: %s", out.String())

		return got
	}

	for _, s := range built {
		t.Run("built "+s, func(t *testing.T) {
			t.Parallel()

			seq := ast.Seq(ast.Text(s), ast.Text("z"))
			seq.SetIsFlowStyle(true)
			assert.Equal(t, []any{s, "z"}, render(t, seq), "a value of a flow sequence")

			value := ast.Map(ast.Entry("k", ast.Text(s)))
			value.SetIsFlowStyle(true)
			assert.Equal(t, map[string]any{"k": s}, render(t, value), "a value of a flow mapping")

			key := ast.Map(ast.Entry(s, ast.Text("v")), ast.Entry("z", ast.Text("w")))
			key.SetIsFlowStyle(true)
			assert.Equal(t, map[string]any{s: "v", "z": "w"}, render(t, key), "a key of a flow mapping")

			// Inserted into a flow sequence of a parsed document, the entry is written by Renderer.VerbatimFile.
			const src = "[q]\n"
			file, err := parser.ParseBytes([]byte(src))
			require.NoError(t, err)
			flow, isSeq := file.Docs[0].Body.(*ast.SequenceNode)
			require.True(t, isSeq)
			require.NoError(t, flow.Insert(1, ast.Text(s)))
			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(src))).VerbatimFile(&out, file))
			var got any
			require.NoErrorf(t, codec.Unmarshal(out.Bytes(), &got), "rendered: %s", out.String())
			assert.Equal(t, []any{"q", s}, got, "inserted into a parsed flow sequence")
		})
	}

	for _, s := range parsed {
		t.Run("parsed "+s, func(t *testing.T) {
			t.Parallel()

			file, err := parser.ParseBytes([]byte("- " + s + "\n- z\n"))
			require.NoError(t, err)
			seq, isSeq := file.Docs[0].Body.(*ast.SequenceNode)
			require.True(t, isSeq)
			seq.SetIsFlowStyle(true)
			assert.Equal(t, []any{s, "z"}, render(t, seq))
		})
	}
}
