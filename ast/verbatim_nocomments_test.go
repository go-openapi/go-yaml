// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"bytes"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// withoutCommentsDocuments is how many corpus documents a parse without parser.WithComments accepts, each of which
// must come back byte for byte through VerbatimFile. It may not fall: fewer documents measured is the parser or the
// harness losing ground, and none failing over them proves less.
//
// TestVerbatimRebuildsEveryDocument parses with comments.
// A tree parsed without them holds no comment and no SequenceNode.Entries,
// and VerbatimFile must not take a comment, a "-" or a "..." for the text of a removed node.
const withoutCommentsDocuments = 16590

func TestVerbatimRebuildsTheCorpusParsedWithoutComments(t *testing.T) {
	t.Parallel()

	var tested, differing int
	var first []string
	for _, src := range renderSources(t) {
		file, err := parser.ParseBytes([]byte(src.text))
		if err != nil {
			continue
		}
		tested++

		var out bytes.Buffer
		err = ast.NewRenderer(ast.WithSource([]byte(src.text))).VerbatimFile(&out, file)
		if err != nil || out.String() != src.text {
			differing++
			if len(first) < 10 {
				first = append(first, src.name)
			}
		}
	}

	t.Logf("without comments: %d of %d accepted documents do not come back byte for byte, starting with %v",
		differing, tested, first)

	require.GreaterOrEqualf(t, tested, withoutCommentsDocuments,
		"%d documents are measured where %d were: the parser or the harness lost ground", tested, withoutCommentsDocuments)
	require.Zerof(t, differing, "%d documents do not come back byte for byte, starting with %v", differing, first)
}

// TestVerbatimRebuildsABlockSequenceOfImplicitNulls renders block sequences that hold entries with no text.
//
// A parse without parser.WithComments records no SequenceNode.Entries, so no node carries the "-".
// When the values carry no token either, the sequence has no extent in the source.
// VerbatimFile must still copy it, and not lay it out as a node that a caller added:
// for "---\n-\n" that would give "---- \n", one plain scalar.
//
// A sibling entry that holds text, or a property on the entry, gives the sequence an extent.
func TestVerbatimRebuildsABlockSequenceOfImplicitNulls(t *testing.T) {
	t.Parallel()

	for _, src := range []string{
		"-",
		"-\n",
		"-\n-\n",
		"---\n-\n",
		"---\n- \n",
		"%YAML 1.1\n---\n-\n",
		"a:\n  -\n",
		"- # c\n",
		"-\n# c\n",
		"---\n# c\n-\n",
		"- a\n-\n",
		"-\n- b\n",
		"- &x\n",
		"- !!null\n",
		"- {}\n-\n",
	} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()

			file, err := parser.ParseBytes([]byte(src))
			require.NoError(t, err)

			var out bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithSource([]byte(src))).VerbatimFile(&out, file))
			assert.Equal(t, src, out.String())
		})
	}
}
