// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// TestWithLaxIndent checks that WithLaxIndent accepts the under-indented quoted scalars and flow collections libyaml
// accepts, and decodes them to the values go.yaml.in/yaml/v3 gives.
func TestWithLaxIndent(t *testing.T) {
	const (
		notIndentedScalar = "a scalar continues on a line that is not indented past the one it started on"
		notIndentedFlow   = "a flow collection continues on a line that is not indented past the one it started on"
	)

	for name, test := range map[string]struct {
		source string
		strict string // the error without the option
		want   any    // the value with it
	}{
		"double-quoted, continued at the key's column": {
			source: "a:\n  b: \"x\n  y\"\n  c: 1\n",
			strict: notIndentedScalar,
			want:   map[string]any{"a": map[string]any{"b": "x y", "c": uint64(1)}},
		},
		"double-quoted, continued left of the key": {
			source: "a:\n  b: \"x\n y\"\n  c: 1\n",
			strict: notIndentedScalar,
			want:   map[string]any{"a": map[string]any{"b": "x y", "c": uint64(1)}},
		},
		"double-quoted, continued at column 1": {
			source: "a:\n  b: \"x\ny\"\n  c: 1\n",
			strict: notIndentedScalar,
			want:   map[string]any{"a": map[string]any{"b": "x y", "c": uint64(1)}},
		},
		"single-quoted, continued at the key's column": {
			source: "a:\n  b: 'x\n  y'\n  c: 1\n",
			strict: notIndentedScalar,
			want:   map[string]any{"a": map[string]any{"b": "x y", "c": uint64(1)}},
		},
		"double-quoted at the root, continued at column 1": {
			source: "b: \"x\ny\"\n",
			strict: notIndentedScalar,
			want:   map[string]any{"b": "x y"},
		},
		"flow mapping closed at the key's column": {
			source: "a:\n  b: {\n    x: 1\n  }\n  c: 1\n",
			strict: notIndentedFlow,
			want:   map[string]any{"a": map[string]any{"b": map[string]any{"x": uint64(1)}, "c": uint64(1)}},
		},
		"flow mapping entry at the key's column": {
			source: "a:\n  b: {\n  x: 1}\n  c: 1\n",
			strict: notIndentedFlow,
			want:   map[string]any{"a": map[string]any{"b": map[string]any{"x": uint64(1)}, "c": uint64(1)}},
		},
		"flow mapping closed at column 1": {
			source: "a:\n  b: {\n    x: 1\n}\n",
			strict: notIndentedFlow,
			want:   map[string]any{"a": map[string]any{"b": map[string]any{"x": uint64(1)}}},
		},
		"flow sequence closed at the key's column": {
			source: "a:\n  b: [\n    1\n  ]\n",
			strict: notIndentedFlow,
			want:   map[string]any{"a": map[string]any{"b": []any{uint64(1)}}},
		},
		"the example of WithLaxIndent": {
			source: "description: \"a value continued\non the next line\"\nschema: {\n  type: string\n}\n",
			strict: notIndentedScalar,
			want:   map[string]any{"description": "a value continued on the next line", "schema": map[string]any{"type": "string"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parser.ParseBytes([]byte(test.source))
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.strict)

			_, err = parser.ParseBytes([]byte(test.source), parser.WithLaxIndent())
			require.NoError(t, err)

			var got any
			require.NoError(t, codec.Unmarshal([]byte(test.source), &got, codec.WithParserOptions(parser.WithLaxIndent())))
			assert.Equal(t, test.want, got)
		})
	}
}

// TestWithLaxIndentKeepsTheOtherRules checks that WithLaxIndent rejects what libyaml rejects as well: a plain scalar
// continued at its key's column, and a document marker inside a quoted scalar.
func TestWithLaxIndentKeepsTheOtherRules(t *testing.T) {
	for name, source := range map[string]string{
		"plain scalar continued at the key's column": "a:\n  b: x\n  y\n",
		"document marker inside a quoted scalar":     "a: \"x\n---\ny\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parser.ParseBytes([]byte(source), parser.WithLaxIndent())
			require.Error(t, err)
		})
	}
}
