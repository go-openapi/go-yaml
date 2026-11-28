// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
)

// TestCheckTagText checks the message checkTagText returns for each tag the YAML 1.2 grammar refuses,
// and that it returns none for each shape the grammar admits.
//
// The accepting rows matter as much as the refusing ones: a tag wrongly refused breaks no other test.
func TestCheckTagText(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		tag  string
		want string
	}{
		// Admitted: the non-specific tag, a verbatim tag, and the three shorthand handles.
		{"!", ""},
		{"!<tag:yaml.org,2002:str>", ""},
		{"!<a,b>", ""},
		{"!local", ""},
		{"!!str", ""},
		{"!e-1!suffix", ""},
		{"!x%2Fy", ""},

		{"!<x", "a verbatim tag must end with '>'"},
		{"!<>", "a verbatim tag must name a URI between '<' and '>'"},
		{"!<a{b>", `a tag cannot hold "{"`},
		{"!a.b!c", "a tag handle takes letters, digits and '-' between its '!' characters"},
		{"!!", "a tag must name a suffix after its handle"},
		{"!e!", "a tag must name a suffix after its handle"},
		{"!x%2", "a '%' in a tag must be followed by two hexadecimal digits"},
		{"!x%zz", "a '%' in a tag must be followed by two hexadecimal digits"},
		// A shorthand suffix takes no flow indicator, which a verbatim URI does.
		{"!x,y", `a tag cannot hold ","`},
		{"!!<x>", `a tag cannot hold "<"`},
	} {
		assert.Equalf(t, tc.want, checkTagText(tc.tag), "checkTagText(%q)", tc.tag)
	}
}

// TestCheckTagPrefix checks the message CheckTagPrefix returns for the prefix of a "%TAG" directive.
//
// A local prefix opens with "!" and takes URI characters after it. A global prefix opens with a tag character,
// so a flow indicator may follow its first character and not stand first.
func TestCheckTagPrefix(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		prefix string
		want   string
	}{
		{"!", ""},
		{"!my-", ""},
		{"!a,b", ""},
		{"tag:yaml.org,2002:", ""},
		{"%21x", ""},

		{",x", `a tag cannot hold ","`},
		{"!a%", "a '%' in a tag must be followed by two hexadecimal digits"},
		{"tag:x<", `a tag cannot hold "<"`},
	} {
		assert.Equalf(t, tc.want, CheckTagPrefix(tc.prefix), "CheckTagPrefix(%q)", tc.prefix)
	}
}
