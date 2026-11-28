// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestAContinuationLineIsIndentedPastItsStart checks the two refusals indent.go makes, each beside a document it reads.
//
// checkFlowIndent refuses a further line of a flow collection that is not indented past the line the collection
// started on, and checkContinuationIndent does the same for a quoted scalar. Inside a block collection the
// indentation is s-indent(n), spaces only, so a line led by a tab clears nothing. At the root n is 0, and any line
// continues the node. A blank line indents nothing and is read in both.
func TestAContinuationLineIsIndentedPastItsStart(t *testing.T) {
	t.Parallel()

	const (
		flow   = "a flow collection continues on a line that is not indented past the one it started on"
		scalar = "a scalar continues on a line that is not indented past the one it started on"
	)

	for _, tc := range []struct {
		src  string
		want string
	}{
		{"key: [a,\nb]\n", flow},
		{"key: [a,\n\tb]\n", flow},
		// The tab ends the indentation, so the spaces after it count for nothing.
		{"key: [a,\n\t b]\n", flow},
		{"- [a,\n\t b]\n", flow},
		{"key: {a: 1,\n\t b: 2}\n", flow},
		{"key:\n  [a,\n\t   b]\n", flow},
		{"  - [a,\n  b]\n", flow},
		{"key: [a,\n b]\n", ""},
		{"key: [a,\n\n b]\n", ""},
		{"key: [a,\n \tb]\n", ""},
		{"[a,\nb]\n", ""},
		{"[a,\n\tb]\n", ""},
		{"{a: 1,\n\tb: 2}\n", ""},

		{"quoted: \"a\nb\"\n", scalar},
		{"quoted: 'a\nb'\n", scalar},
		{"- \"a\nb\"\n", scalar},
		{"quoted: \"a\n b\"\n", ""},
		{"- \"a\n  b\"\n", ""},
		{"\"a\nb\"\n", ""},
	} {
		_, err := scanTokens(tc.src)
		if tc.want == "" {
			assert.NoErrorf(t, err, "%q", tc.src)

			continue
		}
		require.Errorf(t, err, "%q", tc.src)
		assert.ErrorContainsf(t, err, tc.want, "%q", tc.src)
	}
}
