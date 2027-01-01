// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlgen_test

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml"
	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// TestFixedSingleQuotedKeyKeepsItsEscaping checks
// that a single-quoted mapping key is written back with its quote doubled.
// Without the doubling, the rendered document would not parse.
func TestFixedSingleQuotedKeyKeepsItsEscaping(t *testing.T) {
	file, err := parser.ParseBytes([]byte("'a''b': false\n"), parser.WithComments())
	require.NoError(t, err)

	rendered := file.String()
	assert.Equal(t, "'a''b': false\n", rendered)

	reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
	require.NoError(t, err, "the rendered document must still parse")
	assert.Equal(t, rendered, reread.String(), "and rendering settles")
}

// TestFixedKeyThatIsOnlyAQuote checks the smallest key of that shape: a single quote.
func TestFixedKeyThatIsOnlyAQuote(t *testing.T) {
	require.False(t, renderChangesValue([]byte("'''':\n")))
}

// TestFixedStripChompingKeepsTrailingSpaces checks
// that "|-" removes the trailing line break and keeps the spaces before it.
//
// Chomping applies to line breaks only: b-chomped-last covers the break that ends the last line,
// and l-chomped-empty the empty lines after it.
// A space before that break is content, because l-nb-literal-text matches nb-char+ and nb-char includes the space.
// Every chomping mode therefore keeps it.
func TestFixedStripChompingKeepsTrailingSpaces(t *testing.T) {
	values := map[string]any{
		"stripped":              "trailing ",
		"clipped":               "trailing \n",
		"not on the last line":  "a \nb",
		"a whole line of space": "a\n ",
	}
	sources := map[string]string{
		"stripped":              "|-\n  trailing \n",
		"clipped":               "|\n  trailing \n",
		"not on the last line":  "|-\n  a \n  b\n",
		"a whole line of space": "|-\n  a\n   \n",
	}

	for name, src := range sources {
		t.Run(name, func(t *testing.T) {
			var got any
			require.NoError(t, yaml.Unmarshal([]byte(src), &got))
			assert.Equal(t, values[name], got)
		})
	}

	// An empty line carries no content, so stripping takes it whole.
	t.Run("an empty trailing line is still chomped", func(t *testing.T) {
		var got any
		require.NoError(t, yaml.Unmarshal([]byte("|-\n  a\n\n"), &got))
		assert.Equal(t, "a", got)
	})
}

// TestFixedBlockScalarsRenderTheirChomping checks
// that rendering a literal block scalar keeps the trailing lines that its chomping indicator keeps.
//
// Under "|+", dropping the blank lines would turn "a\n\n" into "a\n".
func TestFixedBlockScalarsRenderTheirChomping(t *testing.T) {
	sources := map[string]string{
		"keep one blank line":    "k: |+\n  trail\n\n",
		"keep two":               "k: |+\n  trail\n\n\n",
		"keep with no content":   "k: |+\n\n\n",
		"clip":                   "k: |\n  trail\n",
		"strip":                  "k: |-\n  trail\n",
		"strip a trailing space": "k: |-\n  trail \n",
		"a stated indent":        "k: |2\n   x\n",
		"several lines":          "k: |\n  a\n  b\n",
		"a blank line inside":    "k: |\n  a\n\n  b\n",
		"in a sequence":          "- |+\n  keep\n\n- x\n",
	}

	for name, src := range sources {
		t.Run(name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(src), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, src, file.String(), "the document is written back as it was read")

			var before, after any
			require.NoError(t, yaml.Unmarshal([]byte(src), &before))
			require.NoError(t, yaml.Unmarshal([]byte(file.String()), &after))
			assert.Equal(t, before, after, "and means the same")
		})
	}
}

// TestFixedCommentOnASequenceEntryStaysThere checks
// that a comment written on a sequence entry's own line stays on that line.
//
// The parser records it on the entry and not on its value:
// an entry whose value is missing, or written below, has no other node on that line.
func TestFixedCommentOnASequenceEntryStaysThere(t *testing.T) {
	tests := map[string]struct {
		source string
		want   string
	}{
		"on an entry with no value":      {"-  # c\n", "-  # c\n"},
		"under a head comment":           {"# c1\n-  # c2\n", "# c1\n-  # c2\n"},
		"beside a sibling":               {"-  # c\n- y\n", "-  # c\n- y\n"},
		"on an entry holding a sequence": {"-  # c\n  - x\n", "- # c\n  - x\n"},
		"on an entry holding a mapping":  {"-  # c\n  a: 1\n", "- # c\n  a: 1\n"},
		"written below the dash":         {"-\n# c\n - x\n", "- # c\n  - x\n"},

		// A scalar on the entry's line carries its own comment.
		// YAML allows a comment after a block scalar's header.
		"on a scalar entry":      {"- x # c\n", "- x # c\n"},
		"after a block header":   {"- | # c\n  x\n", "- | # c\n  x\n"},
		"on a mapping entry key": {"k: # c\n  j: 1\n", "k: # c\n  j: 1\n"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(test.source), parser.WithComments())
			require.NoError(t, err)

			rendered := file.String()
			assert.Equal(t, test.want, rendered)

			reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
			require.NoError(t, err, "the rendered document must still parse")
			assert.Equal(t, rendered, reread.String(), "and rendering settles in one pass")
		})
	}
}

// TestFixedAnchoredEmptyEntryEndsWhereItsLineDoes checks
// that an entry ending on an anchor with no value keeps the next entries as siblings.
//
// The node an anchor names must be indented further than the entry's "-" or key.
// A comment line does not change that, nor does the key of an enclosing mapping at the entry's own column.
// Taking either as the anchor's value would nest the later entries under the anchor, without an error.
func TestFixedAnchoredEmptyEntryEndsWhereItsLineDoes(t *testing.T) {
	values := map[string]any{
		"a comment then a sibling":            []any{nil, "x"},
		"an indented comment then a sibling":  []any{nil, "x"},
		"a mapping entry does the same":       map[string]any{"k": nil, "j": "x"},
		"an outer key level with the entry":   map[string]any{"": []any{nil}, " ": nil},
		"no comment":                          []any{nil, "x"},
		"nothing follows":                     []any{"x", nil},
		"the anchor names an indented value":  []any{[]any{"x"}},
		"the anchor names a mapping":          map[string]any{"k": map[string]any{"a": uint64(1)}, "j": "x"},
		"the anchor names an indented nested": []any{nil, "x"},
	}
	sources := map[string]string{
		"a comment then a sibling":            "- &a1\n#\n- x\n",
		"an indented comment then a sibling":  "- &a1\n  #\n- x\n",
		"a mapping entry does the same":       "k: &a1\n#\nj: x\n",
		"an outer key level with the entry":   "\"\": &a2\n - &a1\n\" \":\n",
		"no comment":                          "- &a1\n- x\n",
		"nothing follows":                     "- x\n- &a1\n#\n",
		"the anchor names an indented value":  "- &a1\n  - x\n",
		"the anchor names a mapping":          "k: &a1\n  a: 1\n#\nj: x\n",
		"the anchor names an indented nested": "- &a1\n  # c\n- x\n",
	}

	for name, src := range sources {
		t.Run(name, func(t *testing.T) {
			var before any
			require.NoError(t, yaml.Unmarshal([]byte(src), &before))
			assert.Equal(t, values[name], before, "reading is correct")

			file, err := parser.ParseBytes([]byte(src), parser.WithComments())
			require.NoError(t, err)
			rendered := file.String()

			var after any
			require.NoError(t, yaml.Unmarshal([]byte(rendered), &after))
			assert.Equal(t, before, after, "and rendering keeps it")

			reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, rendered, reread.String(), "and settles in one pass")
		})
	}
}

// TestFixedBlankLineUnderAStatedIndent checks
// that a block scalar may declare its indentation and keep its trailing blank lines.
//
// l-empty allows s-indent(<n), so an empty line may be indented less than the header declares.
func TestFixedBlankLineUnderAStatedIndent(t *testing.T) {
	values := map[string]any{
		"a kept blank line":          map[string]any{"k": "one\n\n"},
		"two kept blank lines":       map[string]any{"k": "one\n\n\n"},
		"the blank line padded out":  map[string]any{"k": "one\n\n"},
		"a blank line in the middle": map[string]any{"k": "one\n\ntwo\n"},
		"without the indicator":      map[string]any{"k": "one\n\n"},
	}
	sources := map[string]string{
		"a kept blank line":          "k: |2+\n  one\n\n",
		"two kept blank lines":       "k: |2+\n  one\n\n\n",
		"the blank line padded out":  "k: |2+\n  one\n  \n",
		"a blank line in the middle": "k: |2\n  one\n\n  two\n",
		"without the indicator":      "k: |+\n  one\n\n",
	}

	for name, src := range sources {
		t.Run(name, func(t *testing.T) {
			var got any
			require.NoError(t, yaml.Unmarshal([]byte(src), &got))
			assert.Equal(t, values[name], got)
		})
	}

	// Content indented less than the header declares is rejected: only an empty line is exempt.
	for name, src := range map[string]string{
		"content short of the stated width": "k: |2\n x\n",
		"content short by more":             "k: |4\n  x\n",
	} {
		t.Run(name, func(t *testing.T) {
			var v any
			assert.Error(t, yaml.Unmarshal([]byte(src), &v))
		})
	}
}

// TestFixedTheContentFollowsTheStatedIndent checks
// that the renderer keeps the indentation indicator of a block scalar and writes the content at that width.
//
// The width counts from the indentation of the enclosing node.
// The spec gives the root node an indentation of -1,
// so content at the root has one column less than the number declares.
// A header that disagrees with the width of the content would change the value on every render.
func TestFixedTheContentFollowsTheStatedIndent(t *testing.T) {
	tests := map[string]struct {
		source string
		want   string
	}{
		"at the document root":         {"|2\n a\n", "|2\n a\n"},
		"already at the root width":    {"|3\n  a\n", "|3\n  a\n"},
		"behind an anchor at the root": {"&a |2\n x\n", "&a |2\n x\n"},
		"under a mapping key":          {"k: |2\n   x\n", "k: |2\n   x\n"},
		"under a sequence entry":       {"- |2\n   x\n", "- |2\n   x\n"},
		"narrower than the renderer":   {"k: |1\n  x\n", "k: |1\n  x\n"},
		"wider than the renderer":      {"k: |4\n     x\n", "k: |4\n     x\n"},
		"a folded scalar at the root":  {">1\n folded\n", ">1\n folded\n"},

		// An anchor or a tag stays on the header's line,
		// so the content is indented from the start of that line and not from the property.
		"behind an anchor in a sequence": {"- &a |\n  x\n", "- &a |\n  x\n"},
		"behind a tag in a sequence":     {"- !!str |\n  x\n", "- !!str |\n  x\n"},
		"behind an anchor under a key":   {"k: &a |\n  x\n", "k: &a |\n  x\n"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var before any
			require.NoError(t, yaml.Unmarshal([]byte(test.source), &before))

			file, err := parser.ParseBytes([]byte(test.source), parser.WithComments())
			require.NoError(t, err)
			rendered := file.String()
			assert.Equal(t, test.want, rendered)

			var after any
			require.NoError(t, yaml.Unmarshal([]byte(rendered), &after))
			assert.Equal(t, before, after, "the value survives the move")

			reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, rendered, reread.String(), "and settles in one pass")
		})
	}
}

// TestFixedKeepChompingKeepsItsBlankLinesWhenFolded checks that rendering a ">+" scalar keeps its trailing blank lines.
//
// The value of a folded scalar has lost its line structure, so the renderer writes the content from the source text.
// The source ends with the same blank lines under ">", ">-" and ">+", so the renderer takes the tail from the value.
func TestFixedKeepChompingKeepsItsBlankLinesWhenFolded(t *testing.T) {
	tests := map[string]struct {
		source string
		want   string
	}{
		"keep":                     {"k: >+\n  trail\n\n", "k: >+\n  trail\n\n"},
		"keep, several":            {"k: >+\n  trail\n\n\n", "k: >+\n  trail\n\n\n"},
		"keep, nothing but blanks": {"k: >+\n\n\n", "k: >+\n\n\n"},
		"keep, folded over a gap":  {"k: >+\n  a\n\n  b\n\n", "k: >+\n  a\n\n  b\n\n"},
		"keep, stated width":       {"k: >2+\n   trail\n\n", "k: >2+\n   trail\n\n"},
		"keep, under a sequence":   {"- >+\n  trail\n\n", "- >+\n  trail\n\n"},
		"keep, at the root":        {">+\n  trail\n\n", ">+\n  trail\n\n"},

		// The other two chomping modes drop the blank lines when reading, so the renderer writes none.
		"clip":  {"k: >\n  trail\n\n", "k: >\n  trail\n"},
		"strip": {"k: >-\n  trail\n\n", "k: >-\n  trail\n"},

		// A line of spaces is blank up to the width that introduced the block
		// and content past it: a folded scalar treats a line indented further
		// than its neighbors literally, so those spaces are the value.
		"a blank line of the block's own width": {"k: >+\n  a\n  \n", "k: >+\n  a\n\n"},
		"a blank line indented further":         {"k: >+\n  a\n     \n", "k: >+\n  a\n     \n"},
		"and one under strip chomping":          {"k: >-\n  a\n     \n", "k: >-\n  a\n     \n"},

		// Trailing spaces on a line of content are content under every mode, as in a literal scalar.
		"a space before the break": {"k: >+\n  trail \n\n", "k: >+\n  trail \n\n"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var before any
			require.NoError(t, yaml.Unmarshal([]byte(test.source), &before))

			file, err := parser.ParseBytes([]byte(test.source), parser.WithComments())
			require.NoError(t, err)
			rendered := file.String()
			assert.Equal(t, test.want, rendered)

			var after any
			require.NoError(t, yaml.Unmarshal([]byte(rendered), &after))
			assert.Equal(t, before, after, "the value survives being written out")

			reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, rendered, reread.String(), "and settles in one pass")
		})
	}
}

// TestFixedFoldedScalarWritesItsOwnBreak checks that a folded block scalar is written with "\n",
// whatever line break the source uses.
//
// Copying a CRLF or a lone CR from the source would mix line breaks in the output.
// With a lone CR, the lines would stop folding and "x y" would read back as "x\n y".
func TestFixedFoldedScalarWritesItsOwnBreak(t *testing.T) {
	for _, test := range []struct {
		name, src, want string
		value           any
	}{
		{"CRLF", ">-\r\n x\r\n", ">-\n  x\n", "x"},
		{"lone CR, two lines", ">-\r x\r y\r", ">-\n  x\n  y\n", "x y"},
		{"LF, unchanged", ">-\n x\n y\n", ">-\n  x\n  y\n", "x y"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(test.src), parser.WithComments())
			require.NoError(t, err)

			once := file.String()
			assert.Equal(t, test.want, once, "the renderer writes its own break")

			second, err := parser.ParseBytes([]byte(once), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, once, second.String(), "and the document settles")

			var got any
			require.NoError(t, yaml.Unmarshal([]byte(once), &got))
			assert.Equal(t, test.value, got, "the fold still folds")
		})
	}
}

// TestFixedFoldedScalarNestedRendersYAML: a folded scalar under a mapping key
// renders content indented past the key, not level with it.
func TestFixedFoldedScalarNestedRendersYAML(t *testing.T) {
	const src = "a:\r  b: >\r   x\rc: 1\r"

	file, err := parser.ParseBytes([]byte(src), parser.WithComments())
	require.NoError(t, err)

	assert.Equal(t, "a:\n  b: >\n    x\nc: 1\n", file.String())

	var got any
	require.NoError(t, yaml.Unmarshal([]byte(file.String()), &got))
	// ">" clips and does not strip, so the value keeps one trailing break.
	assert.Equal(t, map[string]any{"a": map[string]any{"b": "x\n"}, "c": uint64(1)}, got)
}

// TestFixedCRLFComentDoesNotBlankALine checks that a comment ending a CRLF line adds no blank line after it.
//
// Reading the '\r' and the '\n' as two breaks would add one, and the next render would remove it.
// The test covers a comment on its own line and a comment at the end of a line.
func TestFixedCRLFComentDoesNotBlankALine(t *testing.T) {
	for _, test := range []struct{ name, src string }{
		{"CRLF", "# c1\r\n-\r\n# c2\r\n- 1\r\n"},
		{"lone CR", "# c1\r-\r# c2\r- 1\r"},
		{"LF", "# c1\n-\n# c2\n- 1\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(test.src), parser.WithComments())
			require.NoError(t, err)

			once := file.String()
			assert.Equal(t, "# c1\n- \n# c2\n- 1\n", once,
				"every line break writes the same document")

			again, err := parser.ParseBytes([]byte(once), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, once, again.String(), "and it settles in one pass")
		})
	}

	// A comment at the end of a line.
	for _, test := range []struct{ name, src, want string }{
		{"a line comment over an open entry", "- #\r\n -\r\n", "- #\n  - \n"},
		{"a line comment and no open entry", "- 1 # c1\r\n- 2\r\n", "- 1 # c1\n- 2\n"},
		{"a line comment introducing a block", "- # c1\r\n  - x\r\n", "- # c1\n  - x\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(test.src), parser.WithComments())
			require.NoError(t, err)

			once := file.String()
			assert.Equal(t, test.want, once, "no blank line either side of the comment")

			again, err := parser.ParseBytes([]byte(once), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, once, again.String(), "and it settles in one pass")
		})
	}
}

