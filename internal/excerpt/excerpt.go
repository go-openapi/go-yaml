// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package excerpt formats the lines of a document around a token, for an error to print under its message.
package excerpt

import (
	"fmt"
	"strings"

	"github.com/go-openapi/go-yaml/token"
)

// These are the ANSI escapes of a colored excerpt.
// The line number is bold bright white, and the message bright red.
const (
	lineNumberOn  = "\x1b[1;97m"
	lineNumberOff = "\x1b[22;0m"
	messageOn     = "\x1b[91m"
	messageOff    = "\x1b[0m"
)

// Message returns msg, in red when colored is set.
func Message(msg string, colored bool) string {
	if !colored {
		return msg
	}

	return messageOn + msg + messageOff
}

// Source returns the lines of src around tk, with tk's line marked and a caret under its column.
//
// src is the document that holds the token, or some consecutive lines of it.
// firstLine is the line number of its first line.
// The lines come from the document itself and not from its tokens, so the excerpt shows the text as the user wrote it.
func Source(src string, firstLine int, tk *token.Token, colored bool) string {
	const context = 3

	lines := splitLines(src)
	if n := len(lines); n > 0 && lines[n-1] == "" {
		// A document that ends with a line break has no line after it.
		lines = lines[:n-1]
	}

	errLine := int(tk.Position.Line)
	// The token records the breaks from its first character to the end of the gap after it,
	// and whether that gap starts with a break.
	lastLine := errLine + int(tk.BreaksAfterLeading())
	if tk.TrailingBreaks() > 0 {
		lastLine--
	}

	from := max(errLine-context, firstLine)
	to := min(lastLine+context, firstLine+len(lines)-1)
	if from > to {
		return ""
	}
	// Skip the blank lines at the start of the window.
	// Check the index as well as errLine, because a token whose line is past the end of the text would read past it.
	for from < errLine && from-firstLine < len(lines) && strings.TrimSpace(lines[from-firstLine]) == "" {
		from++
	}

	var out strings.Builder
	prefixLen := len(fmt.Sprintf("  %2d | ", errLine))
	for num := from; num <= to; num++ {
		line := lines[num-firstLine]
		if num == to {
			// Trailing space on the last line of the window is invisible, and would leave the caret past the text.
			line = strings.TrimRight(line, " \t")
		}
		out.WriteString(lineNumber(num, errLine, colored))
		out.WriteString(line)
		out.WriteString("\n")
		// The caret comes after the last line of the token and not the first:
		// the error is usually about the text expected after the token.
		if num == lastLine {
			out.WriteString(strings.Repeat(" ", prefixLen+int(tk.Position.Column)-1))
			out.WriteString("^\n")
		}
	}

	// Keep the line break after the caret when the caret ends the window.
	// It separates the caret from the text the caller writes next.
	if lastLine >= to {
		return out.String()
	}

	return strings.TrimSuffix(out.String(), "\n")
}

// lineNumber returns the margin of line num, with a ">" mark on the line in error.
func lineNumber(num, errLine int, colored bool) string {
	margin := fmt.Sprintf("  %2d | ", num)
	if num == errLine {
		margin = fmt.Sprintf("> %2d | ", num)
	}
	if !colored {
		return margin
	}

	return lineNumberOn + margin + lineNumberOff
}

// splitLines cuts src at the line breaks the scanner counts: "\r\n", "\r" or "\n".
//
// Splitting on "\n" alone gives fewer lines than the scanner counts.
// A token's Position.Line would then be past the end of the result.
// "\r\r\r\r0\n " is six lines to the scanner and two to strings.Split.
func splitLines(src string) []string {
	lines := make([]string, 0, strings.Count(src, "\n")+strings.Count(src, "\r")+1)

	var start int
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\n':
			lines = append(lines, src[start:i])
			start = i + 1
		case '\r':
			lines = append(lines, src[start:i])
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}

	return append(lines, src[start:])
}
