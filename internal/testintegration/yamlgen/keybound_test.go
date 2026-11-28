// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlgen_test

import (
	"strings"
	"testing"

	yamloracle "github.com/go-openapi/conformance-suites/yaml"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml"
)

// TestAScalarKeyPast1024CharactersIsRead pins a departure from the grammar, kept by ruling.
//
// 7.4.2 puts the ':' of an implicit key at most 1024 characters past the start of the key, and the recognizer
// enforces it: a plain key of 1025 characters before ": v" is not YAML 1.2. The library reads it. The bound exists
// to cap a reader's lookahead, and the parser applies it only where a key is still undecided, to a non-scalar key
// written without "?" (see parser.TestANonScalarKeyIsBoundedUnlessAnnounced). A scalar key is read at any length,
// as perlref and libfyaml read it.
//
// The day the recognizer accepts the long key, the departure is gone and this test fails: drop the grammar half.
// The day the library refuses it, the ruling has changed.
func TestAScalarKeyPast1024CharactersIsRead(t *testing.T) {
	oracle := yamloracle.NewRecognizer(4096)

	for _, n := range []int{1024, 1025} {
		key := strings.Repeat("k", n)
		src := key + ": v\n"

		var got any
		require.NoErrorf(t, yaml.Unmarshal([]byte(src), &got), "a plain key of %d characters", n)
		assert.Equalf(t, map[string]any{key: "v"}, got, "a plain key of %d characters", n)

		assert.Equalf(t, n <= 1024, oracle.Stream([]byte(src)).OK,
			"the grammar's verdict on a plain implicit key of %d characters", n)
	}

	// The control: an explicit key carries no bound, for the grammar and for the library.
	key := strings.Repeat("k", 1025)
	src := "? " + key + "\n: v\n"

	require.True(t, oracle.Stream([]byte(src)).OK, "an explicit key of 1025 characters")

	var got any
	require.NoError(t, yaml.Unmarshal([]byte(src), &got))
	assert.Equal(t, map[string]any{key: "v"}, got)
}
