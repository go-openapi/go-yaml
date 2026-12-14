// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// TestAliasIdentityAllocations checks that the duplicate check does not copy a long node for each alias naming it.
func TestAliasIdentityAllocations(t *testing.T) {
	const entries = 4000

	var chain, keys strings.Builder
	chain.WriteString("a0: &a0 [x]\n")
	keys.WriteString("k: &k " + strings.Repeat("z", 40*entries) + "\n")
	for i := range entries {
		fmt.Fprintf(&chain, "a%d: &a%d [*a%d]\n", i+1, i+1, i)
		fmt.Fprintf(&keys, "? [*k, %d]\n: 1\n", i)
	}

	for _, tc := range []struct {
		name, doc string
		limit     uint64
	}{
		{"a chain of anchors", chain.String(), 30 << 20},       // 51 MB when each anchor holds the identity of the chain
		{"keys naming a long scalar", keys.String(), 30 << 20}, // 633 MB with a copy per key
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := parser.ParseBytes([]byte(tc.doc))
			runtime.ReadMemStats(&after)

			require.NoError(t, err)
			assert.LessT(t, after.TotalAlloc-before.TotalAlloc, tc.limit)
		})
	}
}

// TestDuplicateKeyThroughALongAlias checks that an alias that is the whole key is compared whatever its length.
func TestDuplicateKeyThroughALongAlias(t *testing.T) {
	long := strings.Repeat("z", 10_000)

	for _, doc := range []string{
		"k: &k " + long + "\n*k : 1\n" + long + ": 2\n",
		"k: &k [" + long + "]\n*k : 1\n? [" + long + "]\n: 2\n",
	} {
		file, err := parser.ParseBytes([]byte(doc))
		require.NoError(t, err)

		body, ok := file.Docs[0].Body.(*ast.MappingNode)
		require.True(t, ok)
		assert.Len(t, body.Duplicates, 1)
	}
}
