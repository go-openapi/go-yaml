// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package testintegration_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
	v3 "go.yaml.in/yaml/v3"
	"sigs.k8s.io/yaml/kyaml"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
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

type kyamlPort struct {
	Name     string `json:"name"               yaml:"name"`
	Port     int    `json:"port"               yaml:"port"`
	Protocol string `json:"protocol,omitempty" yaml:"protocol,omitempty"`
}

type kyamlService struct {
	APIVersion string            `json:"apiVersion"       yaml:"apiVersion"`
	Kind       string            `json:"kind"             yaml:"kind"`
	Labels     map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Ports      []kyamlPort       `json:"ports"            yaml:"ports"`
	Note       string            `json:"note,omitempty"   yaml:"note,omitempty"`
	Weight     float64           `json:"weight"           yaml:"weight"`
	Enabled    *bool             `json:"enabled"          yaml:"enabled"`
	Created    time.Time         `json:"created"          yaml:"created"`
	Extra      map[string]any    `json:"extra,omitempty"  yaml:"extra,omitempty"`
}

// kyamlValues holds Go values whose YAML and JSON encodings agree on names and types, so the encoder and the
// reference, which goes through encoding/json, can be compared byte for byte.
var kyamlValues = map[string]any{
	"map":       map[string]any{"b": 1, "a": "x", "no": true, "f": nil, "list": []any{1, "two", 3.5}},
	"nested":    map[string]any{"a": map[string]any{"b": []any{map[string]any{"c": 1}, map[string]any{"d": 2}}}},
	"empty":     map[string]any{"m": map[string]any{}, "s": []any{}},
	"multiline": map[string]any{"s": "line one\nline two\n", "t": "  lead\nx"},
	"list":      []any{"a", 1, false},
	"bytes":     map[string]any{"b": []byte("hi")},
	"any time":  map[string]any{"t": time.Date(2001, 12, 14, 21, 59, 43, 100, time.UTC)},
	"service": kyamlService{
		APIVersion: "v1",
		Kind:       "Service",
		Labels:     map[string]string{"app": "web", "kubernetes.io/name": "web", "1": "one"},
		Ports:      []kyamlPort{{Name: "http", Port: 80}, {Name: "https", Port: 443, Protocol: "TCP"}},
		Note:       "first line\nsecond line",
		Weight:     0.25,
		Created:    time.Date(2025, 12, 5, 10, 30, 0, 0, time.UTC),
		Extra:      map[string]any{"yes": "on", "2001-12-14": 1},
	},
}

func TestKYAMLMarshalMatchesTheReference(t *testing.T) {
	for _, compact := range []bool{false, true} {
		opt := codec.KYAML()
		if compact {
			opt = codec.KYAMLCompact()
		}
		for name, value := range kyamlValues {
			t.Run(name, func(t *testing.T) {
				var want bytes.Buffer
				require.NoError(t, (&kyaml.Encoder{Compact: compact}).FromObject(value, &want))

				got, err := codec.Marshal(value, opt)
				require.NoError(t, err)

				assert.Equal(t, want.String(), string(got))
			})
		}
	}
}

func TestKYAMLWritesAYAMLv3NodeWithoutItsStyles(t *testing.T) {
	str := func(value string, style v3.Style) *v3.Node {
		return &v3.Node{Kind: v3.ScalarNode, Tag: "!!str", Value: value, Style: style}
	}
	node := &v3.Node{Kind: v3.MappingNode, Tag: "!!map", Content: []*v3.Node{
		str("a", 0), str("x\ny\n", v3.LiteralStyle),
		str("b", 0), str("no", v3.DoubleQuotedStyle),
		str("c", 0), str("it's", v3.SingleQuotedStyle),
	}}

	got, err := codec.Marshal(node, codec.KYAMLCompact())
	require.NoError(t, err)

	assert.Equal(t, "---\n{a: \"x\\ny\\n\", b: \"no\", c: \"it's\"}\n", string(got))
}
