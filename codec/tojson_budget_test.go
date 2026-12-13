// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// aliasChain writes levels anchors, each a sequence naming the one before it 10 times.
func aliasChain(levels int) string {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < levels; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [%s]\n", i, i, repeatAlias(fmt.Sprintf("a%d", i-1), 10))
	}

	return b.String()
}

// mergeChain writes levels anchors, each a mapping merging the one before it 10 times. It converts to a few tokens.
func mergeChain(levels int) string {
	var b strings.Builder
	b.WriteString("m0: &m0 {k: 1}\n")
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&b, "m%d: &m%d {<<: [%s]}\n", i, i, repeatAlias(fmt.Sprintf("m%d", i-1), 10))
	}

	return b.String()
}

func repeatAlias(name string, times int) string {
	return strings.TrimSuffix(strings.Repeat("*"+name+", ", times), ", ")
}

type toJSONBudgetCase struct {
	name, src string
	message   string
}

func toJSONBudgetCases() iter.Seq[toJSONBudgetCase] {
	const (
		values  = "values against a budget of"
		entries = "entries against a budget of"
		bytes   = "bytes against a budget of"
	)
	long := strings.Repeat("x", 50_000)

	return slices.Values([]toJSONBudgetCase{
		{name: "a chain of aliases", src: aliasChain(12), message: values},
		{name: "a chain of aliases in a later document", src: "a: 1\n---\n" + aliasChain(12), message: values},
		{
			name:    "documents that each stay within the budget",
			src:     strings.Repeat(aliasChain(4)+"---\n", 200),
			message: values,
		},
		{
			name:    "a chain of aliases under a merge",
			src:     aliasChain(12) + "b: &b {k: *a11}\nc:\n  <<: *b\n",
			message: values,
		},
		{name: "a chain of merges", src: mergeChain(12), message: entries},
		{
			name:    "a long string named many times",
			src:     "a: &a " + long + "\nb: [" + repeatAlias("a", 4_000) + "]\n",
			message: bytes,
		},
		{
			name:    "a long string named many times as a key",
			src:     "a: &a " + long + "\nb:\n" + strings.Repeat("- *a : 1\n", 4_000),
			message: bytes,
		},
		{
			name:    "a long string named many times as an explicit key",
			src:     "a: &a " + long + "\nb:\n" + strings.Repeat("- ? *a\n  : 1\n", 4_000),
			message: bytes,
		},
		{
			name:    "a long string named many times as the key of a merge",
			src:     "a: &a " + long + "\nb:\n" + strings.Repeat("- <<: &m {*a : 1}\n", 4_000),
			message: bytes,
		},
	})
}

func TestToJSONBoundsAliases(t *testing.T) {
	t.Parallel()

	for tc := range toJSONBudgetCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			out, err := codec.ToJSON([]byte(tc.src), parser.WithMergeKeys())
			require.ErrorIs(t, err, yamlerrors.ErrExcessiveAliasing)
			assert.ErrorContains(t, err, tc.message)
			assert.Empty(t, out)
		})
	}
}

// TestJSONTokensBoundMerges checks the one limit ToJSONTokens sets on its own. A chain of merges makes no token while
// it is read, so neither Budget nor the range body can stop it.
func TestJSONTokensBoundMerges(t *testing.T) {
	t.Parallel()

	s := codec.ToJSONTokens([]byte(mergeChain(12)), parser.WithMergeKeys())
	for range s.Tokens() {
	}
	require.ErrorIs(t, s.Err(), yamlerrors.ErrExcessiveAliasing)
}

// TestToJSONKeepsReasonableAliases checks that the limits leave alone documents that use aliases as templates.
func TestToJSONKeepsReasonableAliases(t *testing.T) {
	t.Parallel()

	var template strings.Builder
	for i := range 50 {
		fmt.Fprintf(&template, "  key%d: %s\n", i, strings.Repeat("v", 40))
	}

	for _, tc := range []struct{ name, src string }{
		{"an alias per element", "a: &a\n" + template.String() + "b: [" + repeatAlias("a", 1_000) + "]\n"},
		{"a merge per entry", "a: &a\n" + template.String() + "b:\n" + strings.Repeat("- <<: *a\n  own: 1\n", 10_000)},
		{"no alias, a long string", "a: " + strings.Repeat("x", 3<<20) + "\n"},
		{"no alias, many short values", "a: [" + strings.Repeat("1,", 500_000) + "]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			out, err := codec.ToJSON([]byte(tc.src), parser.WithMergeKeys())
			require.NoError(t, err)
			assert.TrueT(t, json.Valid(out))
		})
	}
}
