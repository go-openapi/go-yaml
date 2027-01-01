// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlcorpus_test

import (
	"bytes"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
)

func decodeInto(t *testing.T, src string, opts ...codec.DecodeOption) any {
	t.Helper()

	var v any
	require.NoError(t, codec.NewDecoder(bytes.NewReader([]byte(src)), opts...).Decode(&v), "%q", src)

	return v
}

// TestFixedTheDecoderKeepsTheKeyType: a key that is not a string keeps its type,
// as yaml.v3 keeps it.
//
// A mapping decodes to a map[string]any, and widens to a map[any]any on its first key that is not a string.
func TestFixedTheDecoderKeepsTheKeyType(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{src: "true: a\n", want: map[any]any{true: "a"}},
		{src: "~: a\n", want: map[any]any{nil: "a"}},
		{src: "0.5: a\n", want: map[any]any{0.5: "a"}},
	} {
		assert.Equal(t, tc.want, decodeInto(t, tc.src), "%q keeps the key's type", tc.src)
	}
}

// TestFixedUseStringKeysReadsEveryKeyAsText: with the option, every scalar key
// comes back as the text a map[string]any would hold it under.
//
// The walk keys a mapping by what each key resolves to,
// so this option sends a decode into an any to the tree, which honors it.
func TestFixedUseStringKeysReadsEveryKeyAsText(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want any
	}{
		{src: "true: a\n", want: map[string]any{"true": "a"}},
		{src: "~: a\n", want: map[string]any{"null": "a"}},
		{src: "0.5: a\n", want: map[string]any{"0.5": "a"}},
		{src: "1: a\n", want: map[string]any{"1": "a"}},
		{src: "a: 1\n", want: map[string]any{"a": uint64(1)}},
	} {
		assert.Equal(t, tc.want, decodeInto(t, tc.src, codec.UseStringKeys()), "%q", tc.src)
	}
}

// TestToJSONStringifies checks that ToJSON writes a key that is not a string by its name.
//
// A JSON member name is a string, so ToJSON has no choice.
// It keeps what the type gives the name: a float key keeps its '.', as "0.5" does.
func TestToJSONStringifies(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{src: "true: a\n", want: `{"true":"a"}`},
		{src: "~: a\n", want: `{"null":"a"}`},
		{src: "0.5: a\n", want: `{"0.5":"a"}`},
	} {
		out, err := codec.ToJSON([]byte(tc.src))
		require.NoError(t, err, "%q", tc.src)
		assert.JSONEq(t, tc.want, string(out), "%q", tc.src)
	}
}