// TestFixedStrTagKeepsTheSpelling checks that "!!str" on a plain scalar returns the text as the document writes it.
//
// Resolving the scalar before applying the tag would read "!!str null" as "" and "!!str True" as "true".
// "!<tag:yaml.org,2002:str> null" is the same tag in its verbatim form and gives the same text.
func TestFixedStrTagKeepsTheSpelling(t *testing.T) {
	for _, src := range []string{
		"!!str null\n", "!!str Null\n", "!!str NULL\n", "!!str ~\n",
		"!!str True\n", "!!str TRUE\n", "!!str False\n", "!!str FALSE\n",
		"!!str 5\n", "!!str on\n", "!!str true\n", "!!str x\n",
	} {
		wellFormed(t, src)

		var got any
		require.NoError(t, yaml.Unmarshal([]byte(src), &got))
		assert.Equal(t, strings.TrimSuffix(strings.TrimPrefix(src, "!!str "), "\n"), got, "%q", src)
	}

	t.Run("every spelling of the same tag gives the same text", func(t *testing.T) {
		for _, src := range []string{
			"!!str null\n", "!<tag:yaml.org,2002:str> null\n", "! null\n", "!foo null\n", "!!str \"null\"\n",
		} {
			var got any
			require.NoError(t, yaml.Unmarshal([]byte(src), &got))
			assert.Equal(t, "null", got, "%q", src)
		}
	})

	t.Run("and the tag on nothing is the empty string", func(t *testing.T) {
		var got any
		require.NoError(t, yaml.Unmarshal([]byte("a: !!str\nb: 1\n"), &got))
		assert.Equal(t, map[string]any{"a": "", "b": uint64(1)}, got)
	})
}

// TestFixedACollectionTagBeforeAnAnchorParses checks a collection tag written before an anchor.
//
// YAML 1.2 allows a node's tag and anchor in either order, with the same meaning.
func TestFixedACollectionTagBeforeAnAnchorParses(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{src: "a: !!seq &a1 [1]\n", want: map[string]any{"a": []any{uint64(1)}}},
		{src: "a: !!map &a1 {b: 1}\n", want: map[string]any{"a": map[string]any{"b": uint64(1)}}},

		// The anchor written first gives the same value.
		{src: "a: &a1 !!seq [1]\n", want: map[string]any{"a": []any{uint64(1)}}},
		{src: "a: &a1 !!map {b: 1}\n", want: map[string]any{"a": map[string]any{"b": uint64(1)}}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			wellFormed(t, tc.src)

			var got any
			require.NoError(t, yaml.Unmarshal([]byte(tc.src), &got))
			assert.Equal(t, tc.want, got)

			// The anchor names the tagged node, so an alias to it has the same value.
			aliased := strings.TrimSuffix(tc.src, "\n") + "\nb: *a1\n"

			var both map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(aliased), &both))
			assert.Equal(t, both["a"], both["b"], "%q", aliased)
		})
	}

	t.Run("and the document renders as it was written", func(t *testing.T) {
		for _, src := range []string{"a: !!seq &a1 [1]\n", "a: !!map &a1 {b: 1}\n"} {
			assert.Equal(t, src, renderOnce(t, src), "%q", src)
		}
	})
}

// TestFixedANullKeepsTheSpellingItWasWrittenWith checks that a null renders as the document writes it:
// "Null", "NULL", "~" or "null".
//
// Without a tag the four resolve to the same node, so only the text is at stake.
// Under "!!str" the text is the value, and "Null" differs from "null".
func TestFixedANullKeepsTheSpellingItWasWrittenWith(t *testing.T) {
	for _, src := range []string{
		"k: !!str Null\n",
		"k: !!str NULL\n",
		"k: !!str null\n",
		"k: !!str ~\n",
		"!!str Null\n",
		"&a1 !!str Null\n",

		// Without a tag, only the text is at stake.
		"k: Null\n",
		"k: NULL\n",
		"k: ~\n",
		"k: null\n",
	} {
		t.Run(src, func(t *testing.T) {
			wellFormed(t, src)
			assert.Equal(t, src, renderOnce(t, src))
		})
	}

	t.Run("the value survives the write as well as the read", func(t *testing.T) {
		for _, src := range []string{"k: !!str Null\n", "k: !!str NULL\n", "k: !!str ~\n"} {
			want := strings.TrimSuffix(strings.TrimPrefix(src, "k: !!str "), "\n")

			var got any
			require.NoError(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, map[string]any{"k": want}, got, "the decode")

			var again any
			require.NoError(t, yaml.Unmarshal([]byte(renderOnce(t, src)), &again), "%q", src)
			assert.Equal(t, got, again, "the render, read back")
		}
	})

	t.Run("a null the document never wrote still has no text", func(t *testing.T) {
		// An implicit null is the absence of a value, so it renders as nothing.
		// Writing "null" for it would put a value where the document had none.
		for _, src := range []string{"k:\n", "k: !!str\n", "- \n"} {
			wellFormed(t, src)
			assert.NotContains(t, renderOnce(t, src), "null", "%q", src)
		}
	})
}

// TestFixedACommentAfterALineEndingTagSurvives checks that a comment is kept after a tag that ends its line.
//
// The parser attaches that comment to the tag node.
// After an anchor it goes on the anchor's name, and when a scalar follows the tag it goes on the scalar.
func TestFixedACommentAfterALineEndingTagSurvives(t *testing.T) {
	for _, src := range []string{
		"!!null # c1\n",
		"&a1 !!null # c1\n",
		"k: !!null # c1\n",
		"- !!null # c1\n",
		"- &a2 !!seq # c2\n  - 1\n",
		"!!seq # c1\n- 1\n",
		"!!str # c1\n",

		// Here the comment is on an anchor's name or on a scalar.
		"&a1 # c1\n",
		"!!null null # c1\n",
		"&a1 !!str x # c1\n",
		"k: !!str x # c1\n",
	} {
		t.Run(src, func(t *testing.T) {
			wellFormed(t, src)
			assert.Equal(t, src, renderOnce(t, src))
		})
	}

	t.Run("and it is still dropped when comments are off", func(t *testing.T) {
		// The renderer writes no comment without WithComments, tag or no tag.
		f, err := parser.ParseBytes([]byte("!!null # c1\n"))
		require.NoError(t, err)
		assert.NotContains(t, f.String(), "#")
	})
}

// TestFixedACommentAboveAPropertyLineStaysOnTheKey checks a comment on a key's line
// when the value's anchor or tag is on the next line.
//
// A comment takes the rest of its line, so the value must start below it.
// Moving the comment after the value would be harmless for a plain scalar.
// In a block scalar it would become content and change the value.
func TestFixedACommentAboveAPropertyLineStaysOnTheKey(t *testing.T) {
	for _, src := range []string{
		"k: # c1\n  &a2\n  - 1\n",
		"k: # c1\n  !!seq\n  - 1\n",
		"k: # c1\n  &a2 |-\n    x\n",
		"k: # c1\n  &a2\n  - |-\n    trailing \n",

		// A sequence entry follows the same rule.
		"- # c1\n  &a2\n  - |-\n    trailing \n",
		"- # c1\n  !!seq\n  - 1\n",

		// A collection under a commented key goes below it.
		// A block scalar keeps its header on the key's line, because YAML allows a comment after the header.
		"k: # c1\n  a: 1\n",
		"k: # c1\n  [1, 2]\n",
		"k: |- # c1\n  x\n",
		"k: &a2 x # c1\n",
		"- |- # c1\n  x\n",
		"- 1 # c1\n",
	} {
		t.Run(src, func(t *testing.T) {
			wellFormed(t, src)
			assert.Equal(t, src, renderOnce(t, src))
		})
	}

	t.Run("the comment stays on its own line where the layout normalizes", func(t *testing.T) {
		// The renderer indents a block mapping under a property from that property, with or without a comment.
		// These documents therefore do not render byte for byte,
		// and the test only checks that the comment stays on the first line.
		for _, src := range []string{
			"- # c1\n  &a2\n  a: 1\n",
			"k: # c1\n  &a2\n  a: 1\n",
		} {
			wellFormed(t, src)

			got := renderOnce(t, src)
			assert.Equal(t, 1, strings.Count(got, "#"), "%q rendered %q", src, got)
			assert.Contains(t, strings.SplitN(got, "\n", 2)[0], "# c1", "%q rendered %q", src, got)
		}
	})

	t.Run("the block scalar keeps its value", func(t *testing.T) {
		const src = "k: # c1\n  &a2\n  - |-\n    trailing \n"

		var before, after any
		require.NoError(t, yaml.Unmarshal([]byte(src), &before))
		require.NoError(t, yaml.Unmarshal([]byte(renderOnce(t, src)), &after))

		assert.Equal(t, []any{"trailing "}, before.(map[string]any)["k"])
		assert.Equal(t, before, after, "the render changed the value")
	})
}

// TestFixedATagOnAnEmptyNodeKeepsWhatFollows checks a tag and an anchor that end a line with no value after them.
//
// The node a property applies to must be indented further than the entry that holds the property.
// The next entry of the collection is therefore not that node.
// Taking it as the value would drop an entry without an error.
func TestFixedATagOnAnEmptyNodeKeepsWhatFollows(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{src: "- !!null &a1\n- x\n", want: []any{nil, "x"}},
		{src: "- !!str &a1\n- x\n", want: []any{"", "x"}},
		{src: "- !!seq &a1\n- x\n", want: []any{nil, "x"}},
		{src: "k: !!null &a1\nj: x\n", want: map[string]any{"k": nil, "j": "x"}},
		{src: "k: !!seq &a1\nj: x\n", want: map[string]any{"k": nil, "j": "x"}},

		// The anchor written first gives the same values.
		{src: "- &a1 !!null\n- x\n", want: []any{nil, "x"}},
		{src: "- &a1\n- x\n", want: []any{nil, "x"}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			wellFormed(t, tc.src)

			var got any
			require.NoError(t, yaml.Unmarshal([]byte(tc.src), &got))
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("and a property still names what is written inside its entry", func(t *testing.T) {
		// Content indented further than the entry belongs to the property, and not to the collection around it.
		for _, tc := range []struct {
			src  string
			want any
		}{
			{src: "a: &a\n  foo: 1\nb: 2\n", want: map[string]any{"a": map[string]any{"foo": uint64(1)}, "b": uint64(2)}},
			{src: "a: !!map &m\n  foo: 1\nb: 2\n", want: map[string]any{"a": map[string]any{"foo": uint64(1)}, "b": uint64(2)}},

			// At the document's root nothing encloses the property, so it applies to the next node, at any column.
			{src: "!!str\n&a2\nscalar2\n", want: "scalar2"},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, tc.want, got, "%q", tc.src)
		}
	})
}

// TestFixedAnAnchorAfterATagNamesTheTaggedNode checks that an alias gives the tagged value,
// whichever of the tag and the anchor comes first.
//
// YAML 1.2.2 section 6.9 allows a node's tag and anchor in either order, with the same meaning.
// In "a: !!int &a1 \"5\"", an anchor on the untagged scalar would give 5 at a and "5" at "b: *a1".
// The tree keeps the order the document writes, so each form renders unchanged.
func TestFixedAnAnchorAfterATagNamesTheTaggedNode(t *testing.T) {
	for _, tc := range []struct {
		tagFirst, anchorFirst string
		want                  any
	}{
		{
			tagFirst:    "a: !!int &a1 \"5\"\nb: *a1\n",
			anchorFirst: "a: &a1 !!int \"5\"\nb: *a1\n",
			want:        map[string]any{"a": uint64(5), "b": uint64(5)},
		},
		{
			tagFirst:    "a: !!str &a1 5\nb: *a1\n",
			anchorFirst: "a: &a1 !!str 5\nb: *a1\n",
			want:        map[string]any{"a": "5", "b": "5"},
		},
		{
			tagFirst:    "a: !!float &a1 1\nb: *a1\n",
			anchorFirst: "a: &a1 !!float 1\nb: *a1\n",
			want:        map[string]any{"a": float64(1), "b": float64(1)},
		},
		{
			tagFirst:    "a: !!binary &a1 aGk=\nb: *a1\n",
			anchorFirst: "a: &a1 !!binary aGk=\nb: *a1\n",
			want:        map[string]any{"a": codec.Base64("aGk="), "b": codec.Base64("aGk=")},
		},
	} {
		t.Run(tc.tagFirst, func(t *testing.T) {
			wellFormed(t, tc.tagFirst)
			wellFormed(t, tc.anchorFirst)

			var written, other any
			require.NoError(t, yaml.Unmarshal([]byte(tc.tagFirst), &written))
			require.NoError(t, yaml.Unmarshal([]byte(tc.anchorFirst), &other))

			assert.Equal(t, tc.want, written, "tag first")
			assert.Equal(t, tc.want, other, "anchor first")

			// Each order renders as it was written.
			assert.Equal(t, tc.tagFirst, renderOnce(t, tc.tagFirst))
			assert.Equal(t, tc.anchorFirst, renderOnce(t, tc.anchorFirst))
		})
	}
}

// TestFixedFoldedScalarGainsNoBreakWhenRendered checks
// that a folded block scalar renders with the blank lines of the source, and no more.
//
// Folding removes line breaks, so the value has fewer lines than the source:
// "  x\n\n  y\n" reads as "x\ny\n".
// Counting the scalar's lines from its value would leave an extra blank line before the next token.
// Under ">+" that blank line is content, so the value would gain a break on every render.
func TestFixedFoldedScalarGainsNoBreakWhenRendered(t *testing.T) {
	for name, src := range map[string]string{
		// A scalar folded over a blank line, under each chomping mode, and two lines folded into one.
		"keep, folded over a gap":  "- >+\n  x\n\n  y\n- 1\n",
		"clip, folded over a gap":  "- >\n  x\n\n  y\n- 1\n",
		"strip, folded over a gap": "- >-\n  x\n\n  y\n- 1\n",
		"two lines folded to one":  "- >+\n  x\n  y\n\n- 1\n",

		// The value of a literal block keeps the source's lines.
		"literal, over a gap": "- |+\n  x\n\n  y\n- 1\n",

		// Several blank lines: some kept at the end, some folded.
		"keep, two trailing blanks": "- >+\n  x\n\n  y\n\n\n- 1\n",
		"keep, one trailing blank":  "- >+\n  x\n\n  y\n\n- 1\n",
		"folded twice":              "- >+\n  a\n\n  b\n\n  c\n- 1\n",

		// Under a mapping key, and with a third entry after it.
		"under a mapping key": "a: >+\n  x\n\n  y\nb: 1\n",
		"two entries after":   "- >+\n  x\n\n  y\n\n- 1\n- 2\n",

		// With nothing after the scalar there is no gap to measure, and with no break inside it nothing folds.
		"nothing after the scalar": "- >+\n  x\n\n  y\n",
		"no break inside":          "- >+\n  x\n- 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			var before any
			require.NoError(t, yaml.Unmarshal([]byte(src), &before))

			file, err := parser.ParseBytes([]byte(src), parser.WithComments())
			require.NoError(t, err)

			rendered := file.String()
			assert.Equal(t, src, rendered, "the document is written back as it was read")

			var after any
			require.NoError(t, yaml.Unmarshal([]byte(rendered), &after))
			assert.Equal(t, before, after, "the value survives being written out")

			reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
			require.NoError(t, err)
			assert.Equal(t, rendered, reread.String(), "and settles in one pass")
		})
	}
}

