// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/parser"
)

// TestEmptyBlockScalarSurvivesRendering renders a block scalar with a "|+" header and no content but line breaks.
//
// "|+" keeps every trailing line break of its content, and the break that ends the header line belongs to the header.
// "|+" with nothing after it is the empty value, whether the source ends on the header or on the header's line break.
// An empty line under it holds the one break that the value keeps.
// When the value is empty, the renderer drops the '+' and keeps the width of the header: "|1+" renders as "|1".
//
// yaml/yaml-reference-parser, go.yaml.in/yaml/v3 and PyYAML read "--- |1+" over a final break as "".
func TestEmptyBlockScalarSurvivesRendering(t *testing.T) {
	tests := map[string]struct {
		src    string
		render string
	}{
		"header ends the source": {
			src:    "--- |1+",
			render: "---\n|1\n",
		},
		"header ends the line": {
			src:    "--- |1+\n",
			render: "---\n|1\n",
		},
		"a break and a blank line": {
			src:    "- |+\n   ",
			render: "- |+\n\n",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f, err := parser.ParseBytes([]byte(test.src))
			require.NoError(t, err)

			rendered := f.String()
			assert.Equal(t, test.render, rendered)

			// A second cycle changes nothing: the document has settled.
			again, err := parser.ParseBytes([]byte(rendered))
			require.NoError(t, err)
			assert.Equal(t, rendered, again.String(), "the document should settle after one cycle")
		})
	}
}
