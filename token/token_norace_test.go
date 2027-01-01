// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package token

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
)

// The tests of this file count allocations. The race detector makes sync.Pool drop objects at random, and allocates on
// its own, so the counts hold only without it.

// Typing a scalar reads its text and allocates nothing, whether or not the text
// turns out to be a number.
func TestMakeDoesNotAllocate(t *testing.T) {
	for _, value := range []string{
		"1234567890", "3.25", "0xFF", "0o755", "0b1010", "-42",
		"18446744073709551615", "9223372036854775807", "-9223372036854775808",
		"plain text", "true", "null", "",
		// A leading zero opens an octal number under YAML 1.1, where 8 and 9 are not digits.
		// The 1.2 core schema reads these as decimal.
		"000999", "0008", "1e400",
		// Parsing these two would allocate:
		// "1_000" needs its separators removed, and "-18446744073709551615" overflows an int64,
		// for which strconv returns a *NumError with a copy of the text.
		// Make does not parse them: the grammar alone gives their type.
		"1_000", "-18446744073709551615",
	} {
		allocs := testing.AllocsPerRun(200, func() {
			sink = Make(value, value, Position{})
		})
		assert.Zerof(t, allocs, "typing %q allocated %.1f times", value, allocs)
	}
}

var sink Token