// TestFixedANonStringKeyNoLongerZeroesAWholeStruct checks that decoding into a struct skips a key that names no field,
// and reads the other entries.
//
// A key is named by the canonical form of its type, so "true: a" fills a field tagged "true".
func TestFixedANonStringKeyNoLongerZeroesAWholeStruct(t *testing.T) {
	type named struct {
		Name string `yaml:"name"`
		True string `yaml:"true"`
	}

	for _, src := range []string{
		"1: a\nname: x\n",
		"name: x\n1: a\n",
		"1: a\nname: x\n2: b\n",
	} {
		wellFormed(t, src)

		var got named
		require.NoError(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		assert.Equal(t, "x", got.Name, "%q: the entries around the key that cannot be named must read", src)
	}

	t.Run("a key a field can be named after reaches it", func(t *testing.T) {
		var got named
		require.NoError(t, yaml.Unmarshal([]byte("true: a\nname: x\n"), &got))
		assert.Equal(t, named{Name: "x", True: "a"}, got)
	})

	t.Run("the same documents read into an any", func(t *testing.T) {
		var got any
		require.NoError(t, yaml.Unmarshal([]byte("1: a\nname: x\n"), &got))
		assert.Equal(t, map[any]any{uint64(1): "a", "name": "x"}, got)
	})

	t.Run("and a string-keyed document reads into the struct", func(t *testing.T) {
		var got named
		require.NoError(t, yaml.Unmarshal([]byte("name: x\n"), &got))
		assert.Equal(t, named{Name: "x"}, got)
	})
}

// TestFixedATagTypesItsScalarWhateverItsSpelling checks that the three forms of one tag give the same tree.
//
// "!!float 7", "!<tag:yaml.org,2002:float> 7" and "!e!float 7" under "%TAG !e! tag:yaml.org,2002:" name the same tag.
// Each gives an *ast.IntegerNode under its *ast.TagNode.
// A "%TAG" line can redefine a handle, so the tag's URI decides the type and not the text of the tag.
//
// The test checks ".inf", "-.inf" and ".nan" on their own: reading them as strings would lose their value.
func TestFixedATagTypesItsScalarWhateverItsSpelling(t *testing.T) {
	t.Run("the tree is the same in every spelling", func(t *testing.T) {
		for _, tc := range []struct {
			src  string
			node ast.Node
		}{
			{src: "!!float 7\n", node: &ast.IntegerNode{}},
			{src: "!!float 1e3\n", node: &ast.FloatNode{}},
			{src: "!!float .inf\n", node: &ast.InfinityNode{}},
			{src: "!<tag:yaml.org,2002:float> 7\n", node: &ast.IntegerNode{}},
			{src: "!<tag:yaml.org,2002:float> 1e3\n", node: &ast.FloatNode{}},
			{src: "!<tag:yaml.org,2002:float> .inf\n", node: &ast.InfinityNode{}},
			{src: "%TAG !e! tag:yaml.org,2002:\n---\n!e!float 1e3\n", node: &ast.FloatNode{}},
		} {
			file, err := parser.ParseBytes([]byte(tc.src), parser.WithComments())
			require.NoError(t, err, "%q", tc.src)

			tag, ok := file.Docs[len(file.Docs)-1].Body.(*ast.TagNode)
			require.True(t, ok, "%q: the body is not a tag node", tc.src)
			assert.Equal(t, "tag:yaml.org,2002:float", tag.URI, "%q", tc.src)
			assert.IsType(t, tc.node, tag.Value, "%q", tc.src)
		}
	})

	t.Run("the three specials keep their value in every spelling", func(t *testing.T) {
		for text, want := range map[string]float64{
			".inf":  math.Inf(1),
			"-.inf": math.Inf(-1),
			".nan":  math.NaN(),
		} {
			for _, src := range []string{
				"!!float " + text + "\n",
				"!<tag:yaml.org,2002:float> " + text + "\n",
			} {
				var got any
				require.NoError(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
				assert.InDelta(t, want, got, 0, "%q", src)

				_, err := codec.ToJSON([]byte(src))
				require.Error(t, err, "JSON has no infinity or NaN, so refusing is right: %q", src)
			}
		}
	})

	t.Run("a tag that resolves to nothing still leaves its scalar as text", func(t *testing.T) {
		for _, src := range []string{
			"!foo 12\n",
			"! 12\n",
			"!<x:y> 12\n",
			// "%TAG !!" redefines the secondary handle, so "!!int" names !local-int here and resolves to nothing.
			"%TAG !! !local-\n---\n!!int 12\n",
		} {
			var got any
			require.NoError(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, "12", got, "%q", src)
		}
	})
}

// TestFixedATaggedBlockMappingResolvesItsKeys checks
// that the keys of a tagged block mapping resolve as in an untagged one.
//
// The tag applies to the mapping and not to its first key.
// "!foo" over "False: 1" is keyed by the boolean false and not by the text "False".
func TestFixedATaggedBlockMappingResolvesItsKeys(t *testing.T) {
	for _, src := range []string{
		"!foo\nFalse: 1\n",
		"!\nFalse: 1\n",
		"!<tag:yaml.org,2002:map>\nFalse: 1\n",
		"!!map\nFalse: 1\n",
		"!foo {False: 1}\n",
		"False: 1\n",
	} {
		var got any
		require.NoError(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		assert.Equal(t, map[any]any{false: uint64(1)}, got, "%q", src)
	}
}

// TestFixedAKeyAfterALongTagOnAnEmptyValueResolves checks
// that a tag with no value after it does not change the type of the next key.
//
// "a: !<tag:yaml.org,2002:null>" over "False: 1" is keyed by the boolean false, as after "a: !!null".
func TestFixedAKeyAfterALongTagOnAnEmptyValueResolves(t *testing.T) {
	for _, src := range []string{
		"a: !<tag:yaml.org,2002:null>\nFalse: 1\n",
		"a: !!null\nFalse: 1\n",
		"%TAG !e! tag:yaml.org,2002:\n---\na: !e!null\nFalse: 1\n",
	} {
		var got any
		require.NoError(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		assert.Equal(t, map[any]any{"a": nil, false: uint64(1)}, got, "%q", src)
	}
}

// TestFixedAPropertyAloneAfterAColonNamesTheEmptyNode checks
// that a tag or an anchor with nothing after it applies to the empty node,
// and that the entries below it are not nested under it.
//
// Section 8.2.2 requires a nested block mapping to be indented further than its key,
// and 8.2.1 has the same rule for a sequence.
// A token at the entry's own column therefore opens the next entry.
// Two shapes are easy to get wrong:
//
//   - a tag that names no known type: "a: !foo" over "b: 1" must not read as {"a": {"b": 1}};
//   - an explicit key with an anchored empty value:
//     "? a" over ": &a1" over "? b" over ": &a2" must not read as {"a": {"b": nil}}.
func TestFixedAPropertyAloneAfterAColonNamesTheEmptyNode(t *testing.T) {
	t.Run("the entries below stay flat", func(t *testing.T) {
		for src, want := range map[string]any{
			"a: !foo\nb: 1\nc: 2\n":    map[string]any{"a": "", "b": uint64(1), "c": uint64(2)},
			"a: !\nb: 1\n":             map[string]any{"a": "", "b": uint64(1)},
			"- !foo\n- b\n":            []any{"", "b"},
			"? a\n: &a1\n? b\n: &a2\n": map[string]any{"a": nil, "b": nil},
			"? a\n: !foo\n? b\n: 1\n":  map[string]any{"a": "", "b": uint64(1)},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
			assert.Equal(t, src, renderOnce(t, src), "%q: the nesting is written back out", src)
		}
	})

	t.Run("an alias to the anchor reads it", func(t *testing.T) {
		// The anchor names a complete empty node, so the alias resolves.
		var got any
		require.NoError(t, yaml.Unmarshal([]byte("? a\n: &a1\n? b\n: *a1\n"), &got))
		assert.Equal(t, map[string]any{"a": nil, "b": nil}, got)
	})

	t.Run("and a value written further in is still the property's node", func(t *testing.T) {
		for src, want := range map[string]any{
			// Indented further than the key, so it is nested.
			"a: !foo\n  b: 1\n":    map[string]any{"a": map[string]any{"b": uint64(1)}},
			"? a\n: &a1\n  b: 1\n": map[string]any{"a": map[string]any{"b": uint64(1)}},
			"- !foo\n  - 1\n":      []any{[]any{uint64(1)}},
			// Section 8.2.1 allows a block sequence at its key's own column,
			// so this is the value and not the next entry.
			"a: !foo\n- 1\n": map[string]any{"a": []any{uint64(1)}},
			"k: &a\n- 1\n":   map[string]any{"k": []any{uint64(1)}},
			// Written on the property's line, so the property applies to it.
			"? a\n: &a1 x\n? b\n: *a1\n": map[string]any{"a": "x", "b": "x"},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})
}

// TestFixedAScalarUnderAnUnresolvedTagIsRead checks a scalar under a tag that names no type this library reads.
//
// Such a scalar keeps its text as a string.
// The cases cover a tag on its own line with a comment below it,
// and an unknown secondary tag on a root scalar, with and without a "%YAML" directive.
func TestFixedAScalarUnderAnUnresolvedTagIsRead(t *testing.T) {
	for src, want := range map[string]any{
		"a:\n !\n # c\n 1\n":             map[string]any{"a": "1"},
		"a:\n !\n 1\n":                   map[string]any{"a": "1"},
		"%YAML 1.1\n---\n!!nulll Null\n": "Null",
		"!!nulll Null\n":                 "Null",
	} {
		var got any
		require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		assert.Equal(t, want, got, "%q", src)
	}
}

// TestFixedAnIntTagReadsIntoAGoInteger checks
// that a "!!int" value reads into a Go integer as the same value does without the tag.
func TestFixedAnIntTagReadsIntoAGoInteger(t *testing.T) {
	type box struct {
		N  int64   `yaml:"n"`
		I  int     `yaml:"i"`
		I8 int8    `yaml:"i8"`
		U  uint64  `yaml:"u"`
		F  float64 `yaml:"f"`
		A  any     `yaml:"a"`
	}

	t.Run("into an integer field, whatever its width", func(t *testing.T) {
		var got box
		require.NoError(t, yaml.Unmarshal([]byte("n: !!int 5\ni: !!int 6\ni8: !!int 7\nu: !!int 8\n"), &got))
		assert.Equal(t, box{N: 5, I: 6, I8: 7, U: 8}, got)

		var negative box
		require.NoError(t, yaml.Unmarshal([]byte("n: !<tag:yaml.org,2002:int> -5\n"), &negative))
		assert.Equal(t, box{N: -5}, negative)
	})

	t.Run("into a slice and into a typed map", func(t *testing.T) {
		var items []int64
		require.NoError(t, yaml.Unmarshal([]byte("- !!int 5\n"), &items))
		assert.Equal(t, []int64{5}, items)

		var byName map[string]int64
		require.NoError(t, yaml.Unmarshal([]byte("n: !!int 5\n"), &byName))
		assert.Equal(t, map[string]int64{"n": 5}, byName)
	})

	t.Run("and a number too wide for the field still overflows", func(t *testing.T) {
		// The same error as for the untagged number: the tag does not change the width of the field.
		for _, src := range []string{"i8: !!int 300\n", "i8: 300\n", "u: !!int -5\n"} {
			var got box
			err := yaml.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Contains(t, err.Error(), "overflow", "%q", src)
		}
	})
}

// TestFixedAFloatTagOnAWideNumberKeepsItsWidth checks
// that "!!float" on a number outside the range of float64 reads as a big.Float, as it does without the tag.
//
// "1e+310" overflows a float64, and "1e-400" would become zero.
// codec.ToJSON writes both in full.
func TestFixedAFloatTagOnAWideNumberKeepsItsWidth(t *testing.T) {
	t.Run("the decoder reads a big.Float, tagged or not", func(t *testing.T) {
		for _, src := range []string{
			"a: !!float 1e+310\n", "a: 1e+310\n",
			"a: !!float 1e-400\n", "a: 1e-400\n",
			"a: !!float -1e+310\n",
			"a: !<tag:yaml.org,2002:float> 1e+310\n",
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.IsType(t, new(big.Float), got.(map[string]any)["a"], "%q", src)
		}
	})

	t.Run("ToJSON writes the number, tagged or not", func(t *testing.T) {
		for _, tc := range []struct{ src, want string }{
			{src: "!!float 1e+310\n", want: "1e+310"},
			{src: "1e+310\n", want: "1e+310"},
			{src: "!!float 1e-400\n", want: "1e-400"},
			{src: "1e-400\n", want: "1e-400"},
			{src: "!!float -1e+310\n", want: "-1e+310"},
			// A number that fits a float64 keeps its fraction.
			{src: "!!float 1.5\n", want: "1.5"},
			{src: "!!float 7\n", want: "7.0"},
		} {
			out, err := codec.ToJSON([]byte(tc.src))
			require.NoErrorf(t, err, "%q", tc.src)
			assert.Equal(t, tc.want, string(out), "%q", tc.src)
		}
	})

	t.Run("and an int tag on a wide integer still reads as a big.Int", func(t *testing.T) {
		var got any
		require.NoError(t, yaml.Unmarshal([]byte("a: !!int 123456789012345678901\n"), &got))
		assert.IsType(t, new(big.Int), got.(map[string]any)["a"])
	})
}

// TestFixedAnAnchorBetweenATagAndItsScalarKeepsTheText checks
// that an anchor between a tag and its scalar does not change the scalar's type.
//
// A tag that resolves to nothing leaves its scalar as text, so "!foo true" is the string "true".
// "!foo &a1 true" and "&a1 !foo true" give the same string.
func TestFixedAnAnchorBetweenATagAndItsScalarKeepsTheText(t *testing.T) {
	t.Run("the order of the two properties does not matter", func(t *testing.T) {
		for _, src := range []string{
			"!foo true\n", "!foo &a1 true\n", "&a1 !foo true\n",
			"!<!foo> &a1 true\n", "! &a1 true\n", "!!str &a1 true\n",
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, "true", got, "%q", src)
		}
	})

	t.Run("in a mapping, a sequence, a flow collection and through an alias", func(t *testing.T) {
		for src, want := range map[string]any{
			"a: !foo &a1 12\n":         map[string]any{"a": "12"},
			"- !foo &a1 12\n":          []any{"12"},
			"{a: !foo &a1 12}\n":       map[string]any{"a": "12"},
			"a: !foo &a1 12\nb: *a1\n": map[string]any{"a": "12", "b": "12"},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("and a tag that does resolve still types its scalar", func(t *testing.T) {
		for src, want := range map[string]any{
			"!!int &a1 12\n":     uint64(12), // "!!int" gives the Go type of the untagged number.
			"!!float &a1 12\n":   float64(12),
			"!!seq &a1 [1, 2]\n": []any{uint64(1), uint64(2)},
			"!foo &a1 [1, 2]\n":  []any{uint64(1), uint64(2)},
			"!foo &a1 |\n  x\n":  "x\n",
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})
}

// TestFixedAQuotedExplicitKeyTakesABlockScalarValue checks
// that "? \"a\"" over ": >-" reads as "? a" over the same lines does.
//
// The scanner measures the lines of a value against the column of its entry.
// For an explicit key that column is the ":" on the next line, and not the quote in column 3.
// Measured from the quote, content in column 3 would end the scalar before its first line.
func TestFixedAQuotedExplicitKeyTakesABlockScalarValue(t *testing.T) {
	t.Run("the shapes that were refused", func(t *testing.T) {
		for _, src := range []string{
			"? \"a\"\n: >-\n  x\n",
			"? 'a'\n: >-\n  x\n",
			"? \"a\"\n: |\n  x\n",
			"a:\n  ? \"b\"\n  : >-\n    x\n",
			"- ? \"a\"\n  : >-\n    x\n",
			"? \"a\"\n: &an >-\n  x\n",
			"? \"a\"\n: !!str >-\n  x\n",
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		}
	})

	t.Run("the value is the block scalar and not an empty string", func(t *testing.T) {
		for src, want := range map[string]any{
			"? \"a\"\n: >-\n  x\n":               map[string]any{"a": "x"},
			"? 'a'\n: >-\n  x\n":                 map[string]any{"a": "x"},
			"? \"a\"\n: |\n  x\n":                map[string]any{"a": "x\n"},
			"? a\n: >-\n  x\n":                   map[string]any{"a": "x"},
			"\"a\": >-\n  x\n":                   map[string]any{"a": "x"},
			"? \"a\"\n: >-\n  x\n? \"b\"\n: 1\n": map[string]any{"a": "x", "b": uint64(1)},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("a key on the ':' line still measures from the key", func(t *testing.T) {
		// "&a :" cuts the key into several tokens,
		// and the value's lines are measured from the '&' and not from the name after it.
		for src, want := range map[string]any{
			"&a :\n":              map[any]any{nil: nil},
			"\"a\": >-\n  x\n":    map[string]any{"a": "x"},
			"a: >-\n  x\n":        map[string]any{"a": "x"},
			"? \"a\"\n: [1]\n":    map[string]any{"a": []any{uint64(1)}},
			"? &a x\n: >-\n  y\n": map[string]any{"x": "y"},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})
}

// TestFixedACommentOnAnExplicitKeysColonLineIsKept checks a comment on the ":" line of an explicit entry
// whose value is below it.
//
// The parser attaches the comment to the entry and not to the value.
// The value begins on a later line, so there the comment would become a head comment
// and take the slot of a head comment written under it.
func TestFixedACommentOnAnExplicitKeysColonLineIsKept(t *testing.T) {
	for src, renders := range map[string]string{
		"? a\n: # c3\n  v\n":   "? a\n: # c3\n  v\n",
		"? a\n: # c3\n  - 1\n": "? a\n: # c3\n- 1\n",
		"?\n: #c1\n":           "?\n: #c1\n",
		// The other positions of the comment.
		"a: # c3\n  v\n":   "a: v # c3\n",
		"a: # c3\n  - 1\n": "a: # c3\n- 1\n",
		"? a\n: v # c3\n":  "? a\n: v # c3\n",
		"? a # c3\n: v\n":  "? a # c3\n: v\n",
	} {
		once := renderOnce(t, src)
		assert.Equal(t, renders, once, "%q", src)

		assert.Equal(t, once, renderOnce(t, once), "%q: the rendering settles", src)
	}

	t.Run("the value is unchanged", func(t *testing.T) {
		for src, want := range map[string]any{
			"? a\n: # c3\n  v\n":   map[string]any{"a": "v"},
			"? a\n: # c3\n  - 1\n": map[string]any{"a": []any{uint64(1)}},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})
}

// TestFixedALocalTagBeforeAnAnchorTypesItsScalar checks that a local or non-specific tag keeps its scalar as text,
// on either side of an anchor.
//
// The cases cover each form of the tag with and without the anchor, so that one form cannot break while another works.
func TestFixedALocalTagBeforeAnAnchorTypesItsScalar(t *testing.T) {
	for _, src := range []string{
		// The tag before the anchor.
		"!foo &a1 true\n",
		"! &a1 true\n",
		"!<!foo> &a1 true\n",
		// The anchor before the tag.
		"&a1 !foo true\n",
		// No anchor at all.
		"!foo true\n",
		"! true\n",
		// A secondary tag.
		"!!str &a1 true\n",
	} {
		var got any
		require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		assert.Equalf(t, "true", got, "%q", src)
	}

	t.Run("in every context", func(t *testing.T) {
		for src, want := range map[string]any{
			"a: !foo &a1 true\n":   map[string]any{"a": "true"},
			"- !foo &a1 true\n":    []any{"true"},
			"{a: !foo &a1 true}\n": map[string]any{"a": "true"},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equalf(t, want, got, "%q", src)
		}
	})
}

// TestFixedABinaryTagReadsIntoAGoByteSlice checks that "!!binary" decodes into a []byte.
func TestFixedABinaryTagReadsIntoAGoByteSlice(t *testing.T) {
	const src = "a: !!binary aGVsbG8=\n"

	t.Run("into a field, a typed map and a slice element", func(t *testing.T) {
		var into struct {
			A []byte `yaml:"a"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(src), &into))
		assert.Equal(t, []byte("hello"), into.A)

		var byName map[string][]byte
		require.NoError(t, yaml.Unmarshal([]byte(src), &byName))
		assert.Equal(t, map[string][]byte{"a": []byte("hello")}, byName)

		var items [][]byte
		require.NoError(t, yaml.Unmarshal([]byte("- !!binary aGVsbG8=\n"), &items))
		assert.Equal(t, [][]byte{[]byte("hello")}, items)
	})

	t.Run("and the other destinations read it", func(t *testing.T) {
		var loose any
		require.NoError(t, yaml.Unmarshal([]byte(src), &loose))
		// An any receives a codec.Base64, which holds the encoded text.
		// It is comparable, so it can key a mapping, and it tells the encoder that the value is binary.
		assert.Equal(t, map[string]any{"a": codec.Base64("aGVsbG8=")}, loose)

		var timed struct {
			T time.Time `yaml:"t"`
		}
		require.NoError(t, yaml.Unmarshal([]byte("t: !!timestamp 2001-12-14\n"), &timed))
		assert.Equal(t, time.Date(2001, time.December, 14, 0, 0, 0, 0, time.UTC), timed.T)
	})
}

// TestFixedAVersionDirectiveLeavesTheRootBlockScalarAlone checks
// that a "%YAML" directive does not change the type of a block scalar at the root.
//
// A block scalar is a string under every schema.
// The directive types the plain scalars of its document again,
// and the content of a block scalar must not be one of them:
// "%YAML 1.1" over "---" over ">-" over " null" is the string "null".
func TestFixedAVersionDirectiveLeavesTheRootBlockScalarAlone(t *testing.T) {
	t.Run("every content the schema would have resolved", func(t *testing.T) {
		for _, text := range []string{"null", "~", "True", "yes", "5", "1.5", "0100", "x", "x y", "null x"} {
			for _, header := range []string{">-", "|-"} {
				src := "%YAML 1.1\n---\n" + header + "\n " + text + "\n"
				wellFormed(t, src)

				var got any
				require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
				assert.Equal(t, text, got, "%q", src)
			}
		}
	})

	t.Run("under either version, and with the body nested", func(t *testing.T) {
		for src, want := range map[string]any{
			"%YAML 1.2\n---\n>-\n null\n":                   "null",
			">-\n null\n":                                   "null",
			"---\n>-\n null\n":                              "null",
			"%TAG !e! tag:yaml.org,2002:\n---\n>-\n null\n": "null",
			"%YAML 1.1\n---\nk: >-\n  null\n":               map[string]any{"k": "null"},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("and the schema still reaches every plain scalar after the directive", func(t *testing.T) {
		// The directive depends on typing the plain scalars again: YAML 1.1 reads "0100" as 64 where 1.2 reads 100.
		for src, want := range map[string]any{
			"%YAML 1.1\n---\n0100\n":    uint64(64),
			"%YAML 1.2\n---\n0100\n":    uint64(100),
			"%YAML 1.1\n---\nyes\n":     true,
			"%YAML 1.2\n---\nyes\n":     "yes",
			"%YAML 1.1\n---\nk: 0100\n": map[string]any{"k": uint64(64)},
			// A plain scalar after one or two block scalars resolves too.
			"%YAML 1.1\n---\na: >-\n  null\nb: 0100\n": map[string]any{"a": "null", "b": uint64(64)},
			"%YAML 1.1\n---\na: >-\n  null\nb: |-\n  yes\nc: 0100\n": map[string]any{
				"a": "null", "b": "yes", "c": uint64(64),
			},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})
}

// TestFixedATagOnItsOwnLineTakesTheBlockScalarUnderIt checks a tag on its own line over a block scalar.
//
// Sections 6.9.1 and 8.1 allow it:
// a node's properties may be on their own line, and the node below may be a block scalar.
// The parser groups the two lines differently from "!!null >" on one line, and both forms must read alike.
func TestFixedATagOnItsOwnLineTakesTheBlockScalarUnderIt(t *testing.T) {
	t.Run("the shapes that were refused", func(t *testing.T) {
		for src, want := range map[string]any{
			"!!null\n>\n":           nil,
			"!!str\n>-\n x\n":       "x",
			"!!int\n>-\n 5\n":       uint64(5),
			"!!bool\n>-\n true\n":   true,
			"!!null\n|\n":           nil,
			"k: !!null\n  >\n":      map[string]any{"k": nil},
			"- !!str\n  >-\n   x\n": []any{"x"},
			// The version directive does not change a block scalar under a tag either.
			"%YAML 1.1\n---\n!!str\n>-\n null\n": "null",
		} {
			wellFormed(t, src)

			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("the other spellings read", func(t *testing.T) {
		for src, want := range map[string]any{
			"!!null >\n":     nil,
			"!foo\n>\n":      "",
			"&a\n>\n":        "",
			"!!seq\n>\n":     "",
			"!!str >-\n x\n": "x",
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("and what the tag cannot hold is still refused, at the tag", func(t *testing.T) {
		// One case has a value the tag cannot read, and the other a node of the wrong kind.
		// Both parse, and decoding returns the error.
		for src, says := range map[string]string{
			"!!null\n>-\n x\n": `cannot read "x" as !!null`,
			"!!null\n[1]\n":    "!!null does not support this kind of node",
		} {
			_, perr := parser.ParseBytes([]byte(src), parser.WithComments())
			require.NoErrorf(t, perr, "%q parses", src)

			var got any
			err := yaml.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Contains(t, err.Error(), says, "%q", src)
		}
	})
}

// TestFixedAMappingKeyWrittenEmptyIsRead checks that an empty key reads in every position,
// whatever is on the line above.
//
// Section 7.4.2 puts an implicit key on the line of its ':', so a node on the line above is not the key.
// An explicit key is the exception: "? a" over ": 2" puts the two on separate lines.
func TestFixedAMappingKeyWrittenEmptyIsRead(t *testing.T) {
	t.Run("every position", func(t *testing.T) {
		for src, want := range map[string]any{
			// The line above ends on an empty value, an anchor, or a tagged scalar.
			"a:\n: 2\n":                           map[any]any{"a": nil, nil: uint64(2)},
			"k: &a1\n: 1\n":                       map[any]any{"k": nil, nil: uint64(1)},
			"false: !!bool false\n: &a1 !!null\n": map[any]any{false: false, nil: nil},
			// The empty key opens the mapping, or follows a plain entry.
			": a\n":           map[any]any{nil: "a"},
			"a: 1\n: 2\n":     map[any]any{"a": uint64(1), nil: uint64(2)},
			"- k: 1\n  : 2\n": []any{map[any]any{"k": uint64(1), nil: uint64(2)}},
			// An anchored value with content, and nested.
			"k: &a1 x\n: 1\n":   map[any]any{"k": "x", nil: uint64(1)},
			"a:\n: 2\nb: 3\n":   map[any]any{"a": nil, nil: uint64(2), "b": uint64(3)},
			"x:\n  a:\n  : 2\n": map[string]any{"x": map[any]any{"a": nil, nil: uint64(2)}},
			"k: |\n  x\n: 1\n":  map[any]any{"k": "x\n", nil: uint64(1)},
		} {
			wellFormed(t, src)

			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("an explicit key still keys the ':' below it", func(t *testing.T) {
		for src, want := range map[string]any{
			"? a\n: 2\n":           map[string]any{"a": uint64(2)},
			"? a\n: 2\n? b\n: 3\n": map[string]any{"a": uint64(2), "b": uint64(3)},
			// "? [a]" is well-formed and does not decode, because a Go map cannot hold a sequence as a key.
			// A key on the ':' line is the key, with or without a property.
			"!!str foo: 1\n": map[string]any{"foo": uint64(1)},
			"&a1 x: 1\n":     map[string]any{"x": uint64(1)},
			// Inside a flow collection a ':' may stand on its own line.
			"{a: 1, : 2}\n": map[any]any{"a": uint64(1), nil: uint64(2)},
			"{: 1}\n":       map[any]any{nil: uint64(1)},
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})

	t.Run("and a node above a ':' is not taken as its key", func(t *testing.T) {
		// yamloracle.NewRecognizer, the reference parser, libfyaml 1.0.0b1 and go.yaml.in/yaml/v3 v3.0.5
		// all reject these.
		for _, src := range []string{"a Null\n: 1\n", "!x Null\n: 1\n", "!!str Null\n: 1\n"} {
			var got any
			assert.Errorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
		}
	})
}

// TestFixedABlockScalarInASequenceKeepsAnEmptyKeyApart checks
// that an empty key below a block scalar in a sequence renders on its own line.
//
// Written on the scalar's line, it would make the block scalar header invalid.
func TestFixedABlockScalarInASequenceKeepsAnEmptyKeyApart(t *testing.T) {
	for src, renders := range map[string]string{
		// The renderer writes the "-" in column 0, one left of the source, and the
		// stated width counts from it, so the content moves left with it.
		"a:\n - &a1 |1-\n   \n:\n":    "a:\n- &a1 |1-\n  \n:\n",
		"a:\n - |1-\n   \n:\n":        "a:\n- |1-\n  \n:\n",
		"a:\n - &a1 |1-\n   x\n:\n":   "a:\n- &a1 |1-\n  x\n:\n",
		"a:\n - &a1 |1\n   \n:\n":     "a:\n- &a1 |1\n  \n:\n",
		"a:\n - &a1 |1-\n   \nb: 1\n": "a:\n- &a1 |1-\n  \nb: 1\n",
	} {
		wellFormed(t, src)

		once := renderOnce(t, src)
		assert.Equal(t, renders, once, "%q", src)

		var before, after any
		require.NoErrorf(t, yaml.Unmarshal([]byte(src), &before), "%q", src)
		require.NoErrorf(t, yaml.Unmarshal([]byte(once), &after), "%q", once)
		assert.Equalf(t, before, after, "%q: the value survives", src)

		reread, err := parser.ParseBytes([]byte(once), parser.WithComments())
		require.NoErrorf(t, err, "%q: the rendering must parse", src)
		assert.Equal(t, once, reread.String(), "%q: and settle", src)
	}
}

// TestFixedABlockSequenceOnItsTagsLineIsRefused checks that a block sequence on the line of its tag,
// as in "!foo - 1", is an error.
//
// Section 8.2.1 puts s-l-comments between a node's properties and the collection under them.
// s-l-comments requires a line break, so a block sequence cannot begin on the line of its tag.
// The rule is the same for a tag that resolves and for a tag that does not.
func TestFixedABlockSequenceOnItsTagsLineIsRefused(t *testing.T) {
	t.Run("every spelling of the tag, and one message", func(t *testing.T) {
		for _, src := range []string{
			"!foo - 1\n", "!!int - 8\n", "! - 1\n", "!<x:y> - 1\n",
			"a: !foo - 1\n", "- !foo - 1\n", "- ! -\n",
		} {
			var got any
			err := yaml.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Contains(t, err.Error(),
				"a block sequence cannot start on the line of its tag", "%q", src)
		}
	})

	t.Run("written correctly it reads, and a '-' that is not an entry still does", func(t *testing.T) {
		for src, want := range map[string]any{
			"!foo\n- 1\n":    []any{uint64(1)},
			"a: !foo\n- 1\n": map[string]any{"a": []any{uint64(1)}},
			"!foo [1]\n":     []any{uint64(1)},
			"!foo -1\n":      "-1",
		} {
			var got any
			require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equal(t, want, got, "%q", src)
		}
	})
}

// TestFixedAVersionDirectiveIsScopedToOneDocument checks
// that a "%YAML" directive applies to the document it precedes and not to the next one.
//
// Documents are independent, and the scope of an anchor or a "%TAG" handle is one document too.
// The second document below is read under the core schema, where "yes" is a string.
//
// parser/version_test.go covers a scope that ends at "---" and one that ends at "...".
func TestFixedAVersionDirectiveIsScopedToOneDocument(t *testing.T) {
	t.Run("the directive stops at the document it opens", func(t *testing.T) {
		const src = "%YAML 1.1\n---\na: yes\n---\nb: yes\n"

		wellFormed(t, src)

		got := readTheStream(t, src)
		require.Len(t, got, 2)
		assert.Equal(t, map[string]any{"a": true}, got[0], "the first document declares 1.1")
		assert.Equal(t, map[string]any{"b": "yes"}, got[1],
			"the second declares nothing and is read under the core schema")
	})

	t.Run("and a document end does not have to say so", func(t *testing.T) {
		// The parser has already cut the tokens of the next document when it reads the "...",
		// so it must type them again.
		assert.Equal(t, []any{map[string]any{"a": true}, map[string]any{"b": "yes"}},
			readTheStream(t, "%YAML 1.1\n---\na: yes\n...\nb: yes\n"))
	})

	t.Run("which is what each document means on its own", func(t *testing.T) {
		// The same two documents, written apart.
		assert.Equal(t, []any{map[string]any{"a": true}}, readTheStream(t, "%YAML 1.1\n---\na: yes\n"))
		assert.Equal(t, []any{map[string]any{"b": "yes"}}, readTheStream(t, "b: yes\n"))
	})

	t.Run("an anchor and a tag handle are scoped the same way", func(t *testing.T) {
		var v any
		err := yaml.Unmarshal([]byte("a: &x 1\n---\nb: *x\n"), &v)
		require.Error(t, err, "an anchor does not reach the next document")
		assert.Contains(t, err.Error(), `could not find alias "x"`)

		_, herr := parser.ParseBytes(
			[]byte("%TAG !e! tag:yaml.org,2002:\n---\na: !e!str 1\n---\nb: !e!str 2\n"),
			parser.WithComments())
		require.Error(t, herr, "a handle does not reach the next document")
		assert.Contains(t, herr.Error(), "tag handle !e! is not defined")
	})

	t.Run("each document declaring its own reads under it", func(t *testing.T) {
		const both = "%YAML 1.1\n---\na: yes\n...\n%YAML 1.1\n---\nb: yes\n"

		wellFormed(t, both)
		assert.Equal(t, []any{map[string]any{"a": true}, map[string]any{"b": true}}, readTheStream(t, both))
	})
}

// TestFixedAMergeSequenceSharingAKeyReadsEverywhere checks that two mappings in a merge sequence may share a key.
//
// Under the YAML 1.1 merge type the earlier mapping wins.
// The unique keys of section 3.2.1.1 apply within one mapping, and not across the mappings of a merge sequence.
func TestFixedAMergeSequenceSharingAKeyReadsEverywhere(t *testing.T) {
	// "<<" is the merge key under YAML 1.1 only.
	// Under the core schema these documents hold a key named "<<" and merge nothing.
	//
	// The other key is "w" and not "y", because YAML 1.1 resolves "y" to the boolean true.
	t.Run("a shared key reads the same into a typed map and an any", func(t *testing.T) {
		const src = "%YAML 1.1\n---\n<<: [{x: 1}, {x: 2}]\nw: 3\n"

		want := map[string]any{"x": uint64(1), "w": uint64(3)}

		var walked any
		require.NoError(t, codec.Unmarshal([]byte(src), &walked))
		assert.Equal(t, want, walked, "the earlier mapping wins, which is the 1.1 rule")

		var typed map[string]any
		require.NoError(t, codec.Unmarshal([]byte(src), &typed))
		assert.Equal(t, want, typed, "and the typed map agrees now")
	})

	t.Run("sharing no key, every destination still reads it", func(t *testing.T) {
		const src = "%YAML 1.1\n---\n<<: [{x: 1}, {z: 2}]\nw: 3\n"

		want := map[string]any{"x": uint64(1), "w": uint64(3), "z": uint64(2)}

		var walked any
		require.NoError(t, codec.Unmarshal([]byte(src), &walked))
		assert.Equal(t, want, walked)

		var typed map[string]any
		require.NoError(t, codec.Unmarshal([]byte(src), &typed))
		assert.Equal(t, want, typed)
	})

	t.Run("and a key repeated in one mapping is still refused", func(t *testing.T) {
		// A key written twice in one mapping is a repeat under section 3.2.1.1, merged or not.
		var typed map[string]any
		err := codec.Unmarshal([]byte("%YAML 1.1\n---\n<<: {x: 1, x: 2}\n"), &typed)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"x" already defined`)
	})
}

// TestFixedAMergeKeyIsAnOrdinaryKeyUnderYAML12 checks that without a "%YAML 1.1" directive,
// "<<" is an ordinary key and nothing merges.
//
// tag:yaml.org,2002:merge is a YAML 1.1 type, which YAML 1.2 dropped.
// libfyaml 1.0.0b1 reads "<<" as a two-character key in its 1.2 mode too.
//
// The cases cover each kind of value: an alias, a mapping, a sequence, a scalar and no value, in block and in flow.
// A merge under the core schema would show up here as a missing key.
func TestFixedAMergeKeyIsAnOrdinaryKeyUnderYAML12(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want map[string]any
	}{
		{
			name: "an alias to a mapping",
			src:  "base: &b {a: 1}\nd:\n  <<: *b\n  c: 2\n",
			want: map[string]any{
				"base": map[string]any{"a": uint64(1)},
				"d":    map[string]any{"<<": map[string]any{"a": uint64(1)}, "c": uint64(2)},
			},
		},
		{
			name: "a mapping written in place",
			src:  "d:\n  <<: {a: 1}\n  c: 2\n",
			want: map[string]any{"d": map[string]any{"<<": map[string]any{"a": uint64(1)}, "c": uint64(2)}},
		},
		{
			name: "the same mapping in flow",
			src:  "d: {<<: {a: 1}, c: 2}\n",
			want: map[string]any{"d": map[string]any{"<<": map[string]any{"a": uint64(1)}, "c": uint64(2)}},
		},
		{
			// The key a merge would add stays under "<<", and the mapping's own "a" keeps its value.
			// Under YAML 1.1 this document reads {"a": 9}.
			name: "a key the merge would have overridden",
			src:  "base: &b {a: 1}\nd:\n  <<: *b\n  a: 9\n",
			want: map[string]any{
				"base": map[string]any{"a": uint64(1)},
				"d":    map[string]any{"<<": map[string]any{"a": uint64(1)}, "a": uint64(9)},
			},
		},
		{
			name: "a sequence of mappings",
			src:  "d:\n  <<: [{a: 1}, {b: 2}]\n",
			want: map[string]any{"d": map[string]any{
				"<<": []any{map[string]any{"a": uint64(1)}, map[string]any{"b": uint64(2)}},
			}},
		},
		{
			// YAML 1.1 rejects this with "int was used where mapping is expected".
			// See yamlbuild.TagMergeNonMapping.
			name: "a scalar, which 1.1 has no merge for",
			src:  "<<: 1\n",
			want: map[string]any{"<<": uint64(1)},
		},
		{
			name: "no value at all",
			src:  "<<:\n",
			want: map[string]any{"<<": nil},
		},
		{
			name: "the long spelling, which reads the same",
			src:  "? <<\n: {a: 1}\nc: 2\n",
			want: map[string]any{"<<": map[string]any{"a": uint64(1)}, "c": uint64(2)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, src := range []string{tc.src, "%YAML 1.2\n---\n" + tc.src} {
				var walked any
				require.NoErrorf(t, codec.Unmarshal([]byte(src), &walked), "%q", src)
				assert.Equalf(t, tc.want, walked, "the walk: %q", src)

				for _, path := range decodePaths() {
					var typed map[string]any
					require.NoErrorf(t, codec.Unmarshal([]byte(src), &typed, path.opts...), "%q", src)
					assert.Equalf(t, tc.want, typed, "%s: %q", path.name, src)
				}
			}
		})
	}

	t.Run("a quoted merge key reads the same as a bare one", func(t *testing.T) {
		var got any
		require.NoError(t, codec.Unmarshal([]byte("\"<<\": {a: 1}\nc: 2\n"), &got))
		assert.Equal(t, map[string]any{"<<": map[string]any{"a": uint64(1)}, "c": uint64(2)}, got)
	})

	t.Run("a %YAML 1.2 directive overrides WithYAMLVersion(YAML11)", func(t *testing.T) {
		// The directive overrides the option, as in libfyaml.
		// Without the directive the same option merges: see TestFixedAMergeKeyResolvesUnderYAML11.
		const src = "%YAML 1.2\n---\nd:\n  <<: {a: 1}\n  c: 2\n"

		var got any
		require.NoError(t, codec.Unmarshal([]byte(src), &got,
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML11))))
		assert.Equal(t, map[string]any{
			"d": map[string]any{"<<": map[string]any{"a": uint64(1)}, "c": uint64(2)},
		}, got)
	})
}

// TestFixedAMergeKeyResolvesUnderYAML11 checks that under "%YAML 1.1" a "<<" entry merges,
// and that merging anything but a mapping is an error.
//
// A merge needs one of three things:
// the directive, parser.WithYAMLVersion(YAML11) on a document that declares no version,
// or a written "!!merge" tag, which names the type under any version.
//
// "<<: 1" is therefore a valid document under YAML 1.2 and an error under 1.1.
// See yamlbuild.TagMergeNonMapping.
func TestFixedAMergeKeyResolvesUnderYAML11(t *testing.T) {
	t.Run("the directive merges", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			src  string
			want map[string]any
		}{
			{
				name: "an alias to a mapping",
				src:  "base: &b {a: 1}\nd:\n  <<: *b\n  c: 2\n",
				want: map[string]any{
					"base": map[string]any{"a": uint64(1)},
					"d":    map[string]any{"a": uint64(1), "c": uint64(2)},
				},
			},
			{
				name: "a mapping written in place",
				src:  "d:\n  <<: {a: 1}\n  c: 2\n",
				want: map[string]any{"d": map[string]any{"a": uint64(1), "c": uint64(2)}},
			},
			{
				// YAML 1.1 gives a mapping's own keys precedence over the keys "<<" adds.
				name: "the mapping's own key winning",
				src:  "base: &b {a: 1}\nd:\n  <<: *b\n  a: 9\n",
				want: map[string]any{
					"base": map[string]any{"a": uint64(1)},
					"d":    map[string]any{"a": uint64(9)},
				},
			},
			{
				// Among the merged mappings the earlier wins: "a" comes from *x.
				name: "a sequence of mappings, the earlier winning",
				src:  "x: &x {a: 1}\nz: &z {a: 2, b: 3}\nd:\n  <<: [*x, *z]\n",
				want: map[string]any{
					"x": map[string]any{"a": uint64(1)},
					"z": map[string]any{"a": uint64(2), "b": uint64(3)},
					"d": map[string]any{"a": uint64(1), "b": uint64(3)},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := "%YAML 1.1\n---\n" + tc.src

				var walked any
				require.NoError(t, codec.Unmarshal([]byte(src), &walked))
				assert.Equal(t, tc.want, walked, "the walk")

				for _, path := range decodePaths() {
					var typed map[string]any
					require.NoError(t, codec.Unmarshal([]byte(src), &typed, path.opts...))
					assert.Equal(t, tc.want, typed, path.name)
				}
			})
		}
	})

	t.Run("WithYAMLVersion(YAML11) merges a document that declares nothing", func(t *testing.T) {
		var got any
		require.NoError(t, codec.Unmarshal([]byte("d:\n  <<: {a: 1}\n  c: 2\n"), &got,
			codec.WithParserOptions(parser.WithYAMLVersion(parser.YAML11))))
		assert.Equal(t, map[string]any{"d": map[string]any{"a": uint64(1), "c": uint64(2)}}, got)
	})

	t.Run("a written !!merge tag merges under any version", func(t *testing.T) {
		// The tag names tag:yaml.org,2002:merge, and a written tag does not depend on the YAML version.
		// ast.TagNode.IsMergeKey reads the URI.
		for _, src := range []string{
			"!!merge <<: {a: 1}\nc: 2\n",
			"%YAML 1.2\n---\n!!merge <<: {a: 1}\nc: 2\n",
		} {
			var got any
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equalf(t, map[string]any{"a": uint64(1), "c": uint64(2)}, got, "%q", src)
		}
	})

	t.Run("!!merge on anything but a merge key is refused", func(t *testing.T) {
		for _, src := range []string{
			"!!merge k: {a: 1}\n",
			"!!merge \"<<\": {a: 1}\n",
		} {
			var got any
			err := codec.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), "a !!merge tag must stand on '<<'", "%q", src)
		}
	})

	t.Run("merging something that is not a mapping is refused", func(t *testing.T) {
		// The message names the type found in place of a mapping.
		// The column depends on the destination, so the test checks only the message.
		//
		// TestFixedMergingNullIsRefusedOnEveryPath covers "<<:" with no value.
		for _, src := range []string{
			"<<: 1\n",
			"<<: x\n",
			"<<: [x]\n",
			"<<: [[x]]\n",
			"<<: [{a: 1}, [x]]\n",
		} {
			full := "%YAML 1.1\n---\n" + src

			var walked any
			werr := codec.Unmarshal([]byte(full), &walked)
			require.Errorf(t, werr, "the walk reads %q", src)
			assert.Containsf(t, werr.Error(), "where mapping is expected", "%q", src)

			for _, path := range decodePaths() {
				var typed map[string]any
				terr := codec.Unmarshal([]byte(full), &typed, path.opts...)
				require.Errorf(t, terr, "%s reads %q", path.name, src)
				assert.Containsf(t, terr.Error(), "where mapping is expected", "%q", src)
			}

			// Under the core schema, the same bytes are an ordinary key with an ordinary value.
			var under12 any
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &under12), "%q", src)
		}
	})
}

// TestFixedATabSeparatesAsASpaceDoes checks that a tab ends a node's tag or anchor, as a space does.
//
// Section 6.1 puts the tab in s-white, and s-separate-in-line is s-white+.
// Without this rule, "a: &n<TAB>x" would name the anchor "nx" on an empty node and lose the value.
func TestFixedATabSeparatesAsASpaceDoes(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want map[string]any
	}{
		{"a: !!str\tx\n", map[string]any{"a": "x"}},
		{"a: &n\tx\n", map[string]any{"a": "x"}},
		{"a: &n\tx\nb: *n\n", map[string]any{"a": "x", "b": "x"}},
		{"a: !!str x\n", map[string]any{"a": "x"}},
		{"a:\tx\n", map[string]any{"a": "x"}},
	} {
		var got map[string]any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}
}

// TestFixedATabOpensABlockScalarAfterAnAnchor checks that a block scalar header may follow an anchor and a tab.
//
// "&a1<TAB>>-" holds the anchor "a1" and the header ">-", and not an anchor named "a1>-".
// The content " , a" shows the difference: block content may begin with a ",", and a plain scalar may not.
// The other cases replace the tab with a space, the anchor with a tag, or the content with a plain word.
func TestFixedATabOpensABlockScalarAfterAnAnchor(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"&a1\t>-\n , a\n", ", a"},
		{"&a1\t>-\n  , a\n", ", a"},
		{"&a1 >-\n , a\n", ", a"},
		{"!!str\t>-\n , a\n", ", a"},
		{"&a1\t>-\n x\n", "x"},
	} {
		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}
}

// TestFixedTwoCollectionKeysAreTwoKeys checks that two different collections used as keys in one mapping are two keys.
//
// Section 3.2.1.1 makes two keys equal when they resolve to the same node, and two different mappings do not.
// An empty key is a real key, so a second one in the same mapping is a duplicate.
func TestFixedTwoCollectionKeysAreTwoKeys(t *testing.T) {
	t.Run("two collection keys are two, and neither decodes", func(t *testing.T) {
		// The parser accepts the document, which shows that the two keys differ.
		// The decoder rejects it, because a collection cannot be a key in a Go map.
		const src = `{{"": 0}: a, {"": 1}: b}` + "\n"

		_, err := parser.ParseBytes([]byte(src))
		require.NoError(t, err)

		var got any
		assert.Error(t, codec.Unmarshal([]byte(src), &got), "read %v", got)
	})

	t.Run("a repeated empty key is still a duplicate", func(t *testing.T) {
		var got any
		err := codec.Unmarshal([]byte(": a\n: b\n"), &got)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "already defined")
	})
}

