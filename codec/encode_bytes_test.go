// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"iter"
	"slices"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
)

type rawBytes []byte

// encodeBytesCases covers a byte slice, written as "!!binary", and a byte array, written as a sequence.
func encodeBytesCases() iter.Seq[encodeCase] {
	return slices.Values([]encodeCase{
		{"bytes/slice", "!!binary aGk=\n", []byte("hi"), nil},
		{"bytes/non-utf8", "!!binary /wA=\n", []byte{0xff, 0}, nil},
		{"bytes/empty", "!!binary \"\"\n", []byte{}, nil},
		{"bytes/nil", "!!binary \"\"\n", []byte(nil), nil},
		{"bytes/named", "!!binary aGk=\n", rawBytes("hi"), nil},
		{"bytes/field", "b: !!binary aGk=\n", struct {
			B []byte `yaml:"b"`
		}{B: []byte("hi")}, nil},
		{"bytes/in-any", "b: !!binary aGk=\n", map[string]any{"b": []byte("hi")}, nil},
		{"bytes/in-list", "- !!binary aGk=\n- !!binary bw==\n", [][]byte{[]byte("hi"), []byte("o")}, nil},
		{"bytes/json", "{\"b\": \"aGk=\"}\n", map[string]any{"b": []byte("hi")}, []codec.EncodeOption{codec.JSON()}},
		{"bytes/flow", "{b: !!binary aGk=}\n", map[string]any{"b": []byte("hi")}, []codec.EncodeOption{codec.Flow(true)}},
		{"bytes/array", "- 1\n- 2\n", [2]byte{1, 2}, nil},
	})
}

func TestEncodedBytesReadBack(t *testing.T) {
	type holder struct {
		B []byte   `yaml:"b"`
		R rawBytes `yaml:"r"`
		E []byte   `yaml:"e"`
		A any      `yaml:"a"`
	}
	in := holder{B: []byte{0, 1, 0xfe, 0xff}, R: rawBytes("text"), A: []byte("hi")}

	out, err := codec.Marshal(in)
	require.NoError(t, err)
	var got holder
	require.NoError(t, codec.Unmarshal(out, &got))

	assert.Equal(t, in.B, got.B)
	assert.Equal(t, in.R, got.R)
	// A nil slice is written as `!!binary ""`, and reads back empty, as a nil []int written "[]" does.
	assert.NotNil(t, got.E)
	assert.Empty(t, got.E)
	// Read into an any, a "!!binary" is a Base64, which keeps the text and decodes on demand.
	b, ok := got.A.(codec.Base64)
	require.True(t, ok, "%T", got.A)
	decoded, err := b.Bytes()
	require.NoError(t, err)
	assert.Equal(t, []byte("hi"), decoded)
}
