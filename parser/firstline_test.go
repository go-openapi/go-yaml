// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"math"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/parser"
)

func TestWithFirstLine(t *testing.T) {
	t.Parallel()

	const first = 40
	for _, src := range []string{"a: 1\nb: |\n  x\n\n  y\nc: [\n  d]\n", "\ufeffa: 1\n"} {
		plain, err := parser.ParseBytes([]byte(src))
		require.NoError(t, err)
		shifted, err := parser.ParseBytes([]byte(src), parser.WithFirstLine(first))
		require.NoError(t, err)
		assert.Equal(t, plain.String(), shifted.String())

		was, is := plain.Docs[0].Body.GetToken().Position, shifted.Docs[0].Body.GetToken().Position
		assert.Equal(t, was.Line+first-1, is.Line)
		assert.Equal(t, was.Offset(), is.Offset())
	}

	for _, src := range []string{"a: 1\nb: [\n", "a: 1\nb: \x01\n", "a: 1\nb: \x7f\n", "a: 1\nb: \x80\n"} {
		_, plain := parser.ParseBytes([]byte(src))
		require.Error(t, plain)
		_, shifted := parser.ParseBytes([]byte(src), parser.WithFirstLine(first))
		require.Error(t, shifted)
		moved := strings.NewReplacer("[2:", "[41:", "   1 |", "  40 |", ">  2 |", "> 41 |").Replace(plain.Error())
		assert.Equal(t, moved, shifted.Error())
	}

	// A line past the last number a position holds keeps the parse going.
	_, err := parser.ParseBytes([]byte("a: 1\nb: 2\n"), parser.WithFirstLine(math.MaxInt))
	require.NoError(t, err)
}
