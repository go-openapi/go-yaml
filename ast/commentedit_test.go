// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// TestFixedACommentEditedOnAParsedNodeIsRendered checks that both renderers write an edited comment.
//
// CommentNode.Replace and CommentNode.Remove record the edit beside the comment's token, and keep the token.
// Renderer.VerbatimFile reads the token's offsets to take the old text out of the source.
// It lays out a comment that the caller added.
func TestFixedACommentEditedOnAParsedNodeIsRendered(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		edit            func(*ast.MappingNode)
	}{{
		name: "remove a comment beside a value",
		src:  "a: 1 # old\nb: 2\n",
		want: "a: 1\nb: 2\n",
		edit: func(m *ast.MappingNode) { m.Values[0].Value.GetComment().Remove() },
	}, {
		name: "replace a comment beside a value",
		src:  "a: 1 # old\nb: 2\n",
		want: "a: 1 # new\nb: 2\n",
		edit: func(m *ast.MappingNode) { require.NoError(t, m.Values[0].Value.GetComment().Replace(" new")) },
	}, {
		name: "remove a head comment, and the line it owns",
		src:  "# head\na: 1\nb: 2\n",
		want: "a: 1\nb: 2\n",
		edit: func(m *ast.MappingNode) { m.Values[0].Comment.Remove() },
	}, {
		name: "replace a head comment",
		src:  "# head\na: 1\nb: 2\n",
		want: "# other\na: 1\nb: 2\n",
		edit: func(m *ast.MappingNode) { require.NoError(t, m.Values[0].Comment.Replace(" other")) },
	}, {
		name: "remove one line of a head comment",
		src:  "# one\n# two\na: 1\n",
		want: "# two\na: 1\n",
		edit: func(m *ast.MappingNode) { m.Values[0].Comment.Comments[0].Remove() },
	}, {
		name: "add a comment beside a value",
		src:  "a: 1\nb: 2\n",
		want: "a: 1 # added\nb: 2\n",
		edit: func(m *ast.MappingNode) { require.NoError(t, m.Values[0].Value.SetComment(comment(" added"))) },
	}, {
		name: "add a head comment above an entry",
		src:  "a: 1\nb: 2\n",
		want: "a: 1\n# above b\nb: 2\n",
		edit: func(m *ast.MappingNode) { require.NoError(t, m.Values[1].SetComment(comment(" above b"))) },
	}, {
		name: "an added head comment keeps the indentation",
		src:  "k:\n  a: 1\n  b: 2\n",
		want: "k:\n  a: 1\n  # above b\n  b: 2\n",
		edit: func(m *ast.MappingNode) {
			inner, ok := m.Values[0].Value.(*ast.MappingNode)
			require.True(t, ok)
			require.NoError(t, inner.Values[1].SetComment(comment(" above b")))
		},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoErrorf(t, err, "%q", tc.src)
			mapping, ok := file.Docs[0].Body.(*ast.MappingNode)
			require.True(t, ok)
			tc.edit(mapping)

			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(tc.src))).VerbatimFile(&out, file))

			assert.Equalf(t, tc.want, out.String(), "verbatim: %q", tc.src)
			assert.Equalf(t, tc.want, file.String(), "the two renderings say the same: %q", tc.src)

			_, err = parser.ParseBytes(out.Bytes(), parser.WithComments())
			assert.NoErrorf(t, err, "%q renders as %q, which does not parse", tc.src, out.String())
		})
	}
}

// TestACommentTheDocumentWroteIsNotAssignedOver checks when Node.SetComment returns an error.
//
// SetComment rejects a group or a nil that would replace a comment from the document,
// because only that comment's tokens record which bytes of the source it covers.
// It accepts a comment where the document has none.
func TestACommentTheDocumentWroteIsNotAssignedOver(t *testing.T) {
	const src = "a: 1 # old\nb: 2\n"

	file, err := parser.ParseBytes([]byte(src), parser.WithComments())
	require.NoError(t, err)
	mapping, ok := file.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok)

	assert.Error(t, mapping.Values[0].Value.SetComment(nil), "assigning nothing over a written comment")
	assert.Error(t, mapping.Values[0].Value.SetComment(comment(" new")), "assigning a group over a written comment")
	assert.NoError(t, mapping.Values[1].Value.SetComment(comment(" fresh")), "adding one where the document wrote none")

	t.Run("and a break in a replacement is rejected", func(t *testing.T) {
		assert.Error(t, mapping.Values[0].Value.GetComment().Replace(" one\n# two"))
	})
}