// TestFixedARepeatedCollectionKeyIsRefused checks that a collection key written twice in one mapping is a duplicate.
//
// Section 3.2.1.1 makes two keys equal when they resolve to the same node, and two mappings with the same content do.
// Without the check, "{{a: 0}: 1, {a: 0}: 2}" would lose an entry without an error.
//
// The cases cover flow and block, and implicit and explicit keys.
// TestFixedACollectionKeyIsNamedByWhatItResolvesTo covers a repeat written in two different forms.
func TestFixedARepeatedCollectionKeyIsRefused(t *testing.T) {
	t.Run("eight spellings of the repeat are refused", func(t *testing.T) {
		for _, src := range []string{
			`{{a: 0}: 1, {a: 0}: 2}` + "\n",
			`{[""]: 1, [""]: 2}` + "\n",
			"{[a]: 1, [a]: 2}\n",
			"{[a, b]: 1, [a, b]: 2}\n",
			"? [a]\n: 1\n? [a]\n: 2\n",
			"? {a: 0}\n: 1\n? {a: 0}\n: 2\n",
			"[a]: 1\n[a]: 2\n",
			// An explicit key, then the same key written as an implicit one.
			"? [a]\n: 1\n[a]: 2\n",
		} {
			var got any
			err := codec.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q read %v", src, got)
			assert.Containsf(t, err.Error(), "already defined", "%q", src)
		}
	})

	// Collections that differ are different keys, and the parser accepts a mapping that holds several of them.
	t.Run("collections that differ are still two keys", func(t *testing.T) {
		// The test only parses them, because the decoder rejects any collection key.
		// The last is example 2.11 of the spec.
		for _, src := range []string{
			`{{a: 0}: 1, {a: 1}: 2}` + "\n",
			"{[a]: 1, [b]: 2}\n",
			"{[a]: 1, [a, b]: 2}\n",
			`{{"": 0}: a, {"": 1}: b}` + "\n",
			"? - Detroit Tigers\n  - Chicago cubs\n: - 2001-07-23\n" +
				"? [ New York Yankees,\n    Atlanta Braves ]\n" +
				": [ 2001-07-02, 2001-08-12,\n    2001-08-14 ]\n",
		} {
			_, err := parser.ParseBytes([]byte(src))
			assert.NoErrorf(t, err, "%q parses", src)
		}
	})
}

