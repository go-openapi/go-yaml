// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/parser"
)

// TestFixedAFlowCollectionKeepsBothOfItsComments renders flow collections with a comment after the opening bracket,
// after the closing one, or both.
//
// MappingNode.StartComment and SequenceNode.StartComment hold the comment after the opening bracket,
// and BaseNode.Comment holds the one after the closing bracket.
// Renderer.flowBlock writes the first after the opening bracket.
func TestFixedAFlowCollectionKeepsBothOfItsComments(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{src: "[ # lead\n  a ]\n", want: "[ # lead\n  a\n]\n"},
		{src: "[ # lead\n  a ] # trail\n", want: "[ # lead\n  a\n] # trail\n"},
		{src: "{ # lead\n  a: 1 }\n", want: "{ # lead\n  a: 1\n}\n"},
		{src: "{ # lead\n  a: 1 } # trail\n", want: "{ # lead\n  a: 1\n} # trail\n"},
		// Only a trailing comment: one line still holds it.
		{src: "[a] # trail\n", want: "[a] # trail\n"},
		{src: "{a: 1} # trail\n", want: "{a: 1} # trail\n"},
	} {
		assertRendersAndSettles(t, tc.src, tc.want)
	}
}

// TestFixedAFlowKeepsTheCommentClosingAKeysLine renders a comment written between a flow key and its ":".
//
// The grouping records the comment against the group that the key opens, not against the key's own token.
// parseFlowMap takes it from there and sets it on the key,
// and Renderer.flowBlock writes it at the end of the entry's line.
func TestFixedAFlowKeepsTheCommentClosingAKeysLine(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{src: "{ \"foo\" # comment\n  :bar }\n", want: "{\n  \"foo\": bar # comment\n}\n"},
		{src: "{ a # before colon\n  : 1 }\n", want: "{\n  a: 1 # before colon\n}\n"},
	} {
		assertRendersAndSettles(t, tc.src, tc.want)
	}
}

// TestFixedACommentAboveAScalarIsWrittenAboveIt checks that a comment above a node on one line stays above it.
//
// A node written on one line ends that line with its Comment.
// setHeadComment sets the comment above such a node on BaseNode.HeadComment,
// and Renderer.withHeadComment writes it above.
// A block mapping or a block sequence uses Comment, which renders above it.
//
// A tag or an anchor may have a comment of its own on that line.
// Two comments on one line would read back as one.
func TestFixedACommentAboveAScalarIsWrittenAboveIt(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{src: "# c1\nfoo\n", want: "# c1\nfoo\n"},
		{src: "k:\n  # c1\n  v\n", want: "k:\n  # c1\n  v\n"},
		// A property standing over the value: the value goes underneath so that
		// the property's own comment keeps the first line to itself.
		{src: "- !foo # c2\n  # c3\n  \"rqSb\" # c4\n", want: "- !foo # c2\n    # c3\n    \"rqSb\" # c4\n"},
		{src: "- &a1 # c2\n  K # c3\n", want: "- &a1 # c2\n    K # c3\n"},
		// A tag on the empty node, with the next entry's comment between them:
		// the comment belongs to the next entry, as with no tag.
		{src: "k: !!null # c10\n# c11\nj: 1 # c12\n", want: "k: !!null # c10\n# c11\nj: 1 # c12\n"},
		{src: "k: !!null # c10\n  # c11\nj: 1\n", want: "k: !!null # c10\n# c11\nj: 1\n"},
		{src: "k: !!str # c10\n  # c11\nj: 1\n", want: "k: !!str # c10\n# c11\nj: 1\n"},
		{src: "k: !!map # c10\n  # c11\nj: 1\n", want: "k: !!map # c10\n# c11\nj: 1\n"},
		{src: "- !!null # c10\n  # c11\n- x\n", want: "- !!null # c10\n# c11\n- x\n"},
		{src: "!!null # c10\n# c11\n", want: "!!null # c10\n# c11\n"},
		// A value under the tag keeps the comment above it.
		{src: "k: !!str # c10\n  # c11\n  x\nj: 1\n", want: "k: !!str # c10\n  # c11\n  x\nj: 1\n"},
	} {
		assertRendersAndSettles(t, tc.src, tc.want)
	}
}

// TestFixedADocumentsTrailingCommentStaysAfterIt checks that the comments closing a document stay below its content.
//
// parseFootComment reads the comments between a directive and the "---" under it, and those under the document's node.
// They go to ast.DocumentNode.FootComment, which the renderer writes below the body.
//
// Set on the body instead, the comment after a root block scalar would move to the header's line.
func TestFixedADocumentsTrailingCommentStaysAfterIt(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{
			src:  "%FOO  bar baz # Should be ignored\n              # with a warning.\n--- \"foo\"\n",
			want: "%FOO bar baz # Should be ignored\n# with a warning.\n---\n\"foo\"\n",
		},
		{src: "|\n  literal\n\n# Comment\n", want: "|\n  literal\n\n# Comment\n"},
		{src: "x\n# note\n", want: "x\n# note\n"},
		{src: "[a]\n# note\n", want: "[a]\n# note\n"},
		{src: "{a: 1}\n# note\n", want: "{a: 1}\n# note\n"},
		{src: "&a |\n  text\n# note\n", want: "&a |\n  text\n# note\n"},
		{src: "| # head\n  text\n# note\n", want: "| # head\n  text\n# note\n"},
		{src: "|2-\n  a\n#c\n", want: "|2-\n  a\n#c\n"},
		{src: "x\n# note\n...\n", want: "x\n# note\n...\n"},
	} {
		assertRendersAndSettles(t, tc.src, tc.want)
	}
}

// assertRendersAndSettles renders src, checks the text against want, and reads
// the result back: a comment count that survives one rendering and not the next
// is still a comment lost.
func assertRendersAndSettles(t *testing.T, src, want string) {
	t.Helper()

	f, err := parser.ParseBytes([]byte(src), parser.WithComments())
	require.NoErrorf(t, err, "%q", src)
	assert.Equalf(t, want, f.String(), "%q", src)

	again, err := parser.ParseBytes([]byte(f.String()), parser.WithComments())
	require.NoErrorf(t, err, "%q renders as %q, which does not parse", src, f.String())
	assert.Equalf(t, f.String(), again.String(), "%q should settle", src)
	assert.Equalf(t, strings.Count(src, "#"), strings.Count(f.String(), "#"),
		"%q renders as %q, which holds a different number of comments", src, f.String())
}