// TestEditingEveryCommentOfTheCorpus removes, and then replaces, every comment
// of every document the parser accepts, and reads the result back.
//
// It is the census for the edit: a slot the walk does not reach keeps its
// comment, so removing every comment and finding one left says which slot was
// missed. Replacing counts instead, since a replacement stands where the comment
// stood.
func TestEditingEveryCommentOfTheCorpus(t *testing.T) {
	t.Parallel()

	var tested, leftBehind, lostOnReplace, unreadable int
	var names []string
	note := func(name string) {
		if len(names) < 8 {
			names = append(names, name)
		}
	}

	for _, src := range renderSources(t) {
		before := commentTokensIn(src.text)
		if before == 0 {
			continue
		}
		if _, err := parser.ParseBytes([]byte(src.text), parser.WithComments()); err != nil {
			continue
		}
		tested++

		removed, normalized := renderEdited(t, src.text, func(c *ast.CommentNode) { c.Remove() })
		if commentTokensIn(removed) != 0 || commentTokensIn(normalized) != 0 {
			leftBehind++
			note(src.name)
		}
		if _, err := parser.ParseBytes([]byte(removed), parser.WithComments()); err != nil {
			unreadable++
			note(src.name)
		}

		replaced, normalized := renderEdited(t, src.text, func(c *ast.CommentNode) { _ = c.Replace(" x") })
		if commentTokensIn(replaced) != before || commentTokensIn(normalized) != before {
			lostOnReplace++
			note(src.name)
		}
	}

	require.Positive(t, tested)
	t.Logf("edited the comments of %d documents: %d kept one through a removal, %d changed count through a replacement, %d no longer parse",
		tested, leftBehind, lostOnReplace, unreadable)

	require.Zerof(t, leftBehind, "%d documents kept a comment after every one was removed: %v", leftBehind, names)
	require.Zerof(t, lostOnReplace, "%d documents hold a different number of comments after every one was replaced: %v", lostOnReplace, names)
	require.Zerof(t, unreadable, "%d documents no longer parse once their comments are removed: %v", unreadable, names)
}