// TestFixedACollectionKeyIsNamedByWhatItResolvesTo checks
// that two collection keys are compared by the nodes they build, and not by their source text.
//
// Section 3.2.1.1 makes two keys equal when they resolve to the same node.
// "[a]", "[ a ]", "[a,]" and "[\"a\"]" are one key, and the block sequences "- a" and "- b" are two.
// [ast.KeyIdentity] implements the rule.
// It identifies a scalar by its type and canonical form,
// and a collection by its kind and the identities of its members in order.
//
// The test decodes each shape through the walk and through the tree,
// and expects the same message and position from both.
//
// NOTE: no other implementation confirms these expectations, which follow from section 3.2.1.1 alone.
// libfyaml 1.0.0b1 cannot hash a collection key and fails with a Python traceback.
// go.yaml.in/yaml/v3 v3.0.5 rejects one as "invalid map key".
// perlref checks the syntax and not the meaning.
func TestFixedACollectionKeyIsNamedByWhatItResolvesTo(t *testing.T) {
	t.Run("two spellings of one key are one key", func(t *testing.T) {
		for _, tc := range []struct{ src, says string }{
			// Spaces alone.
			{"{[a]: 1, [ a ]: 2}\n", `[1:10] mapping key "[a]" already defined at [1:2]`},
			{"[a]: 1\n[ a ]: 2\n", `[2:1] mapping key "[a]" already defined at [1:1]`},
			{"? [a]\n: 1\n? [ a ]\n: 2\n", `[3:1] mapping key "[a]" already defined at [1:1]`},
			// A trailing comma, which section 7.4 allows and which adds no entry.
			{"{[a]: 1, [a,]: 2}\n", `[1:10] mapping key "[a]" already defined at [1:2]`},
			// Quotes, which do not change the node.
			{`{[a]: 1, ["a"]: 2}` + "\n", `[1:10] mapping key "[\"a\"]" already defined at [1:2]`},
			{`{['a']: 1, ["a"]: 2}` + "\n", `[1:12] mapping key "[\"a\"]" already defined at [1:2]`},
			// A tag that names the type the scalar resolves to.
			{"{[1]: x, [!!int 1]: y}\n", `[1:10] mapping key "[!!int 1]" already defined at [1:2]`},
			// A mapping key, with the space inside it.
			{"{{a: 0}: 1, {a: 0 }: 2}\n", `[1:13] mapping key "{a: 0}" already defined at [1:2]`},
		} {
			assertBothPathsSay(t, tc.src, tc.says)
		}
	})

	t.Run("two block collection keys are two keys", func(t *testing.T) {
		// The parser records no repeat, which shows that the two keys differ.
		// The test does not decode them, because a collection cannot be a key in a Go map.
		for _, src := range []string{
			"? - a\n: 1\n? - b\n: 2\n",
			"?\n  a: 0\n: 1\n?\n  b: 0\n: 2\n",
			// A block key beside a flow key.
			"? - a\n: 1\n? [b]\n: 2\n",
		} {
			file, err := parser.ParseBytes([]byte(src))
			require.NoErrorf(t, err, "%q", src)

			mapping, ok := file.Docs[0].Body.(*ast.MappingNode)
			require.Truef(t, ok, "%q", src)
			assert.Emptyf(t, mapping.Duplicates, "%q records no repeat", src)
		}
	})

	// A block scalar is a string, and its key is that string and not its header.
	// "? |-" over "  a" is therefore the same key as the plain "a".
	t.Run("a block scalar key is the string it folds to", func(t *testing.T) {
		for _, tc := range []struct{ src, says string }{
			{"? |-\n  a\n: 1\n? |-\n  a\n: 2\n", `[4:1] mapping key "a" already defined at [1:1]`},
			{"? |-\n  a\n: 1\n? >-\n  a\n: 2\n", `[4:1] mapping key "a" already defined at [1:1]`},
			{"? |-\n  a\n: 1\na: 2\n", `[4:1] mapping key "a" already defined at [1:1]`},
			{"a: 1\n? |-\n  a\n: 2\n", `[2:1] mapping key "a" already defined at [1:1]`},
		} {
			assertBothPathsSay(t, tc.src, tc.says)
		}

		// Two block scalars with different content are two keys.
		// "|" keeps the trailing break that "|-" strips, so "a\n" and "a" differ.
		for _, tc := range []struct {
			src  string
			want map[string]any
		}{
			{"? |-\n  a\n: 1\n? |-\n  b\n: 2\n", map[string]any{"a": uint64(1), "b": uint64(2)}},
			{"? |\n  a\n: 1\n? |-\n  a\n: 2\n", map[string]any{"a\n": uint64(1), "a": uint64(2)}},
		} {
			var got any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, tc.want, got, "%q", tc.src)
		}
	})
}

// treeOnly returns an option that makes codec.Unmarshal build the tree instead of walking the document.
//
// A decoder that holds a CustomUnmarshaler builds the tree.
// No document here holds a chan int, so the unmarshaler never runs.
func treeOnly() codec.DecodeOption {
	return codec.CustomUnmarshaler[chan int](func(*chan int, []byte) error { return nil })
}

// decodePath names one of the decoder's two paths, and holds the options that select it.
type decodePath struct {
	name string
	opts []codec.DecodeOption
}

// decodePaths returns the walk and the tree, for a destination the walk can fill.
func decodePaths() []decodePath {
	return []decodePath{
		{name: "the walk"},
		{name: "the tree", opts: []codec.DecodeOption{treeOnly()}},
	}
}

// assertBothPathsSay checks that decoding src through the walk and through the tree returns an error containing says.
//
// says includes the positions, so both paths must name the key alike and point to the same place.
func assertBothPathsSay(t *testing.T, src, says string) {
	t.Helper()

	var walked any
	err := codec.Unmarshal([]byte(src), &walked)
	require.Errorf(t, err, "the walk read %q as %v", src, walked)
	assert.Containsf(t, err.Error(), says, "the walk on %q", src)

	var loaded any
	err = codec.Unmarshal([]byte(src), &loaded, codec.UseOrderedMap(), treeOnly())
	require.Errorf(t, err, "the tree read %q as %v", src, loaded)
	assert.Containsf(t, err.Error(), says, "the tree on %q", src)
}

