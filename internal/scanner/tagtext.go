// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"fmt"
	"strings"
)

// These constants list the punctuation a tag may hold, from the YAML 1.2 grammar.
//
//	ns-uri-char ::= "%" ns-hex-digit ns-hex-digit | ns-word-char
//	              | "#" | ";" | "/" | "?" | ":" | "@" | "&" | "=" | "+" | "$"
//	              | "," | "_" | "." | "!" | "~" | "*" | "'" | "(" | ")"
//	              | "[" | "]"
//	ns-tag-char ::= ns-uri-char - "!" - c-flow-indicator
//
// Neither set holds "<" or ">", so "!!<x>" is not a valid tag.
// A lone "%" is not a URI character either.
//
//nolint:dupword // no it's not a duplicate in the grammar line.
const (
	uriPunctuation = "-#;/?:@&=+$,_.!~*'()[]"
	tagPunctuation = "-#;/?:@&=+$_.~*'()"
)

func isURIChar(c byte) bool {
	return isWordChar(c) || strings.IndexByte(uriPunctuation, c) >= 0
}

func isTagChar(c byte) bool {
	return isWordChar(c) || strings.IndexByte(tagPunctuation, c) >= 0
}

// isWordChar reports whether c is in ns-word-char: a letter, a digit or "-".
func isWordChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		return true
	default:
		return false
	}
}

func isHexDigit(c byte) bool {
	switch {
	case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		return true
	default:
		return false
	}
}

// checkTagText returns an error message if the YAML 1.2 grammar does not allow value as a tag, or "" if it does.
//
// value is the tag as written, with its leading "!".
// Three forms are legal: the non-specific "!" alone, a verbatim "!<uri>", and a shorthand.
// A shorthand is a handle of "!", "!!" or "!name!" followed by at least one tag character.
func checkTagText(value string) string {
	if value == "" || value[0] != '!' {
		// This is not a tag.
		// Callers never pass such a value.
		return ""
	}
	if value == "!" {
		// c-non-specific-tag disables tag resolution.
		return ""
	}

	if strings.HasPrefix(value, "!<") {
		return checkVerbatimTag(value)
	}

	return checkShorthandTag(value)
}

// checkVerbatimTag checks "!<uri>" against c-verbatim-tag, which needs at least one URI character between the brackets.
func checkVerbatimTag(value string) string {
	if !strings.HasSuffix(value, ">") || len(value) < len("!<>") {
		return "a verbatim tag must end with '>'"
	}

	uri := value[len("!<") : len(value)-1]
	if uri == "" {
		return "a verbatim tag must name a URI between '<' and '>'"
	}

	return checkURI(uri, isURIChar)
}

// checkShorthandTag checks "!suffix", "!!suffix" and "!handle!suffix" against c-ns-shorthand-tag,
// whose suffix needs at least one tag character.
func checkShorthandTag(value string) string {
	rest := value[1:]

	if strings.HasPrefix(rest, "!") {
		// The secondary handle, "!!".
		rest = rest[1:]
	} else if i := strings.IndexByte(rest, '!'); i >= 0 {
		// This is a named handle, "!name!", whose name holds only word characters.
		// The parser reports an undeclared handle as undefined, not as a malformed tag.
		for j := range i {
			if !isWordChar(rest[j]) {
				return "a tag handle takes letters, digits and '-' between its '!' characters"
			}
		}
		rest = rest[i+1:]
	}

	if rest == "" {
		return "a tag must name a suffix after its handle"
	}

	return checkURI(rest, isTagChar)
}

// checkURI checks every character of text with admits, and reads "%" as the start of a percent escape.
func checkURI(text string, admits func(byte) bool) string {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '%' {
			if i+2 >= len(text) || !isHexDigit(text[i+1]) || !isHexDigit(text[i+2]) {
				return "a '%' in a tag must be followed by two hexadecimal digits"
			}
			i += 2

			continue
		}
		if !admits(c) {
			// Keep this message the same as in scanTag,
			// so that the two are one entry in the vocabulary of error messages.
			return fmt.Sprintf("a tag cannot hold %q", string(c))
		}
	}

	return ""
}

// CheckTagPrefix returns an error message if the YAML 1.2 grammar does not allow prefix
// in a "%TAG" directive, or "" if it does.
//
//	ns-tag-prefix          ::= c-ns-local-tag-prefix | ns-global-tag-prefix
//	c-ns-local-tag-prefix  ::= "!" ns-uri-char*
//	ns-global-tag-prefix   ::= ns-tag-char ns-uri-char*
//
// The scanner reads a directive's parameters as plain text, so the parser calls this on the prefix once it has read it.
func CheckTagPrefix(prefix string) string {
	if strings.HasPrefix(prefix, "!") {
		return checkURI(prefix[1:], isURIChar)
	}
	if prefix != "" && prefix[0] != '%' && !isTagChar(prefix[0]) {
		return fmt.Sprintf("a tag cannot hold %q", string(prefix[0]))
	}

	return checkURI(prefix, isURIChar)
}