// TestFixedAnAddedCommentDoesNotBreakTheLineItLandsOn checks where VerbatimFile writes an added comment.
//
// The end of the node is not always the end of its line.
// "{a: 1}" closes with a bracket, "a: 1" continues with the value when the comment is on the key,
// and the line of a block scalar is its "|" header, with the content below.
// Written right after the node, the comment would give "{a: 1 # c}",
// which does not parse, or "a # c: 1", which parses as another document.
//
// verbatimWriter.applyEdits writes the comment at the end of the line where the node's text closes.
// When a node runs through that line end, or the line already ends on a comment, the comment goes above the node.
// When it cannot go there either, the rendering returns an error.
func TestFixedAnAddedCommentDoesNotBreakTheLineItLandsOn(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		at              func(*ast.File) ast.Node
	}{{
		name: "a flow mapping's value",
		src:  "{a: 1}\n",
		want: "{a: 1} # c\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.MappingNode).Values[0].Value },
	}, {
		name: "a flow sequence's value",
		src:  "[1, 2]\n",
		want: "[1, 2] # c\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.SequenceNode).Values[0] },
	}, {
		name: "a mapping key",
		src:  "a: 1\n",
		want: "a: 1 # c\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.MappingNode).Values[0].Key },
	}, {
		name: "a block scalar, on its header",
		src:  "a: |\n  text\n",
		want: "a: | # c\n  text\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.MappingNode).Values[0].Value },
	}, {
		name: "a block sequence's value",
		src:  "- 1\n- 2\n",
		want: "- 1 # c\n- 2\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.SequenceNode).Values[0] },
	}, {
		name: "a block mapping's value",
		src:  "a: 1\nb: 2\n",
		want: "a: 1 # c\nb: 2\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.MappingNode).Values[0].Value },
	}, {
		name: "a line that already ends on a comment: above, not refused",
		src:  "a: 1 # old\nb: 2\n",
		want: "# c\na: 1 # old\nb: 2\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.MappingNode).Values[0].Key },
	}, {
		name: "a key whose value runs over two lines",
		src:  "a: one\n  two\nb: 2\n",
		want: "# c\na: one\n  two\nb: 2\n",
		at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.MappingNode).Values[0].Key },
	}} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoErrorf(t, err, "%q", tc.src)

			var before any
			require.NoError(t, codec.Unmarshal([]byte(tc.src), &before))
			require.NoError(t, tc.at(file).SetComment(comment(" c")))

			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(tc.src))).VerbatimFile(&out, file))
			assert.Equal(t, tc.want, out.String())

			var after any
			require.NoErrorf(t, codec.Unmarshal(out.Bytes(), &after),
				"%q renders as %q, which does not parse", tc.src, out.String())
			assert.Equalf(t, before, after, "%q renders as %q, which says something else", tc.src, out.String())
			assert.Equalf(t, commentTokensIn(tc.src)+1, commentTokensIn(out.String()),
				"%q renders as %q", tc.src, out.String())
		})
	}

	t.Run("and a document written with \\r keeps its own line break", func(t *testing.T) {
		// "\r" ends a line too.
		// A scan for "\n" alone would place the comment at the end of the document, which may be inside a block scalar.
		const src = "a: 1\rb: 2\r"

		file, err := parser.ParseBytes([]byte(src), parser.WithComments())
		require.NoError(t, err)
		require.NoError(t, file.Docs[0].Body.(*ast.MappingNode).Values[0].Value.SetComment(comment(" c")))

		var out bytes.Buffer
		require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(src))).VerbatimFile(&out, file))
		assert.Equal(t, "a: 1 # c\rb: 2\r", out.String())
	})

	t.Run("and a comment that cannot be placed is refused, never dropped", func(t *testing.T) {
		// An added comment is written or reported, never dropped without an error.
		// SetComment returns the error for a node that the document did not write.
		// The rendering returns it where the source has no room for the comment.
		for _, tc := range []struct {
			name, src string
			at        func(*ast.File) ast.Node
		}{{
			name: "a null the document did not write",
			src:  "- \n- 1\n",
			at:   func(f *ast.File) ast.Node { return f.Docs[0].Body.(*ast.SequenceNode).Values[0] },
		}, {
			name: "a comment group standing where a node would",
			src:  "# c\n...\n",
			at:   func(f *ast.File) ast.Node { return f.Docs[0].Body },
		}} {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Errorf(t, tc.at(file).SetComment(comment(" c")), "%s: %q", tc.name, tc.src)
		}
	})

	t.Run("and a comment with nowhere to go fails the rendering", func(t *testing.T) {
		// The scalar begins partway along its line and runs over the next, so
		// there is no end of line to close and no start of one to stand above.
		const src = "a: one\n  two\nb: 2\n"

		file, err := parser.ParseBytes([]byte(src), parser.WithComments())
		require.NoError(t, err)
		require.NoError(t, file.Docs[0].Body.(*ast.MappingNode).Values[0].Value.SetComment(comment(" c")))

		var out bytes.Buffer
		assert.Error(t, ast.NewRenderer(ast.WithSource([]byte(src))).VerbatimFile(&out, file))
	})
}

// TestFixedARemovedHeadCommentDoesNotLeaveItsLine checks that removing a head comment removes its line,
// and keeps the blank line above it.
//
// CommentNode.Remove leaves an empty group in SequenceNode.ValueHeadComments, and the renderer writes no line for it.
//
// The comment's own token records the blank line above it.
// CommentGroupNode.GetToken skips removed comments,
// so blankAboveComment reads the group's first comment, removed or not.
func TestFixedARemovedHeadCommentDoesNotLeaveItsLine(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{src: "- a\n# head\n- b\n", want: "- a\n- b\n"},
		{src: "- a\n\n# head\n- b\n", want: "- a\n\n- b\n"},
	} {
		file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
		require.NoErrorf(t, err, "%q", tc.src)
		for _, c := range ast.EveryComment(file.Docs[0]) {
			c.Remove()
		}

		var out bytes.Buffer
		require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(tc.src))).VerbatimFile(&out, file))
		assert.Equalf(t, tc.want, out.String(), "verbatim: %q", tc.src)
		assert.Equalf(t, tc.want, file.String(), "the two renderings say the same: %q", tc.src)
	}
}

// TestRemovingACommentBelowABlockScalarLeavesTheNextEntryWhereItStood removes a comment below a block scalar
// that has an explicit indentation indicator, after a whitespace-only line wider than its content.
//
// The entry after the comment keeps its column.
// Moved to the right, it would fail to parse as content of the block scalar.
func TestRemovingACommentBelowABlockScalarLeavesTheNextEntryWhereItStood(t *testing.T) {
	src := "k:\n      - |6-\n" + strings.Repeat(" ", 13) + "\n\n\n      # c\n      - x\n"
	want := strings.Replace(src, "      # c\n", "", 1)

	verbatim, _ := renderEdited(t, src, func(c *ast.CommentNode) { c.Remove() })
	t.Logf("rendered: %q", verbatim)
	assert.Equal(t, want, verbatim, "the comment's line goes, and nothing else moves")

	_, err := parser.ParseBytes([]byte(verbatim), parser.WithComments())
	assert.NoError(t, err, "the rendering parses")
}