// TestFixedAnAliasKeyIsTheNodeItsAnchorNames checks
// that an alias used as a mapping key repeats the key its anchor names.
//
// Section 3.2.2.2 makes an alias the anchored node itself and not a copy of it.
// "&a x" and a later "*a" are therefore one key, and section 3.2.1.1 forbids the second.
// Without the check, "{&a x: 1, *a : 2}" would read as {x: 2}.
//
// A walk recycles the anchored node once its entry closes,
// so Parser.keepAnchorIdentity records the identity while the node is complete.
//
// The document aliases-in-flow-objects of the YAML Test Suite has this shape.
// The suite scores the event stream, where the document is legal.
// Unique keys are a rule of the load step: the parser reads the document and records the repeat on the mapping,
// and the decoder rejects it.
func TestFixedAnAliasKeyIsTheNodeItsAnchorNames(t *testing.T) {
	t.Run("an alias repeats the key its anchor named", func(t *testing.T) {
		for _, tc := range []struct{ src, says string }{
			// A scalar key is named by its value, so the message has "x" and not "*a".
			// A collection key is named by the alias, which the reader can find in the source.
			{"{&a x: 1, *a : 2}\n", `[1:11] mapping key "x" already defined at [1:2]`},
			{"a: &x s\n*x : p\n*x : q\n", `[3:1] mapping key "s" already defined at [2:1]`},
			{"a: &x [1,2]\n*x : p\n*x : q\n", `[3:1] mapping key "*x" already defined at [2:1]`},
			// The alias beside the same collection written out: one node in two forms.
			{"a: &x [1,2]\n[1, 2]: p\n*x : q\n", `[3:1] mapping key "*x" already defined at [2:1]`},
			{"{ &a [a, &b b]: *b, *a : [c, *b, d]}\n", `[1:21] mapping key "*a" already defined at [1:3]`},
			// The alias repeats a key written out below it, and not the key its anchor is on.
			{"k: &a1 n\n*a1 : 1\nn: 2\n", `[3:1] mapping key "n" already defined at [2:1]`},
			{"{&a1 x: 1, *a1 : 2}\n", `[1:12] mapping key "x" already defined at [1:2]`},
			// A float key is named by its canonical YAML form, ".inf", and not by Go's "+Inf".
			{"&a1 .inf: 1\n*a1 : 2\n", `[2:1] mapping key ".inf" already defined at [1:1]`},
			// No alias: an anchored key and the same key written out, then the key written twice.
			{"&a1 .inf: 1\n.inf: 2\n", `[2:1] mapping key ".inf" already defined at [1:1]`},
			{".inf: 1\n.inf: 2\n", `[2:1] mapping key ".inf" already defined at [1:1]`},
		} {
			assertBothPathsSay(t, tc.src, tc.says)
		}
	})

	// Two aliases to different anchors are two keys.
	// The walk must not name them from the recycled nodes:
	// both would read as empty sequences, and a valid document would be rejected.
	t.Run("aliases to different anchors are different keys", func(t *testing.T) {
		for _, tc := range []struct {
			src  string
			want map[string]any
		}{
			{
				"a: &x s\nb: &y t\n*x : p\n*y : q\n",
				map[string]any{"a": "s", "b": "t", "s": "p", "t": "q"},
			},
		} {
			var got any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, tc.want, got, "%q", tc.src)
		}

		// An alias to a collection is a collection key, so the document parses with two keys and does not decode.
		for _, src := range []string{
			"a: &x [1,2]\nb: &y [3,4]\n*x : p\n*y : q\n",
			"a: &x {k: 1}\nb: &y {k: 2}\n*x : p\n*y : q\n",
		} {
			file, err := parser.ParseBytes([]byte(src))
			require.NoErrorf(t, err, "%q", src)

			mapping, ok := file.Docs[0].Body.(*ast.MappingNode)
			require.Truef(t, ok, "%q", src)
			assert.Emptyf(t, mapping.Duplicates, "%q records no repeat", src)

			var got any
			assert.Errorf(t, codec.Unmarshal([]byte(src), &got), "%q read %v", src, got)
		}
	})
}

// TestFixedAnAnchoredFloatKeyKeepsItsSpelling checks that an anchor before a float key does not change the key's name.
//
// A float key is named by its canonical form, and the ".0" distinguishes it from an integer: "1.0: x" is keyed "1.0".
// TestFixedATagOnAKeyReachesAStructFieldAndKeepsItsType covers a tag before the key.
func TestFixedAnAnchoredFloatKeyKeepsItsSpelling(t *testing.T) {
	t.Run("a bare float key keeps its spelling", func(t *testing.T) {
		for _, tc := range []struct{ src, key string }{
			{src: "1.0: x\n", key: "1.0"},
			{src: "1e3: x\n", key: "1000.0"},
		} {
			var got map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, map[string]any{tc.key: "x"}, got, "%q", tc.src)
		}
	})

	t.Run("an anchored float key keeps it, on both decode paths", func(t *testing.T) {
		for _, tc := range []struct {
			src, key string
			val      float64
		}{
			{src: "&a1 1.0: x\n", key: "1.0", val: 1},
			{src: "{&a1 1.0: x}\n", key: "1.0", val: 1},
			{src: "&a1 1e3: x\n", key: "1000.0", val: 1000},
		} {
			// In an any the key is the float64 itself,
			// because a key that is not a string makes the mapping a map[any]any.
			// A destination keyed by strings holds the name.
			var walked any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &walked), "%q", tc.src)
			assert.Equalf(t, map[any]any{tc.val: "x"}, walked, "the walk: %q", tc.src)

			for _, path := range decodePaths() {
				var tree map[string]any
				require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &tree, path.opts...), "%q", tc.src)
				assert.Equalf(t, map[string]any{tc.key: "x"}, tree, "%s: %q", path.name, tc.src)
			}
		}
	})

	t.Run("and every adjacent key is named correctly", func(t *testing.T) {
		for _, tc := range []struct{ src, key string }{
			{src: "&a1 7: x\n", key: "7"},
			{src: "&a1 true: x\n", key: "true"},
			{src: "&a1 1.5: x\n", key: "1.5"},
			// The explicit form of the key.
			{src: "? &a1 1.0\n: x\n", key: "1.0"},
		} {
			var got map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, map[string]any{tc.key: "x"}, got, "%q", tc.src)
		}
	})
}

// TestFixedATagOnAKeyReachesAStructFieldAndKeepsItsType checks
// that the decoder and ToJSON resolve the tag on a key before naming it.
//
// "!!str x: 1" fills a struct field tagged "x".
// "!!float 1" is the float 1.0 and is named "1.0": skipping the tag would name it "1", like the integer.
// Every consumer calls [ast.KeyName], so they all follow the same rule.
func TestFixedATagOnAKeyReachesAStructFieldAndKeepsItsType(t *testing.T) {
	t.Run("a tagged key fills the field it names", func(t *testing.T) {
		type target struct {
			X any `yaml:"x"`
		}

		for _, src := range []string{
			"!!str x: 1\n",
			"!!str \"x\": 1\n",
			"? !!str x\n: 1\n",
			"&a1 !!str x: 1\n",
			"!foo x: 1\n",
			"! x: 1\n",
		} {
			var got target
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equalf(t, uint64(1), got.X, "%q", src)
		}
	})

	t.Run("a tag is resolved and not stripped", func(t *testing.T) {
		for _, tc := range []struct{ src, key string }{
			// Skipping the tag would name these after an integer.
			{"!!float 1: x\n", "1.0"},
			{"!!float 226: x\n", "226.0"},
			// A tag that agrees with the scalar changes nothing.
			{"!!float 1.0: x\n", "1.0"},
			{"!!float 226.0: x\n", "226.0"},
			{"!!int 226: x\n", "226"},
			{"!!str 226.0: x\n", "226.0"},
			{"!!bool True: x\n", "true"},
			{"!!null ~: x\n", "null"},
			// A timestamp is named in RFC 3339 in its own zone, as ToJSON
			// writes it, and a date with no zone is UTC.
			{"!!timestamp 2001-12-14: x\n", "2001-12-14T00:00:00Z"},
			// A binary key is named by its base64 text.
			{"!!binary aGVsbG8=: x\n", "aGVsbG8="},
		} {
			var got map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, map[string]any{tc.key: "x"}, got, "%q", tc.src)
		}

		// In an any the same key is a codec.Base64, which holds the same characters.
		// It is not a string, so the mapping is a map[any]any.
		var walked any
		require.NoError(t, codec.Unmarshal([]byte("!!binary aGVsbG8=: x\n"), &walked))
		assert.Equal(t, map[any]any{codec.Base64("aGVsbG8="): "x"}, walked)

		// A collection key is rejected in a map keyed by strings, because it has no name but the one Go prints.
		for _, src := range []string{"? [a, b]\n: v\n", "? {x: 1}\n: v\n"} {
			var typed map[string]any
			err := codec.Unmarshal([]byte(src), &typed)
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), "as a map key", "%q", src)
		}
	})

	// The decoder and ToJSON give the key the same name.
	t.Run("the decoder and ToJSON name a tagged float alike", func(t *testing.T) {
		const src = "!!float 226: x\n"

		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte(src), &got))
		assert.Equal(t, map[string]any{"226.0": "x"}, got)

		out, err := codec.ToJSON([]byte(src))
		require.NoError(t, err)
		assert.JSONEq(t, `{"226.0":"x"}`, string(out))
	})
}

// TestFixedAnAliasKeyIsNamedAsTheNodeItsAnchorNamed checks
// that an alias used as a key has the name of the anchored node.
//
// Section 3.2.2.2 makes an alias the node its anchor names.
// "*a1" on an anchored ".inf" is therefore named ".inf", and not "+Inf" as Go prints it,
// and an alias to "n" fills a struct field tagged "n".
//
// [ast.KeyName] reads [ast.AliasNode.Target] for this.
// On a walk, ast.Arena.Commit keeps the anchored node until the end of the document, which makes Target safe to read.
//
// [ast.KeyIdentity] must not read Target.
// An identity writes out the whole structure, and following aliases expands the alias graph exponentially.
// A name is a single scalar.
func TestFixedAnAliasKeyIsNamedAsTheNodeItsAnchorNamed(t *testing.T) {
	t.Run("an alias key keeps the spelling its anchor had", func(t *testing.T) {
		for _, tc := range []struct {
			src, key string
			val      float64
		}{
			{"a: &a1 .inf\n*a1 : v\n", ".inf", math.Inf(1)},
			{"a: &a1 1.0\n*a1 : v\n", "1.0", 1},
			{"a: &a1 1e3\n*a1 : v\n", "1000.0", 1000},
			// The explicit form.
			{"a: &a1 .inf\n? *a1\n: v\n", ".inf", math.Inf(1)},
		} {
			// In an any the key is the float64 its anchor names.
			// The map keyed by strings below holds the name.
			var walked any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &walked), "%q", tc.src)
			assert.Containsf(t, walked, tc.val, "the walk: %q", tc.src)

			for _, path := range decodePaths() {
				var tree map[string]any
				require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &tree, path.opts...), "%q", tc.src)
				assert.Containsf(t, tree, tc.key, "%s: %q", path.name, tc.src)
			}
		}
	})

	t.Run("an alias key reaches the struct field it names", func(t *testing.T) {
		type named struct {
			N any `yaml:"n"`
		}

		const src = "k: &a1 n\n*a1 : 1\n"

		var got named
		require.NoError(t, codec.Unmarshal([]byte(src), &got))
		assert.Equal(t, uint64(1), got.N, "the alias resolves to the key \"n\"")

		var walked any
		require.NoError(t, codec.Unmarshal([]byte(src), &walked))
		assert.Equal(t, map[string]any{"k": "n", "n": uint64(1)}, walked)
	})
}

// TestFixedAnExplicitKeyInsideAnExplicitKeyReads checks that an explicit key may hold another explicit key,
// in block and in flow.
//
// Section 8.2.2 puts the key of an explicit entry at s-l+block-indented(n, block-out).
// That production matches any block node, including a mapping with an explicit key.
// "? ? ? a" nests three deep.
func TestFixedAnExplicitKeyInsideAnExplicitKeyReads(t *testing.T) {
	t.Run("the nesting parses, in block and in flow", func(t *testing.T) {
		// Each of these documents has a mapping as a key.
		// It parses and does not decode, because a mapping cannot be a key in a Go map.
		for _, src := range []string{
			"?\n  ? a\n  : 0\n: v\n",
			"? ? a\n  : 1\n: 2\n",
			"? {? a: 1}\n: v\n",
			"{? {? a: 1}: v}\n",
			"? ? ? a\n",
		} {
			_, err := parser.ParseBytes([]byte(src))
			require.NoErrorf(t, err, "%q parses", src)

			var got any
			assert.Errorf(t, codec.Unmarshal([]byte(src), &got), "%q read %v", src, got)
		}
	})

	t.Run("the same key written any other way parses", func(t *testing.T) {
		for _, src := range []string{
			"?\n  a: 0\n: v\n",
			"? {a: 0}\n: v\n",
			"?\n  - a\n  - b\n: v\n",
		} {
			// None of these decodes either: a collection cannot be a key in a Go map.
			_, err := parser.ParseBytes([]byte(src))
			require.NoErrorf(t, err, "%q parses", src)

			var got any
			assert.Errorf(t, codec.Unmarshal([]byte(src), &got), "%q read %v", src, got)
		}
	})
}

// TestFixedABlankLineBeforeASequenceEntrySettles checks
// that a blank line above an empty "-" entry stays above it on every render.
//
// The entry has no content of its own, so the token after the "-" belongs to the enclosing mapping.
// The blank line must not move below the "-", in front of that token.
func TestFixedABlankLineBeforeASequenceEntrySettles(t *testing.T) {
	const src = ": &1\n\n-\n? \"\"\n"
	wellFormed(t, src)

	once := renderOnce(t, src)
	assert.Equal(t, ": &1\n\n- \n? \"\"\n:\n", once, "the first rendering keeps the blank line above the \"-\"")
	assert.Equal(t, once, renderOnce(t, once), "and so does the second")

	t.Run("a blank line between two entries survives", func(t *testing.T) {
		// A flow mapping reports no gap of its own, so the renderer reads the blank line from the entry's "-".
		const src = "- null\n- null\n\n- {\"1e3\": true}\n- 0.0\n"

		once := renderOnce(t, src)
		assert.Equal(t, src, once)
		assert.Equal(t, once, renderOnce(t, once), "the rendering settles")
	})

	t.Run("the value survives every rendering", func(t *testing.T) {
		want := map[any]any{"": nil, nil: []any{nil}}

		text := src
		for range 3 {
			var got any
			require.NoError(t, yaml.Unmarshal([]byte(text), &got))
			assert.Equal(t, want, got)
			text = renderOnce(t, text)
		}
	})
}

// TestFixedABlankLineBeforeACommentSettles checks that a blank line above a comment is kept on every render.
//
// The sequence's indentation decides whether the comment is the foot of the sequence or the head of the next entry.
// The renderer changes that indentation, so both kinds of comment must keep the blank line.
func TestFixedABlankLineBeforeACommentSettles(t *testing.T) {
	const src = "a:\n - x\n\n# c\nb: 1\n"
	wellFormed(t, src)

	once := renderOnce(t, src)
	assert.Equal(t, "a:\n- x\n\n# c\nb: 1\n", once, "the first rendering keeps the blank line")
	assert.Equal(t, once, renderOnce(t, once), "and so does the second")

	t.Run("the nearby shapes settle too", func(t *testing.T) {
		for _, tc := range []struct{ name, src string }{
			{name: "the renderer's own indentation", src: "a:\n- x\n\n# c\nb: 1\n"},
			{name: "a nested mapping", src: "a:\n b: 1\n\n# c\nc: 2\n"},
			{name: "nothing after the comment", src: "a:\n - x\n\n# c\n"},
		} {
			once := renderOnce(t, tc.src)
			assert.Equalf(t, once, renderOnce(t, once), "%s: %q", tc.name, tc.src)
		}
	})

	t.Run("the value survives every rendering", func(t *testing.T) {
		want := map[string]any{"a": []any{"x"}, "b": uint64(1)}

		text := src
		for range 3 {
			var got any
			require.NoError(t, yaml.Unmarshal([]byte(text), &got))
			assert.Equal(t, want, got)
			text = renderOnce(t, text)
		}
	})
}

// TestFixedASecondCommentOnAnExplicitKeysColonLineIsKept checks
// that a comment on the ":" line of an explicit entry and a head comment under it are both kept.
//
// The first is the line comment of the entry, so the second has the head comment slot of the value to itself.
// The explicit and the implicit form of one document give the same comment map.
func TestFixedASecondCommentOnAnExplicitKeysColonLineIsKept(t *testing.T) {
	for _, tc := range []struct{ long, short string }{
		{"? a\n: # c4\n  # c5\n  - 1\n", "a: # c4\n  # c5\n  - 1\n"},
		{"? a\n: # c4\n  # c5\n  b: 1\n", "a: # c4\n  # c5\n  b: 1\n"},
	} {
		assert.Equalf(t, commentsOf(t, tc.short), commentsOf(t, tc.long),
			"%q and %q are one document written two ways", tc.short, tc.long)
	}

	t.Run("every comment reaches the rendered text, and it settles", func(t *testing.T) {
		for src, renders := range map[string]string{
			"? a\n: # c4\n  # c5\n  - 1\n":  "? a\n: # c4\n# c5\n- 1\n",
			"? a\n: # c4\n  # c5\n  v\n":    "? a\n: # c4\n  # c5\n  v\n",
			"? a\n: # c4\n  # c5\n  b: 1\n": "? a\n: # c4\n  # c5\n  b: 1\n",
		} {
			wellFormed(t, src)
			once := renderOnce(t, src)
			assert.Equal(t, renders, once, "%q", src)
			assert.Equal(t, once, renderOnce(t, once), "%q: the rendering settles", src)
		}
	})
}

// commentsOf reads src's comments into a map of path to "text/position".
// Use it to compare two forms of one document without depending on map order.
func commentsOf(t *testing.T, src string) map[string][]string {
	t.Helper()

	cm := codec.CommentMap{}
	var v any
	require.NoErrorf(t, codec.Unmarshal([]byte(src), &v, codec.CommentToMap(cm)), "%q", src)

	out := make(map[string][]string, len(cm))
	for path, comments := range cm {
		for _, c := range comments {
			out[path] = append(out[path], fmt.Sprintf("%v/%v", c.Texts, c.Position))
		}
		sort.Strings(out[path])
	}

	return out
}

