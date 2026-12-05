// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// TestFixedAFoldedScalarWithMixedLineBreaksKeepsItsValue checks a folded scalar whose source mixes "\r\n", "\n"
// and a lone "\r".
//
// The renderer rewrites a folded scalar from its source text, and read that text with the one break
// token.DetectLineBreakCharacter picked by count. In ">3-\r\n  1.5\r\n\r\n\n\r" the lone "\r" wins, the other breaks
// stay inside the lines, and the content comes out indented twice: "1.5" read back as "  1.5".
func TestFixedAFoldedScalarWithMixedLineBreaksKeepsItsValue(t *testing.T) {
	for name, src := range map[string]string{
		"at the root":            ">3-\r\n  1.5\r\n\r\n\n\r",
		"after a tag":            "--- ! >5-\r\n    zb\r\n\n\r\n\r\n",
		"a lone CR on a line":    "!foo >3\r\n  #\r\r\n\r\n\r\n",
		"under a key":            "a: >\r  x\r\n  y\n\r\n  z\r",
		"in a sequence":          "- >\r\n  a\r\n\n  b\r\r\n",
		"with an anchor, 7 wide": "---\r\n&a1 >7-\r\n      |]\r\n\r\n\r\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			file, err := parser.ParseBytes([]byte(src))
			require.NoError(t, err)
			want, err := codec.ToJSON([]byte(src))
			require.NoError(t, err)

			rendered := file.String()
			got, err := codec.ToJSON([]byte(rendered))
			require.NoError(t, err, rendered)
			assert.Equal(t, string(want), string(got), "rendered %q", rendered)
		})
	}
}