// renderEdited parses src, applies edit to every comment in it, and returns two renderings:
// verbatim, and laid out by depth.
func renderEdited(t *testing.T, src string, edit func(*ast.CommentNode)) (verbatim, normalized string) {
	t.Helper()

	file, err := parser.ParseBytes([]byte(src), parser.WithComments())
	require.NoError(t, err)

	for _, doc := range file.Docs {
		for _, comment := range ast.EveryComment(doc) {
			edit(comment)
		}
	}

	var out bytes.Buffer
	require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(src))).VerbatimFile(&out, file))

	return out.String(), file.String()
}

// comment builds the group a caller would put on a node: its token carries no
// source, which is what tells the renderer to lay it out.
func comment(text string) *ast.CommentGroupNode {
	return ast.CommentGroup([]*token.Token{token.New(text, "#"+text, token.Position{})})
}

// TestACommentOnABlockScalarsContentGoesOnItsHeader holds both renderers to one
// place for a comment set on a block scalar's content node, LiteralNode.Value.
//
// The content is text and has no line of its own, so the comment goes on the line of the block scalar's header.
// When that line already ends on a comment,
// or the block scalar has a comment of its own, the added comment goes above the line,
// as a group of two lines set on the block scalar does.
func TestACommentOnABlockScalarsContentGoesOnItsHeader(t *testing.T) {
	for _, tc := range []struct {
		name, src, verbatim, laidOut string
		own                          bool
	}{{
		name: "as a sequence entry", src: "- |\n  x\n",
		verbatim: "- | # c\n  x\n", laidOut: "- | # c\n  x\n",
	}, {
		name: "folded, as a sequence entry", src: "- >\n  x\n",
		verbatim: "- > # c\n  x\n", laidOut: "- > # c\n  x\n",
	}, {
		name: "as a mapping value", src: "k: |\n  x\n",
		verbatim: "k: | # c\n  x\n", laidOut: "k: | # c\n  x\n",
	}, {
		name: "as an explicit key", src: "? |\n  x\n: v\n",
		verbatim: "? | # c\n  x\n: v\n", laidOut: "? | # c\n  x\n: v\n",
	}, {
		name: "under an anchor", src: "- &a |\n  x\n",
		verbatim: "- &a | # c\n  x\n", laidOut: "- &a | # c\n  x\n",
	}, {
		name: "on a header that ends on a comment", src: "- | # old\n  x\n",
		verbatim: "# c\n- | # old\n  x\n", laidOut: "# old\n# c\n- |\n  x\n",
	}, {
		name: "beside the block scalar's own", src: "k: |\n  x\n", own: true,
		verbatim: "# own\n# c\nk: |\n  x\n", laidOut: "# own\n# c\nk: |\n  x\n",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoError(t, err)

			lit := literalOf(t, file.Docs[0].Body)
			if tc.own {
				require.NoError(t, lit.SetComment(comment(" own")))
			}
			require.NoError(t, lit.Value.SetComment(comment(" c")))

			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(tc.src))).VerbatimFile(&out, file))
			assert.Equal(t, tc.verbatim, out.String())
			assert.Equal(t, tc.laidOut, file.String())

			var before any
			require.NoError(t, codec.Unmarshal([]byte(tc.src), &before))
			for _, rendered := range []string{out.String(), file.String()} {
				var after any
				require.NoErrorf(t, codec.Unmarshal([]byte(rendered), &after), "%q does not parse", rendered)
				assert.Equalf(t, before, after, "%q says something else", rendered)
			}
		})
	}

	t.Run("and beside a comment on the property in front", func(t *testing.T) {
		// The layout renderer writes the property's comment at the end of the
		// property's line, and puts the block scalar on the next line where
		// the header's line would carry a comment too. Two comments on one
		// line read back as one: "- &a | # c # a".
		const src = "- &a |\n  x\n"

		file, err := parser.ParseBytes([]byte(src), parser.WithComments())
		require.NoError(t, err)
		anchor := file.Docs[0].Body.(*ast.SequenceNode).Values[0]
		require.NoError(t, anchor.SetComment(comment(" a")))
		require.NoError(t, literalOf(t, anchor).Value.SetComment(comment(" c")))

		laidOut := file.String()
		assert.Equal(t, "- &a # a\n  | # c\n    x\n", laidOut)

		var before, after any
		require.NoError(t, codec.Unmarshal([]byte(src), &before))
		require.NoError(t, codec.Unmarshal([]byte(laidOut), &after))
		assert.Equal(t, before, after)
	})
}