// TestFixedAKeyBelowItsIndicatorKeepsItsIndentation checks
// that a key written below its "?" and a blank line stays indented under the "?".
//
// In column 1, the key's content would read as an entry of the document and not as the key.
func TestFixedAKeyBelowItsIndicatorKeepsItsIndentation(t *testing.T) {
	t.Run("a blank line above the key keeps its indentation", func(t *testing.T) {
		const src = "?\n\n \"\": 0\n: v\n"

		f, err := parser.ParseBytes([]byte(src), parser.WithComments())
		require.NoError(t, err)
		assert.Equal(t, "? \n\n  \"\": 0\n: v\n", f.String(),
			"the key stands under its own indicator, and the blank line the author left stays")
	})

	t.Run("and the rendering reads back as the document that went in", func(t *testing.T) {
		// Every key here is a collection, which a Go map cannot hold,
		// so the test compares the renders and decodes nothing.
		for _, src := range []string{
			"?\n\n \"\": 0\n: v\n",
			"?\n\n  a: 0\n: v\n",
			"?\n\n  - a\n: v\n",
			"? # c\n\n \"\": 0\n: v\n",
		} {
			first, err := parser.ParseBytes([]byte(src), parser.WithComments())
			require.NoErrorf(t, err, "%q", src)
			want := first.String()

			f, err := parser.ParseBytes([]byte(want), parser.WithComments())
			require.NoErrorf(t, err, "%q rendered to %q, which does not parse", src, want)

			once := f.String()
			assert.Equalf(t, want, once, "%q rendered to %q, which reads as something else", src, want)
		}
	})

	t.Run("without the blank line the render settles", func(t *testing.T) {
		for _, src := range []string{"?\n a: 0\n: v\n", "?\n - a\n: v\n"} {
			f, err := parser.ParseBytes([]byte(src), parser.WithComments())
			require.NoErrorf(t, err, "%q", src)

			once := f.String()
			g, err := parser.ParseBytes([]byte(once), parser.WithComments())
			require.NoErrorf(t, err, "%q", once)
			assert.Equalf(t, once, g.String(), "%q renders to %q and then moves", src, once)
		}
	})
}

// TestFixedADocumentSuffixReadsLikeAMarker checks that a document after "..." reads the same as after "---".
//
// The document's root is a block scalar with an anchor or a tag.
// Both markers must clear the indentation of the document before them.
// Otherwise the block scalar measures its content against that indentation and loses a column,
// or the stream is rejected.
//
// The reference parser gives "=VAL &a1 |  x" for both forms.
// Do not compare with libfyaml or go.yaml.in/yaml/v3 here:
// both strip a column from every root block scalar with an indentation indicator, against the specification.
func TestFixedADocumentSuffixReadsLikeAMarker(t *testing.T) {
	t.Run("the two spellings read alike", func(t *testing.T) {
		for _, tc := range []struct{ suffix, marker, reads string }{
			{"a: 1\n...\n&a1 |2-\n  \n", "a: 1\n---\n&a1 |2-\n  \n", " "},
			{"a: 1\n...\n!!str |2-\n  x\n", "a: 1\n---\n!!str |2-\n  x\n", " x"},
			{"a: 1\n...\n&a1 |2-\n   x\n", "a: 1\n---\n&a1 |2-\n   x\n", "  x"},
			{"&a3 a: 1\n...\n&a1 >-\n -\n", "&a3 a: 1\n---\n&a1 >-\n -\n", "-"},
			// A header at column 1, with no property before it.
			{"a: 1\n...\n|2-\n  \n", "a: 1\n---\n|2-\n  \n", " "},
			// A nested mapping before the marker leaves a deeper indentation to clear.
			{"a:\n  b: 1\n...\n&a1 |2-\n   x\n", "a:\n  b: 1\n---\n&a1 |2-\n   x\n", "  x"},
		} {
			wellFormed(t, tc.suffix)

			assert.Equalf(t, tc.reads, secondDocument(t, tc.suffix), "%q", tc.suffix)
			assert.Equalf(t, tc.reads, secondDocument(t, tc.marker), "%q", tc.marker)
		}
	})

	// A single anchor, or a plain scalar after the marker.
	t.Run("one anchor, or a plain scalar, read as they did", func(t *testing.T) {
		for _, src := range []string{
			"a: 1\n...\n&a1 >-\n -\n",
			"&a3 a: 1\n...\n>-\n -\n",
			"&a3 a: 1\n...\n&a1 x\n",
		} {
			_, err := parser.ParseBytes([]byte(src), parser.WithComments())
			assert.NoErrorf(t, err, "%q", src)
		}
	})
}

// TestFixedAMergeKeyAloneInFlowIsRefused checks a flow mapping with a second "<<" written as a key alone.
//
// Section 3.2.1.1 makes two keys that resolve alike one key, and a flow entry with no value is an entry like any other.
// Both versions reject "{<<: {x: 1}, <<}", for different reasons.
// Under the core schema nothing merges, so "<<" is an ordinary key written twice.
// Under "%YAML 1.1" the merge key requires a ':' and a value, so a "<<" alone is a syntax error, even without a repeat.
//
// The quoted form, "{\"<<\": {x: 1}, \"<<\"}", is an ordinary repeated key under both versions.
//
// go.yaml.in/yaml/v3 v3.0.5 rejects both documents.
// libfyaml 1.0.0b1 reads them and drops an entry without an error.
func TestFixedAMergeKeyAloneInFlowIsRefused(t *testing.T) {
	t.Run("an ordinary key alone is refused, and so are two merge keys with values", func(t *testing.T) {
		for _, src := range []string{
			"{a: 1, a}\n",
			"{\"<<\": {x: 1}, \"<<\"}\n",
			"{<<: {x: 1}, <<: {y: 2}}\n",
			"b: &r {x: 1}\nd:\n  <<: *r\n  <<: *r\n",
		} {
			for _, full := range []string{src, "%YAML 1.1\n---\n" + src} {
				var got any
				assert.Errorf(t, codec.Unmarshal([]byte(full), &got), "%q", full)
			}
		}
	})

	t.Run("the core schema refuses the repeat", func(t *testing.T) {
		for _, src := range []string{"{<<: {x: 1}, <<}\n", "{<<, <<: {x: 1}}\n"} {
			var got any
			err := codec.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), `mapping key "<<" already defined`,
				"and with the message an ordinary repeat gets: %q", src)
		}

		// A map[string]any gives the same result.
		var typed map[string]any
		assert.Error(t, codec.Unmarshal([]byte("{<<: {x: 1}, <<}\n"), &typed))
	})

	t.Run("and 1.1 refuses the syntax before the repeat", func(t *testing.T) {
		for _, src := range []string{
			"%YAML 1.1\n---\n{a: 1, <<}\n",
			"%YAML 1.1\n---\n{<<}\n",
			"%YAML 1.1\n---\n{<<: {x: 1}, <<}\n",
		} {
			var got any
			err := codec.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), "merge key requires a ':' and a value to merge", "%q", src)
		}
	})

	t.Run("a bare merge key stays an ordinary key under the core schema", func(t *testing.T) {
		// Nothing merges under the core schema, so "<<" is an ordinary key.
		for _, tc := range []struct {
			src  string
			want map[string]any
		}{
			{src: "{a: 1, <<}\n", want: map[string]any{"a": uint64(1), "<<": nil}},
			{src: "{<<}\n", want: map[string]any{"<<": nil}},
		} {
			var got any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
			assert.Equalf(t, tc.want, got, "%q", tc.src)
		}
	})

	t.Run("with the colon it is refused, which is the whole difference", func(t *testing.T) {
		for _, src := range []string{
			"{<<: {x: 1}, <<: }\n",
			"%YAML 1.1\n---\n{<<: {x: 1}, <<: }\n",
		} {
			var got any
			err := codec.Unmarshal([]byte(src), &got)
			require.Errorf(t, err, "%q", src)
			assert.Containsf(t, err.Error(), `mapping key "<<" already defined`, "%q", src)
		}
	})

	t.Run("and AllowDuplicateMapKey reads it with the last entry winning", func(t *testing.T) {
		var got any
		require.NoError(t, codec.Unmarshal(
			[]byte("{<<: {x: 1}, <<}\n"), &got, codec.AllowDuplicateMapKey()))
		assert.Equal(t, map[string]any{"<<": nil}, got,
			"the empty entry stands rather than being dropped")
	})
}

// TestFixedATabBesideTheMergeKeyMerges checks
// that under "%YAML 1.1" a tab on either side of the merge key's ':' separates as a space does.
//
// Section 6.1 puts the tab in s-white, and s-separate-in-line is s-white+.
// TestFixedATabSeparatesAsASpaceDoes checks the same rule for a node's properties.
// The renderer writes the tab as a space, so the document and its rendering must merge alike.
// go.yaml.in/yaml/v3 v3.0.5 merges every one of them.
func TestFixedATabBesideTheMergeKeyMerges(t *testing.T) {
	const base = "%YAML 1.1\n---\n"

	t.Run("a tab merges as a space does, and so does the rendering", func(t *testing.T) {
		for _, src := range []string{
			base + "<<: {m: 1}\nk: 1\n",
			base + "<<:  {m: 1}\nk: 1\n",
			base + "<<:\t{m: 1}\nk: 1\n",
			base + "{<<:\t{m: 1}, k: 1}\n",
			base + "<<\t: {m: 1}\nk: 1\n",
			base + "<<:\t\n  m: 1\nk: 1\n",
		} {
			var got any
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equalf(t, map[string]any{"m": uint64(1), "k": uint64(1)}, got, "%q", src)

			file, err := parser.ParseBytes([]byte(src))
			require.NoErrorf(t, err, "%q", src)
			var rendered any
			require.NoErrorf(t, codec.Unmarshal([]byte(file.String()), &rendered), "%q", file.String())
			assert.Equalf(t, got, rendered, "%q renders as %q", src, file.String())
		}
	})

	t.Run("an alias behind the tab", func(t *testing.T) {
		const src = base + "b: &a {m: 1}\nd:\n  <<:\t*a\n  k: 1\n"

		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte(src), &got))
		assert.Equal(t, map[string]any{"m": uint64(1), "k": uint64(1)}, got["d"])
	})

	t.Run("without the directive nothing merges, whatever separates the key", func(t *testing.T) {
		for _, src := range []string{"<<: {m: 1}\nk: 1\n", "<<:\t{m: 1}\nk: 1\n", "<<\t: {m: 1}\nk: 1\n"} {
			var got any
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &got), "%q", src)
			assert.Equalf(t, map[string]any{"<<": map[string]any{"m": uint64(1)}, "k": uint64(1)}, got, "%q", src)
		}
	})
}

// TestFixedMergingNullIsRefusedOnEveryPath checks that merging null is an error, whatever the destination.
//
// "<<:" with no value asks to merge null, which is not a mapping.
// Every document declares "%YAML 1.1", because without it "<<" is an ordinary key:
// see TestFixedAMergeKeyIsAnOrdinaryKeyUnderYAML12.
// TestFixedAMergeKeyResolvesUnderYAML11 covers the other values that are not mappings.
// codec.TestAMergeTakesOnlyMappingsOnEveryPath checks ToJSON and the tokens.
func TestFixedMergingNullIsRefusedOnEveryPath(t *testing.T) {
	// A flow collection cannot hold a '-' followed by a blank, so the scanner rejects it before any merge.
	t.Run("a '-' inside a flow merge sequence", func(t *testing.T) {
		const src = "%YAML 1.1\n---\n<<: [{a: 1}, - {b: 2}]\n"
		const why = "'-' is not a scalar, and a flow collection has no sequence entries"

		var walked any
		err := codec.Unmarshal([]byte(src), &walked)
		require.Error(t, err, "the walk refuses it")
		assert.Contains(t, err.Error(), why)

		var typed map[string]any
		err = codec.Unmarshal([]byte(src), &typed)
		require.Error(t, err)
		assert.Contains(t, err.Error(), why)
	})

	for _, src := range []string{"<<:\n", "<<: null\n", "a:\n  <<:\n"} {
		full := "%YAML 1.1\n---\n" + src

		var walked any
		err := codec.Unmarshal([]byte(full), &walked)
		require.Errorf(t, err, "the walk refuses it: %q", src)
		assert.Contains(t, err.Error(), "null was used where mapping is expected")

		for _, path := range decodePaths() {
			var typed map[string]any
			err = codec.Unmarshal([]byte(full), &typed, path.opts...)
			require.Errorf(t, err, "%s refuses it: %q", path.name, src)
			assert.Contains(t, err.Error(), "null was used where mapping is expected")
		}
	}
}

// TestFixedAMergeKeyWrittenTheLongWayMerges checks that under "%YAML 1.1",
// "? <<" over ": *a" merges as "<<: *a" does, in block and in flow.
//
// The YAML 1.1 merge type does not restrict how the "<<" key is written.
// The key beside the merge is "w" and not "y", because YAML 1.1 resolves "y" to the boolean true.
// go.yaml.in/yaml/v3 v3.0.5 merges both forms, in block and in flow.
// libfyaml 1.0.0b1 resolves no merge at all.
// codec.TestTheMergeKeyWrittenTheLongWayMergesOnEveryPath checks ToJSON and the tokens.
func TestFixedAMergeKeyWrittenTheLongWayMerges(t *testing.T) {
	const base = "%YAML 1.1\n---\nb: &a {x: 1}\n"
	want := map[string]any{"x": uint64(1), "w": uint64(2)}

	for _, src := range []string{
		base + "d:\n  <<: *a\n  w: 2\n",
		// A tag on the mapping does not change the merge.
		base + "d: !foo\n  <<: *a\n  w: 2\n",
		base + "d: !!map\n  <<: *a\n  w: 2\n",
		base + "d:\n  ? <<\n  : *a\n  w: 2\n",
		base + "d: {? <<\n  : *a, w: 2}\n",
		base + "d: !foo\n  ? <<\n  : *a\n  w: 2\n",
	} {
		// The test decodes into an any, a map[string]any and a struct.
		var walked any
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &walked), "the walk: %q", src)
		asMap, isMap := walked.(map[string]any)
		require.Truef(t, isMap, "the walk: %q", src)
		assert.Equalf(t, want, asMap["d"], "the walk: %q", src)

		for _, path := range decodePaths() {
			var tree map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(src), &tree, path.opts...), "%s: %q", path.name, src)
			assert.Equalf(t, want, tree["d"], "%s: %q", path.name, src)
		}

		var typed struct {
			D map[string]any `yaml:"d"`
		}
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &typed), "the typed walk: %q", src)
		assert.Equalf(t, want, typed.D, "the typed walk: %q", src)
	}

	t.Run("in flow with the mapping in place, the two paths agree", func(t *testing.T) {
		const src = "%YAML 1.1\n---\n{? <<: {x: 1}, w: 2}\n"

		var walked any
		require.NoError(t, codec.Unmarshal([]byte(src), &walked))
		assert.Equal(t, want, walked, "the walk")

		for _, path := range decodePaths() {
			var typed map[string]any
			require.NoError(t, codec.Unmarshal([]byte(src), &typed, path.opts...))
			assert.Equal(t, want, typed, path.name)
		}
	})

	t.Run("without the directive it is an ordinary key", func(t *testing.T) {
		var got map[string]any
		require.NoError(t, codec.Unmarshal([]byte("b: &a {x: 1}\nd:\n  ? <<\n  : *a\n"), &got))
		assert.Equal(t, map[string]any{"<<": map[string]any{"x": uint64(1)}}, got["d"])
	})
}

// TestFixedAMergeKeyWrittenTheLongWayMergesUnderItsProperties checks
// that "? <<" merges with an anchor or a tag on the "<<", as "&k !!merge <<:" does.
//
// "!!merge" names the merge key under any version and in any of its forms, so those cases merge without the directive.
// go.yaml.in/yaml/v3 v3.0.6 merges every one of these.
func TestFixedAMergeKeyWrittenTheLongWayMergesUnderItsProperties(t *testing.T) {
	const (
		v11 = "%YAML 1.1\n---\n"
		tag = "%TAG !e! tag:yaml.org,2002:\n---\n"
		b   = "b: &a {x: 1}\n"
	)
	merged := map[string]any{"x": uint64(1), "w": uint64(2)}
	ordinary := map[string]any{"<<": map[string]any{"x": uint64(1)}, "w": uint64(2)}

	for _, tc := range []struct {
		src  string
		want map[string]any
	}{
		{v11 + b + "d:\n  ? &k <<\n  : *a\n  w: 2\n", merged},
		{v11 + b + "d:\n  ? !!merge <<\n  : *a\n  w: 2\n", merged},
		{v11 + b + "d:\n  ? &k !!merge <<\n  : *a\n  w: 2\n", merged},
		{v11 + b + "d:\n  ? !!merge &k <<\n  : *a\n  w: 2\n", merged},
		{v11 + b + "d: {? &k !!merge << : *a, w: 2}\n", merged},
		// A tag names the merge key under any version, in any form.
		{b + "d:\n  ? !!merge <<\n  : *a\n  w: 2\n", merged},
		{b + "d:\n  ? &k !<tag:yaml.org,2002:merge> <<\n  : *a\n  w: 2\n", merged},
		{tag + b + "d:\n  ? &k !e!merge <<\n  : *a\n  w: 2\n", merged},
		// An anchor alone does not, and any other tag keeps "<<" the string.
		{b + "d:\n  ? &k <<\n  : *a\n  w: 2\n", ordinary},
		{v11 + b + "d:\n  ? &k !!str <<\n  : *a\n  w: 2\n", ordinary},
	} {
		var walked any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &walked), "the walk: %q", tc.src)
		asMap, isMap := walked.(map[string]any)
		require.Truef(t, isMap, "the walk: %q", tc.src)
		assert.Equalf(t, tc.want, asMap["d"], "the walk: %q", tc.src)

		for _, path := range decodePaths() {
			var tree map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &tree, path.opts...), "%s: %q", path.name, tc.src)
			assert.Equalf(t, tc.want, tree["d"], "%s: %q", path.name, tc.src)
		}

		var typed struct {
			D map[string]any `yaml:"d"`
		}
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &typed), "the typed walk: %q", tc.src)
		assert.Equalf(t, tc.want, typed.D, "the typed walk: %q", tc.src)

		out, err := codec.ToJSON([]byte(tc.src))
		require.NoErrorf(t, err, "ToJSON: %q", tc.src)
		var fromJSON map[string]any
		require.NoErrorf(t, json.Unmarshal(out, &fromJSON), "ToJSON wrote %s", out)
		wantJSON, err := json.Marshal(tc.want)
		require.NoError(t, err)
		gotJSON, err := json.Marshal(fromJSON["d"])
		require.NoError(t, err)
		assert.JSONEqf(t, string(wantJSON), string(gotJSON), "ToJSON: %q", tc.src)
	}

	t.Run("a merge tag on a value is still refused", func(t *testing.T) {
		var got any
		err := codec.Unmarshal([]byte("a: !!merge <<\n"), &got)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "a !!merge tag must stand on '<<'")
	})
}

