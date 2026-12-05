// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package testintegration_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
	"sigs.k8s.io/yaml/kyaml"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// kyamlCases holds documents without comments, tags or merges: the reference and our parser agree on the tree.
var kyamlCases = map[string]string{
	"mapping":         "a: 1\nb: x\n",
	"nested mapping":  "a:\n  b:\n    c: d\n  e: f\n",
	"sequence":        "- 1\n- two\n- 3.5\n",
	"cuddled":         "- a: 1\n- b: 2\n",
	"cuddled lists":   "- [1, 2]\n- [3]\n",
	"mixed sequence":  "- a: 1\n- x\n",
	"empty":           "a: {}\nb: []\n",
	"scalars":         "i: 12\nf: 1.5\nb: true\nn: null\nt: ~\ns: 'quoted'\ninf: .inf\nnan: .NaN\nhex: 0x1F\n",
	"empty null":      "a:\nb: 1\n",
	"flow empty null": "{a: , b: }\n",
	"ambiguous keys":  "no: 1\nf: 2\n'1': 3\nnull: 4\n'2001-12-14': 5\n'1:20': 6\nok: 7\n",
	"key characters":  "a b: 1\na-b: 2\n-a: 3\na/b.c: 4\n_x: 5\n'a:b': 6\nkubernetes.io/name: 7\n",
	"folded":          "s: |\n  line one\n  line two\n",
	"folded no end":   "s: |-\n  line one\n  line two\n",
	"leading blank":   "s: \"a\\n    indented\\n\\ttab\\n\"\n",
	"nested folded":   "a:\n  - b: |\n      x\n      y\n",
	"escapes":         "s: \"tab\\there \\\" back\\\\slash \\x01 \\u00e9 \\0 \\e \\N \\_ \\L \\P\"\n",
	"timestamp value": "d: 2001-12-14\n",
	"alias":           "a: &x {b: 1}\nc: *x\n",
	"alias scalar":    "a: &x v\nc: *x\n",
	"alias in list":   "a: &x [1]\nl:\n  - *x\n  - *x\n",
	"documents":       "a: 1\n---\n- b\n",
	"top scalar":      "x\n",
	"bare merge key":  "<<: {a: 1}\nb: 2\n",
	"unicode key":     "clé: 1\n\u65e5\u672c: 2\n",
}

// kyamlCommented holds documents with comments, read with [parser.WithComments].
var kyamlCommented = map[string]string{
	"head line foot":     "# head\na: 1 # line\n# foot\nb: 2\n",
	"nested heads":       "a:\n  # in\n  b: 1 # l\nc:\n  # hx\n  - x # lx\n  - y\n",
	"document head":      "# top\n\na: 1\n",
	"split head":         "# doc\n\n# entry\na: 1\n",
	"two-line head":      "# one\n# two\na: 1\n",
	"key line comment":   "a: # c\n  b: 1\n",
	"last foot":          "a: 1\n# last\n",
	"second item head":   "- a\n# h\n- b\n",
	"no cuddle":          "- a: 1 # c\n- b: 2\n",
	"flow value comment": "a: [1, 2] # c\nb: {c: d} # e\n",
	"nested foot":        "a:\n  b: 1\n  # in foot\nc: 2\n",
	"sequence of maps":   "items:\n  # first\n  - name: x # n\n    v: 1\n  - name: y\n",
	"scalar document":    "# h\nx # l\n",
	"flow document":      "# h\n[1] # l\n",
	"sequence foot":      "- a\n- b\n# seq foot\n",
	"inner foot":         "a:\n  - x\n  # inner foot\nb: 1\n",
}

func TestKYAMLMatchesTheReferenceWithComments(t *testing.T) {
	for name, doc := range kyamlCommented {
		t.Run(name, func(t *testing.T) {
			var want bytes.Buffer
			require.NoError(t, (&kyaml.Encoder{}).FromYAML(strings.NewReader(doc), &want))

			file, err := parser.ParseBytes([]byte(doc), parser.WithComments())
			require.NoError(t, err)
			var got bytes.Buffer
			require.NoError(t, ast.NewRenderer(ast.WithLayout(ast.LayoutKYAML)).RenderFile(&got, file))

			assert.Equal(t, want.String(), got.String())
		})
	}
}

func TestKYAMLMatchesTheReference(t *testing.T) {
	for _, compact := range []bool{false, true} {
		layout := ast.LayoutKYAML
		if compact {
			layout = ast.LayoutKYAMLCompact
		}
		for name, doc := range kyamlCases {
			t.Run(name, func(t *testing.T) {
				var want bytes.Buffer
				ref := kyaml.Encoder{Compact: compact}
				require.NoError(t, ref.FromYAML(strings.NewReader(doc), &want))

				file, err := parser.ParseBytes([]byte(doc))
				require.NoError(t, err)
				var got bytes.Buffer
				require.NoError(t, ast.NewRenderer(ast.WithLayout(layout)).RenderFile(&got, file))

				assert.Equal(t, want.String(), got.String())
			})
		}
	}
}
