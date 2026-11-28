// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// TestATabOpeningALine checks what scanTab does with a tab at the start of a line in block context.
//
// A tab before content cannot be indentation and is refused. A tab on a line holding nothing else is a blank line,
// and a tab in a flow collection or before a root node is separation, so those are read.
// comment_test.go holds the tab before a comment.
func TestATabOpeningALine(t *testing.T) {
	t.Parallel()

	const refused = "found character '\t' that cannot start any token"

	for _, tc := range []struct {
		src  string
		want string
	}{
		{"a:\n\tb: 1\n", refused},
		{"a: 1\n\t\nb: 2\n", ""},
		{"a: 1\n\t  \nb: 2\n", ""},
		{"[a,\n\tb]\n", ""},
		{"\tb\n", ""},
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