// TestFixedAMergeTagOnAnEmptyValueIsNoMergeKey checks that "!!merge" on a value is an error,
// for every destination and in ToJSON.
//
// tag:yaml.org,2002:merge has one value, the plain "<<" key.
// The tag is rejected on an empty node, a collection and a quoted "<<", in its short, verbatim and "%TAG" forms.
// An ast.TagNode is an ast.MapKeyNode wherever it is, so the decoder must not take a tagged value for a merge key.
func TestFixedAMergeTagOnAnEmptyValueIsNoMergeKey(t *testing.T) {
	for _, src := range []string{
		"a: !!merge\n", "a:\n  !!merge &k1\n", "a:\n  &k1 !!merge\n", "a: !!merge\n  x: 1\n",
		"a: !!merge {x: 1}\n", "a: !!merge '<<'\n", "a: !<tag:yaml.org,2002:merge>\n",
		"%TAG !e! tag:yaml.org,2002:\n---\na: !e!merge\n",
	} {
		var walked any
		err := codec.Unmarshal([]byte(src), &walked)
		require.Errorf(t, err, "the walk: %q", src)
		assert.Containsf(t, err.Error(), "a !!merge tag must stand on '<<'", "the walk: %q", src)

		for _, path := range decodePaths() {
			var tree map[string]any
			require.Errorf(t, codec.Unmarshal([]byte(src), &tree, path.opts...), "%s: %q", path.name, src)
		}

		var typed struct {
			A any `yaml:"a"`
		}
		require.Errorf(t, codec.Unmarshal([]byte(src), &typed), "the typed walk: %q", src)

		_, err = codec.ToJSON([]byte(src))
		require.Errorf(t, err, "ToJSON: %q", src)
	}

	t.Run("an anchored merge key still merges in ToJSON", func(t *testing.T) {
		for _, key := range []string{"&k !!merge <<", "!!merge &k <<", "&k <<"} {
			src := "%YAML 1.1\n---\nb: &m {x: 1}\nc:\n  " + key + ": *m\n"
			out, err := codec.ToJSON([]byte(src))
			require.NoErrorf(t, err, "ToJSON: %q", src)
			assert.JSONEqf(t, `{"b":{"x":1},"c":{"x":1}}`, string(out), "ToJSON: %q", src)
		}
	})
}

// TestFixedACollectionKeyWrittenAloneInFlow checks that a flow mapping may hold a collection as a key with no value.
//
// Section 7.4.2 allows an entry with no value in a flow mapping, as in "{a, b}", and the key may be any flow node.
// The reference parser reads all three documents.
func TestFixedACollectionKeyWrittenAloneInFlow(t *testing.T) {
	for _, src := range []string{"{[a]}\n", "{{\"\": 0}}\n", "{[a,\n b]}\n"} {
		file, err := parser.ParseBytes([]byte(src))
		require.NoErrorf(t, err, "%q", src)

		doc := file.Docs[0]
		mapping, ok := doc.Body.(*ast.MappingNode)
		require.Truef(t, ok, "%q gave %T", src, doc.Body)
		require.Lenf(t, mapping.Values, 1, "%q", src)

		entry := mapping.Values[0]
		assert.IsTypef(t, &ast.NullNode{}, entry.Value, "%q: the value the entry leaves out", src)
	}

	// The same key with a value parses and does not decode, because a mapping cannot be a key in a Go map.
	_, err := parser.ParseBytes([]byte("{{a: 0}: v}\n"))
	require.NoError(t, err)

	var got any
	assert.Error(t, codec.Unmarshal([]byte("{{a: 0}: v}\n"), &got), "read %v", got)
}

// TestFixedPropertiedKeyOverABlockScalar checks an entry
// whose key has an anchor or a tag and whose value is a block scalar.
//
// The scanner must measure the entry from the property and not from the key after it.
// Measured from the key, the content of the block scalar would read as a dedent and end the scalar.
//
// The other cases are a bare key, a value that is not a block scalar, and an explicit key.
func TestFixedPropertiedKeyOverABlockScalar(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want map[string]any
	}{
		{src: "&a1 k: >-\n x\n", want: map[string]any{"k": "x"}},
		{src: "&a1 k: |-\n x\n", want: map[string]any{"k": "x"}},
		{src: "!!str k: >-\n x\n", want: map[string]any{"k": "x"}},
		{src: "&a1 \"k\": &a2 !!str >-\n x\n", want: map[string]any{"k": "x"}},

		{src: "k: >-\n x\n", want: map[string]any{"k": "x"}},
		{src: "&a1 k: v\n", want: map[string]any{"k": "v"}},
		{src: "!!str k: v\n", want: map[string]any{"k": "v"}},
		{src: "&a1 k:\n  a: 1\n", want: map[string]any{"k": map[string]any{"a": uint64(1)}}},
		{src: "&a1 k:\n  - 1\n", want: map[string]any{"k": []any{uint64(1)}}},
		{src: "? &a1 k\n: >-\n x\n", want: map[string]any{"k": "x"}},
	} {
		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}
}

// TestFixedAnAnchoredTaggedFlowKeyAloneKeepsItsTag checks that "{&a1 !!str TRUE}" is keyed by the string "TRUE",
// in the decoder and in ToJSON.
//
// Without the tag, the key would be the boolean true.
func TestFixedAnAnchoredTaggedFlowKeyAloneKeepsItsTag(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want map[string]any
	}{
		{"{&a1 !!str TRUE}\n", map[string]any{"TRUE": nil}},
		{"{&a1 !!str 1}\n", map[string]any{"1": nil}},
		{"{&a1 !!str TRUE, b: *a1}\n", map[string]any{"TRUE": nil, "b": "TRUE"}},
		{"! {&a1 !!str TRUE}\n", map[string]any{"TRUE": nil}},
	} {
		var walked any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &walked), "the walk: %q", tc.src)
		assert.Equalf(t, tc.want, walked, "the walk: %q", tc.src)

		for _, path := range decodePaths() {
			var tree map[string]any
			require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &tree, path.opts...), "%s: %q", path.name, tc.src)
			assert.Equalf(t, tc.want, tree, "%s: %q", path.name, tc.src)
		}

		out, err := codec.ToJSON([]byte(tc.src))
		require.NoErrorf(t, err, "ToJSON: %q", tc.src)
		wantJSON, err := json.Marshal(tc.want)
		require.NoError(t, err)
		assert.JSONEqf(t, string(wantJSON), string(out), "ToJSON: %q", tc.src)
	}
}

// TestFixedATaggedKeyItsTagCannotReadIsRefusedOnEveryPath checks that a key its tag cannot read,
// as in "!!float x: 1", is an error.
//
// An any, a map and a struct must all give the error,
// whether the decoder walks or builds the tree.
// Naming the entry by the key's text would fill the field "x" and ignore the tag.
func TestFixedATaggedKeyItsTagCannotReadIsRefusedOnEveryPath(t *testing.T) {
	for _, src := range []string{
		"!!float x: 1\n", "!<tag:yaml.org,2002:float> x: 1\n", "!<tag:yaml.org,2002:int> x: 1\n",
		"? !!float x\n: 1\n", "&a !!float x: 1\n", "%TAG !x! tag:yaml.org,2002:\n---\n!x!float x: 1\n",
	} {
		var asAny any
		require.Errorf(t, codec.Unmarshal([]byte(src), &asAny), "an any: %q", src)

		var walked, treed map[string]any
		require.Errorf(t, codec.Unmarshal([]byte(src), &walked), "a map, the walk: %q", src)
		require.Errorf(t, codec.Unmarshal([]byte(src), &treed, treeOnly()), "a map, the tree: %q", src)

		var walkedStruct, treedStruct struct{ X any }
		require.Errorf(t, codec.Unmarshal([]byte(src), &walkedStruct), "a struct, the walk: %q", src)
		require.Errorf(t, codec.Unmarshal([]byte(src), &treedStruct, treeOnly()), "a struct, the tree: %q", src)
	}

	t.Run("a tag that reads its key still names the entry", func(t *testing.T) {
		var got struct {
			X float64 `yaml:"1.5"`
		}
		require.NoError(t, codec.Unmarshal([]byte("!!float 1.5: 2\n"), &got))
		assert.InDelta(t, 2.0, got.X, 0)
	})
}

// TestFixedToJSONRefusesARepeatedKeyInAMergedMappingReadWhole checks
// that ToJSON rejects "<<: &x {a: 1, a: 2}" under "%YAML 1.1", as the decoder does.
//
// ToJSON writes a "<<" value with an anchor or a tag from the tree, and must check its repeated keys there.
func TestFixedToJSONRefusesARepeatedKeyInAMergedMappingReadWhole(t *testing.T) {
	for _, body := range []string{
		"{<<: &x {a: 1, a: 2}, b: 3}\n", "{<<: !!map {a: 1, a: 2}, b: 3}\n",
		"{<<: [&x {a: 1, a: 2}], b: 3}\n", "<<: &x\n  a: 1\n  a: 2\nb: 3\n",
	} {
		src := "%YAML 1.1\n---\n" + body

		var got any
		require.Errorf(t, codec.Unmarshal([]byte(src), &got), "the decoder: %q", src)

		_, err := codec.ToJSON([]byte(src))
		require.Errorf(t, err, "ToJSON: %q", src)
		assert.Containsf(t, err.Error(), `mapping key "a" already defined`, "ToJSON: %q", src)
	}

	t.Run("an own key over a merged one is no repeat", func(t *testing.T) {
		out, err := codec.ToJSON([]byte("%YAML 1.1\n---\n{<<: &x {a: 1, b: 2}, b: 3}\n"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"a":1,"b":3}`, string(out))
	})
}

// TestFixedToJSONWritesAnEmptyOmapAsNull checks that ToJSON writes "a: !!omap" as {"a": null}, as it writes "a: !!seq".
// An alias to the empty node gives null too.
func TestFixedToJSONWritesAnEmptyOmapAsNull(t *testing.T) {
	for src, want := range map[string]string{
		"a: !!omap\n":                    `{"a":null}`,
		"a: !<tag:yaml.org,2002:omap>\n": `{"a":null}`,
		"a: &m !!omap\nb: *m\n":          `{"a":null,"b":null}`,
		"a: !!omap []\n":                 `{"a":[]}`,
		"a: !!omap\n- x: 1\n":            `{"a":[{"x":1}]}`,
	} {
		var decoded any
		require.NoErrorf(t, codec.Unmarshal([]byte(src), &decoded), "the decoder: %q", src)

		out, err := codec.ToJSON([]byte(src))
		require.NoErrorf(t, err, "ToJSON: %q", src)
		assert.JSONEqf(t, want, string(out), "ToJSON: %q", src)
	}
}

// TestFixedAVerbatimTagOnAnEmptyKeyKeepsTheMapping checks a verbatim, local or non-specific tag on an empty key.
//
// "!<tag:yaml.org,2002:null> :" is the mapping {null: null}, as "!!null :" is, and not a tagged scalar.
// The tag applies to the empty key, and the ':' belongs to the entry.
// yaml/yaml-reference-parser, libfyaml and go.yaml.in/yaml/v3 read each document as a mapping.
func TestFixedAVerbatimTagOnAnEmptyKeyKeepsTheMapping(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{"!<tag:yaml.org,2002:null> :\n", map[any]any{nil: nil}},
		{"!<tag:yaml.org,2002:str> :\n", map[string]any{"": nil}},
		{"!<!foo> :\n", map[string]any{"": nil}},
		{"!<tag:yaml.org,2002:null> : 1\n", map[any]any{nil: uint64(1)}},
		{"a: 1\n!<tag:yaml.org,2002:null> :\n", map[any]any{"a": uint64(1), nil: nil}},
		{"{! : x}\n", map[string]any{"": "x"}},
		{"%TAG !e! tag:yaml.org,2002:\n---\n!e!str : x\n", map[string]any{"": "x"}},
	} {
		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}
}

// TestFixedAnAnchorAndATagOnAnEmptyKeyStayOnTheKey checks
// that an anchor and a tag together on an empty key both apply to the key, in either order and below another entry.
//
// "*a1" therefore resolves to the key and not to the mapping.
// yaml/yaml-reference-parser, libfyaml and go.yaml.in/yaml/v3 read each document the same way.
func TestFixedAnAnchorAndATagOnAnEmptyKeyStayOnTheKey(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{"!!null &a1 : 1\n", map[any]any{nil: uint64(1)}},
		{"&a1 !!null : 1\n", map[any]any{nil: uint64(1)}},
		{"a: 1\n&a1 !!null : 2\n", map[any]any{"a": uint64(1), nil: uint64(2)}},
		{"a: 1\n!!null &a1 : 2\n", map[any]any{"a": uint64(1), nil: uint64(2)}},
		{"a: 1\n&a1 !t : 2\n", map[string]any{"a": uint64(1), "": uint64(2)}},
		{"&a1 !!null : 1\nb: *a1\n", map[any]any{nil: uint64(1), "b": nil}},
		{"!!null &a1 : 1\nb: *a1\n", map[any]any{nil: uint64(1), "b": nil}},
		{"&a1 !!str : 1\nb: *a1\n", map[string]any{"": uint64(1), "b": ""}},
		{"{&a !t : 1, b: *a}\n", map[string]any{"": uint64(1), "b": ""}},
		{"{&a\n !t : 1}\n", map[string]any{"": uint64(1)}},
		{"- &a !t : 1\n", []any{map[string]any{"": uint64(1)}}},
	} {
		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}

	// On its own line in block context, an anchor names the mapping that the key below opens,
	// so an alias inside that mapping is a cycle.
	// go.yaml.in/yaml/v3 rejects it too: "anchor 'm' value contains itself".
	var got any
	err := codec.Unmarshal([]byte("&m\n!t : 1\nb: *m\n"), &got)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stands inside its own anchor")
}

// TestFixedTwoBareColonLinesInARowRead checks
// that a ':' after an explicit key's own ':' opens an entry with an empty key.
//
// Section 8.2.2 allows an empty node as the value of an explicit entry and as the key of an entry,
// so "? a" over ":" over ": v" is two entries.
// yaml/yaml-reference-parser accepts each document here, and libfyaml reads {a: null, null: "v"}.
// go.yaml.in/yaml/v3 rejects a bare ':' as an empty key anywhere, including in "a:" over ": v".
func TestFixedTwoBareColonLinesInARowRead(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{"? a\n:\n: v\n", map[any]any{"a": nil, nil: "v"}},
		{"- ? a\n  :\n  : v\n", []any{map[any]any{"a": nil, nil: "v"}}},
		{"? a\n: : v\n", map[string]any{"a": map[any]any{nil: "v"}}},
		// Here one of the two entries has content, or there is only one.
		{"a:\n: v\n", map[any]any{"a": nil, nil: "v"}},
		{"? a\n: 1\n: v\n", map[any]any{"a": uint64(1), nil: "v"}},
		{"? a\n:\nk: v\n", map[string]any{"a": nil, "k": "v"}},
		{"? a\n:\n", map[string]any{"a": nil}},
	} {
		wellFormed(t, tc.src)

		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(tc.src), &got), "%q", tc.src)
		assert.Equalf(t, tc.want, got, "%q", tc.src)
	}

	// A mapping cannot be a key in a Go map, so the test only parses this one.
	const collectionKey = "?\n \"\": 0\n:\n: v\n"
	wellFormed(t, collectionKey)
	_, err := parser.ParseBytes([]byte(collectionKey))
	require.NoError(t, err)

	// A third bare ':' is a second empty key, and the decoder rejects the repeat.
	var got any
	require.ErrorContains(t, codec.Unmarshal([]byte("? a\n:\n:\n: v\n"), &got), `mapping key "null" already defined`)
}

// TestFixedACommentAboveABlankLineSettles checks that a sequence entry with a comment,
// a blank line and then its content renders alike on every pass.
//
// The renderer drops a blank line below a comment on the '-' line.
// Written above the '-', that blank line would open the document, and the next parse would drop it.
func TestFixedACommentAboveABlankLineSettles(t *testing.T) {
	for _, src := range []string{"-\t#\n\n e\n", "- #\n\n e\n", "-\t# c\n\n e\n", "-\t#\n e\n"} {
		once := renderOnce(t, src)
		assert.Falsef(t, strings.HasPrefix(once, "\n"), "%q renders to %q", src, once)
		assert.Equalf(t, once, renderOnce(t, once), "%q settles on the first render", src)

		var got any
		require.NoErrorf(t, codec.Unmarshal([]byte(once), &got), "%q", once)
		assert.Equalf(t, []any{"e"}, got, "%q", once)
	}
}
