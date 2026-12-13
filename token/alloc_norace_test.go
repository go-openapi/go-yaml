// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package token_test

import (
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/token"
	"github.com/go-openapi/testify/v2/assert"
)

// The tests of this file count allocations. The race detector makes sync.Pool drop objects at random, and allocates on
// its own, so the counts hold only without it.

// TestParseTimestampAllocatesNothingOnAMiss checks a text that is no timestamp costs no allocation.
func TestParseTimestampAllocatesNothingOnAMiss(t *testing.T) {
	allocs := testing.AllocsPerRun(100, func() {
		_, _ = token.ParseTimestamp("2001-12-14 21:59:43.10 -5x")
		_, _ = token.ParseTimestamp("1234")
	})
	assert.Zero(t, allocs)
}

// TestReservedTagOfReadsEveryKeywordWithoutAllocating expands each reserved keyword to its URI, reads it back, and
// counts the allocations of the read.
func TestReservedTagOfReadsEveryKeywordWithoutAllocating(t *testing.T) {
	for _, keyword := range []token.ReservedTagKeyword{
		token.IntegerTag, token.FloatTag, token.NullTag, token.SequenceTag, token.MappingTag, token.StringTag,
		token.BinaryTag, token.OrderedMapTag, token.SetTag, token.TimestampTag, token.BooleanTag, token.MergeTag,
	} {
		uri := token.YAMLTagPrefix + strings.TrimPrefix(string(keyword), "!!")
		got, ok := token.ReservedTagOf(uri)
		assert.Truef(t, ok, "%q", uri)
		assert.Equalf(t, keyword, got, "%q", uri)
		assert.Zerof(t, testing.AllocsPerRun(100, func() { _, _ = token.ReservedTagOf(uri) }), "%q", uri)
	}
}
