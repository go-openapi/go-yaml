// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"bytes"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
)

func TestKYAMLRefusesTheLayoutOptions(t *testing.T) {
	for name, opt := range map[string]codec.EncodeOption{
		"Indent":                     codec.Indent(4),
		"IndentSequence":             codec.IndentSequence(true),
		"Flow":                       codec.Flow(true),
		"JSON":                       codec.JSON(),
		"UseSingleQuote":             codec.UseSingleQuote(true),
		"UseLiteralStyleIfMultiline": codec.UseLiteralStyleIfMultiline(true),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := codec.Marshal(map[string]int{"a": 1}, codec.KYAML(), opt)
			require.Error(t, err)
			_, err = codec.Marshal(map[string]int{"a": 1}, opt, codec.KYAMLCompact())
			require.Error(t, err)
		})
	}
}

func TestKYAMLOpensEveryDocumentWithASeparator(t *testing.T) {
	var out bytes.Buffer
	enc := codec.NewEncoder(&out, codec.KYAMLCompact())
	require.NoError(t, enc.Encode(map[string]int{"a": 1}))
	require.NoError(t, enc.Encode([]string{"yes", "no"}))

	assert.Equal(t, "---\n{a: 1}\n---\n[\"yes\", \"no\"]\n", out.String())
}

func TestKYAMLQuotesStringsTheEncoderWouldLeavePlain(t *testing.T) {
	got, err := codec.Marshal(map[string]any{"true": "1", "x": "a: b", "z": "plain"}, codec.KYAMLCompact())
	require.NoError(t, err)

	assert.Equal(t, "---\n{\"true\": \"1\", x: \"a: b\", z: \"plain\"}\n", string(got))
}

func TestKYAMLWritesABase64AsAString(t *testing.T) {
	got, err := codec.Marshal(map[string]any{"b": codec.Base64("aGk=")}, codec.KYAMLCompact())
	require.NoError(t, err)

	assert.Equal(t, "---\n{b: \"aGk=\"}\n", string(got))
}