// TestACommentOnAPropertyOverABlockScalarGoesAfterItsHeader holds both
// renderers to one place for a comment set on an anchor or a tag standing on a
// block scalar.
//
// The property and the block scalar share the header's line,
// and the content is below it, so the comment goes after the header: "- &a | # c".
func TestACommentOnAPropertyOverABlockScalarGoesAfterItsHeader(t *testing.T) {
	property := func(t *testing.T, f *ast.File) ast.Node {
		t.Helper()

		switch body := f.Docs[0].Body.(type) {
		case *ast.SequenceNode:
			return body.Values[0]
		case *ast.MappingNode:
			return body.Values[0].Value
		}
		require.Failf(t, "no property", "%T", f.Docs[0].Body)

		return nil
	}

	for _, tc := range []struct{ src, verbatim, laidOut string }{
		{"- &a |\n  x\n", "- &a | # c\n  x\n", "- &a | # c\n  x\n"},
		{"k: !!str |\n  x\n", "k: !!str | # c\n  x\n", "k: !!str | # c\n  x\n"},
		{"- !!str &a |\n  x\n", "- !!str &a | # c\n  x\n", "- !!str &a | # c\n  x\n"},
		{"- &a\n  |\n  x\n", "- &a\n  | # c\n  x\n", "- &a | # c\n  x\n"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoError(t, err)
			require.NoError(t, property(t, file).SetComment(comment(" c")))

			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(tc.src))).VerbatimFile(&out, file))
			assert.Equal(t, tc.verbatim, out.String())
			assert.Equal(t, tc.laidOut, file.String())
		})
	}

	t.Run("and two comments closing the header's line are refused, never merged", func(t *testing.T) {
		// A comment runs to the end of its line, so "- &a | # one # two" reads
		// back as one comment. The layout renderer puts the block scalar on a
		// line of its own; the copy has no such line to write, and says so.
		const src = "- &a |\n  x\n"

		file, err := parser.ParseBytes([]byte(src), parser.WithComments())
		require.NoError(t, err)
		anchor := property(t, file)
		require.NoError(t, anchor.SetComment(comment(" one")))
		require.NoError(t, literalOf(t, anchor).SetComment(comment(" two")))

		var out bytes.Buffer
		assert.Error(t, ast.NewRenderer(ast.WithSource([]byte(src))).VerbatimFile(&out, file))

		laidOut := file.String()
		assert.Equal(t, "- &a # one\n  | # two\n    x\n", laidOut)

		var before, after any
		require.NoError(t, codec.Unmarshal([]byte(src), &before))
		require.NoError(t, codec.Unmarshal([]byte(laidOut), &after))
		assert.Equal(t, before, after)
	})
}

// literalOf returns the block scalar standing first in n: n itself, the first
// entry of a sequence, the first value or key of a mapping, or what a property
// stands on.
func literalOf(t *testing.T, n ast.Node) *ast.LiteralNode {
	t.Helper()

	for range 8 {
		switch v := n.(type) {
		case *ast.LiteralNode:
			return v
		case *ast.AnchorNode:
			n = v.Value
		case *ast.TagNode:
			n = v.Value
		case *ast.SequenceNode:
			n = v.Values[0]
		case *ast.MappingNode:
			if _, explicit := v.Values[0].Key.(*ast.MappingKeyNode); explicit {
				n = v.Values[0].Key
			} else {
				n = v.Values[0].Value
			}
		case *ast.MappingKeyNode:
			n = v.Value
		default:
			require.Failf(t, "no block scalar", "%T", n)
		}
	}
	require.Fail(t, "no block scalar within eight levels")

	return nil
}

// TestRemovingACommentBelowAnEmptyBlockScalarTakesItsLine removes a comment alone on its line right below a block
// scalar with no content.
// The indentation of the comment's line goes with it.
// Left in place, it would indent the next entry, and the document would not parse.
func TestRemovingACommentBelowAnEmptyBlockScalarTakesItsLine(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{
		"o:\n  - a: >4\n  # c7\n  - b: 1\n": "o:\n  - a: >4\n  - b: 1\n",
		"o:\n  - a: |\n  # c7\n  - b: 1\n":  "o:\n  - a: |\n  - b: 1\n",
		"a: >\n# c7\nb: 1\n":                "a: >\nb: 1\n",
	} {
		removed, _ := renderEdited(t, src, func(c *ast.CommentNode) { c.Remove() })
		require.Equalf(t, want, removed, "%q", src)
	}
}
