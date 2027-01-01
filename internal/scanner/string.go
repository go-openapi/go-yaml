// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"bytes"
	"fmt"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

// scanSingleQuoted reads a single-quoted scalar.
// It returns false when the quote belongs to a plain scalar or an anchor name.
func (s *Scanner) scanSingleQuoted(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('\'') {
		return false, nil
	}
	tk, err := s.scanSingleQuote(ctx)
	if err != nil {
		return false, err
	}
	s.endQuoted(ctx, tk)

	return true, nil
}

// scanDoubleQuoted reads a double-quoted scalar.
// It returns false when the quote belongs to a plain scalar or an anchor name.
func (s *Scanner) scanDoubleQuoted(ctx *Context) (bool, error) {
	if ctx.existsBuffer() || s.inAnchorName('"') {
		return false, nil
	}
	tk, err := s.scanDoubleQuote(ctx)
	if err != nil {
		return false, err
	}
	s.endQuoted(ctx, tk)

	return true, nil
}

// endQuoted emits the token of a quoted scalar and corrects the line state after it.
func (s *Scanner) endQuoted(ctx *Context, tk token.Token) {
	ctx.addTokenValue(tk)
	ctx.clear()
	s.leaveQuotedLines(ctx)
}

// leaveQuotedLines corrects the line state after a quoted scalar that spans several lines.
//
// At each break inside the scalar, progressLine sets isFirstCharAtLine.
// The scan then reads the rest of the line with progressColumn, which does not clear it and counts no indentation.
// After the closing quote the scan is in the middle of a line,
// so leaveQuotedLines clears isFirstCharAtLine and sets indentNum to the number of spaces at the start of the line.
// Without this, in "a: \"double" over "  quotes\" # lala", the space before "# lala" would count as indentation.
func (s *Scanner) leaveQuotedLines(ctx *Context) {
	if !s.isFirstCharAtLine || s.column == 1 {
		return
	}
	s.isFirstCharAtLine = false

	start := ctx.idx
	for start > 0 && ctx.src[start-1] != '\n' && ctx.src[start-1] != '\r' {
		start--
	}
	var indent int
	for i := start; i < ctx.idx && ctx.src[i] == ' '; i++ {
		indent++
	}
	s.indentNum = indent
}

// scanSingleQuote reads a single-quoted scalar from the opening quote to the closing one, and returns its token.
func (s *Scanner) scanSingleQuote(ctx *Context) (token.Token, error) {
	ctx.addOriginBuf('\'')
	baseIndent := s.contentIndent()
	srcpos := s.pos()
	startIndex := ctx.idx + 1
	src := ctx.src
	size := len(src)

	// The value of a single-quoted scalar is the source between its quotes,
	// unless a line break is folded or a "''" stands for one quote.
	// Until then the value is a slice of src and nothing is built: value stays empty and copied stays false.
	//
	// The first rewrite copies the text read so far, and the rest of the scalar is appended to it.
	value := s.quoted[:0]
	copied := false
	keep := func(upto int) {
		if !copied {
			value = append(value, src[startIndex:upto]...)
			copied = true
		}
	}

	isFirstLineChar := false
	isNewLine := false

	var width int
	for idx := startIndex; idx < size; idx += width {
		var c rune
		c, width = utf8.DecodeRuneInString(src[idx:])
		if !isNewLine {
			s.progressColumn(ctx, 1)
		} else {
			isNewLine = false
		}
		ctx.addOriginBuf(c)

		switch {
		case isNewLineChar(c):
			keep(idx)
			if c == '\r' && idx+1 < size && src[idx+1] == '\n' {
				// A "\r\n" is one line break.
				// Read as two, it would fold to "\n" where a "\n" folds to " ",
				// and every token after the scalar would be one line too low.
				ctx.addOriginBuf('\n')
				s.progress(ctx, 1)
				width++
			}
			var err error
			if value, err = s.foldQuotedLineBreak(ctx, value, isFirstLineChar, src[idx+width:], baseIndent); err != nil {
				return token.Token{}, err
			}
			isFirstLineChar = true
			isNewLine = true

			continue
		case isFirstLineChar && c == ' ':
			continue
		case isFirstLineChar && c == '\t':
			if s.lastDelimColumn >= s.column && !s.isFlowMode() {
				return token.Token{}, ErrInvalidToken("a tab cannot stand for the indentation of a line in a single-quoted scalar", token.Invalid(ctx.origin(), s.pos()))
			}

			continue
		case c != '\'':
			if copied {
				value = utf8.AppendRune(value, c)
			}
			isFirstLineChar = false

			continue
		case idx+width < len(ctx.src) && ctx.src[idx+width] == '\'':
			// '' stands for one ' character.
			keep(idx)
			value = utf8.AppendRune(value, c)
			ctx.addOriginBuf(c)
			idx++
			s.progressColumn(ctx, 1)

			continue
		default:
			// This is the closing quote.

			s.progressColumn(ctx, 1)
			text := src[startIndex:idx]
			if copied {
				text = string(value)
				s.quoted = value[:0]
			}

			ctx.holdQuotedOnly(startIndex, idx)

			return token.MakeSingleQuote(text, ctx.origin(), srcpos), nil
		}
	}

	s.progressColumn(ctx, 1)

	return token.Token{}, ErrInvalidToken("a single-quoted scalar is not closed by a single quote", token.Invalid(ctx.origin(), srcpos))
}

// foldQuotedLineBreak folds a line break of a quoted scalar into value.
// It drops the spaces at the end of the line and appends a space, or a line feed if the line was empty.
// It then returns an error if rest, the text after the break,
// starts with a document marker or with a continuation line not indented past baseIndent.
func (s *Scanner) foldQuotedLineBreak(ctx *Context, value []byte, emptyLine bool, rest string, baseIndent int) ([]byte, error) {
	value = bytes.TrimRight(value, " ")
	if emptyLine {
		value = append(value, '\n')
	} else {
		value = append(value, ' ')
	}
	s.progressLine(ctx)
	if rest == "" {
		return value, nil
	}
	if err := s.validateDocumentSeparatorMarker(ctx, rest); err != nil {
		return nil, err
	}
	if err := s.checkContinuationIndent(ctx, rest, baseIndent); err != nil {
		return nil, err
	}

	return value, nil
}

// scanDoubleQuote reads a double-quoted scalar from the opening quote to the closing one, and returns its token.
//
//nolint:mnd,gocyclo,cyclop,maintidx,gocognit // a case per rune to check and per escape sequence; named constants would not read better
func (s *Scanner) scanDoubleQuote(ctx *Context) (token.Token, error) {
	ctx.addOriginBuf('"')
	baseIndent := s.contentIndent()
	srcpos := s.pos()
	startIndex := ctx.idx + 1
	src := ctx.src
	size := len(src)
	// As in scanSingleQuote, the value is a slice of src until something rewrites it:
	// a folded line break, an escape, or a tab dropped before a line break.
	// The first time, keep copies the text read so far, and the rest is appended to it.
	// Most scalars have none of the three, and need no copy.
	value := s.quoted[:0]
	copied := false
	keep := func(upto int) {
		if !copied {
			value = append(value, src[startIndex:upto]...)
			copied = true
		}
	}
	isFirstLineChar := false
	isNewLine := false

	var width int
	for idx := startIndex; idx < size; idx += width {
		var c rune
		c, width = utf8.DecodeRuneInString(src[idx:])
		if !isNewLine {
			s.progressColumn(ctx, 1)
		} else {
			isNewLine = false
		}
		ctx.addOriginBuf(c)
		switch {
		case isNewLineChar(c):
			keep(idx)
			if c == '\r' && idx+1 < size && src[idx+1] == '\n' {
				// A "\r\n" is one line break, as in the escaped break below.
				// Read as two, it would fold to "\n" where a "\n" folds to " ",
				// and every token after the scalar would be one line too low.
				ctx.addOriginBuf('\n')
				s.progress(ctx, 1)
				width++
			}
			var err error
			if value, err = s.foldQuotedLineBreak(ctx, value, isFirstLineChar, src[idx+width:], baseIndent); err != nil {
				return token.Token{}, err
			}
			isFirstLineChar = true
			isNewLine = true

			continue
		case isFirstLineChar && c == ' ':
			continue
		case isFirstLineChar && c == '\t':
			if s.lastDelimColumn >= s.column && !s.isFlowMode() {
				return token.Token{}, ErrInvalidToken("a tab cannot stand for the indentation of a line in a double-quoted scalar", token.Invalid(ctx.origin(), s.pos()))
			}
			continue
		case c == '\\':
			keep(idx)
			isFirstLineChar = false
			if idx+1 >= size {
				value = utf8.AppendRune(value, c)

				continue
			}
			nextChar, _ := utf8.DecodeRuneInString(src[idx+1:])
			var progress int
			// Each escape for one character repeats the same three statements.
			// Keep them: this is the fastest version measured.
			// The switch compiles to a jump table whose constants are in the instruction stream.
			//
			// Two rewrites were measured with BenchmarkScannerNextToken, interleaved in one window,
			// and both were slower.
			// A [utf8.RuneSelf]-wide lookup table behind a five-case switch adds an indexed load:
			// +3.1% per token on escaped-dense-1000 (p=0.047, n=12).
			// One switch whose cases set only the character, with the three statements after it, adds a branch:
			// +1.2% geomean and +4.6% on escaped-100 (p=0.003, n=10).
			switch nextChar {
			case '0':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x00)
			case 'a':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x07)
			case 'b':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x08)
			case 't':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x09)
			case 'n':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x0A)
			case 'v':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x0B)
			case 'f':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x0C)
			case 'r':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x0D)
			case 'e':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x1B)
			case ' ':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x20)
			case '"':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x22)
			case '/':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x2F)
			case '\\':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x5C)
			case 'N':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x85)
			case '_':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0xA0)
			case 'L':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x2028)
			case 'P':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, 0x2029)
			case 'x':
				// \x00 needs at least 3 characters after the backslash.
				if idx+3 >= size {
					return token.Token{}, ErrInvalidToken("\\x takes two hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
				}
				progress = 3
				codeNum, isHex := hexDigitsToInt(src[idx+2 : idx+progress+1])
				if !isHex {
					return token.Token{}, ErrInvalidToken("\\x takes two hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
				}
				// Two hex digits give at most 0xFF, so the conversion to rune cannot wrap.
				value = utf8.AppendRune(value, rune(codeNum))
			case 'u':
				// \u0000 needs at least 5 characters after the backslash.
				if idx+5 >= size {
					return token.Token{}, ErrInvalidToken("\\u takes four hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
				}
				progress = 5
				codeNum, isHex := hexDigitsToInt(src[idx+2 : idx+6])
				if !isHex {
					return token.Token{}, ErrInvalidToken("\\u takes four hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
				}

				// Combine a surrogate pair into one code point.
				if codeNum >= 0xD800 && codeNum <= 0xDBFF {
					high := codeNum

					// \u0000\u0000 needs at least 11 characters after the first backslash.
					if idx+11 >= size {
						return token.Token{}, ErrInvalidToken("a high surrogate must be followed by a \\u low surrogate", token.Invalid(ctx.origin(), s.pos()))
					}

					if src[idx+6] != '\\' || src[idx+7] != 'u' {
						return token.Token{}, ErrInvalidToken("a high surrogate must be followed by a \\u low surrogate", token.Invalid(ctx.origin(), s.pos()))
					}

					low, isHex := hexDigitsToInt(src[idx+8 : idx+12])
					if !isHex {
						return token.Token{}, ErrInvalidToken("\\u takes four hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
					}
					if low < 0xDC00 || low > 0xDFFF {
						return token.Token{}, ErrInvalidToken("a high surrogate must be followed by a \\u low surrogate", token.Invalid(ctx.origin(), s.pos()))
					}
					codeNum = ((high - 0xD800) * 0x400) + (low - 0xDC00) + 0x10000
					progress += 6
				}
				escaped, isChar := escapedRune(codeNum)
				if !isChar {
					return token.Token{}, ErrInvalidToken(escapeNamesNoCharacter, token.Invalid(ctx.origin(), s.pos()))
				}
				value = utf8.AppendRune(value, escaped)
			case 'U':
				// \U00000000 needs at least 9 characters after the backslash.
				if idx+9 >= size {
					return token.Token{}, ErrInvalidToken("\\U takes eight hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
				}
				progress = 9
				codeNum, isHex := hexDigitsToInt(src[idx+2 : idx+10])
				if !isHex {
					return token.Token{}, ErrInvalidToken("\\U takes eight hexadecimal digits", token.Invalid(ctx.origin(), s.pos()))
				}
				escaped, isChar := escapedRune(codeNum)
				if !isChar {
					return token.Token{}, ErrInvalidToken(escapeNamesNoCharacter, token.Invalid(ctx.origin(), s.pos()))
				}
				value = utf8.AppendRune(value, escaped)
			case '\n':
				isFirstLineChar = true
				isNewLine = true
				ctx.addOriginBuf(nextChar)
				s.progressColumn(ctx, 1)
				s.progressLine(ctx)
				idx++
				continue
			case '\r':
				isFirstLineChar = true
				isNewLine = true
				ctx.addOriginBuf(nextChar)
				s.progressLine(ctx)
				progress = 1
				// Skip the \n of a CR LF.
				if idx+2 < size && src[idx+2] == '\n' {
					ctx.addOriginBuf('\n')
					progress = 2
				}
			case '\t':
				progress = 1
				ctx.addOriginBuf(nextChar)
				value = utf8.AppendRune(value, nextChar)
			default:
				s.progressColumn(ctx, 1)
				return token.Token{}, ErrInvalidToken(fmt.Sprintf("found unknown escape character %q", nextChar), token.Invalid(ctx.origin(), s.pos()))
			}
			// Record the marker and the digits of \xXX, \uXXXX and \UXXXXXXXX here.
			// Every other case records what it reads.
			// These three cannot: with a surrogate pair, the length is known only once the low half is read.
			if isCodePointEscape(nextChar) {
				for i := idx + 1; i <= idx+progress && i < size; i++ {
					ctx.addOriginBuf(rune(src[i]))
				}
			}
			idx += progress
			s.progressColumn(ctx, progress)
			continue
		case c == '\t':
			var (
				foundNotSpaceChar bool
				progress          int
			)
			for i := idx + 1; i < size; i++ {
				if src[i] == ' ' || src[i] == '\t' {
					progress++
					continue
				}
				if isNewLineChar(rune(src[i])) {
					break
				}
				foundNotSpaceChar = true

				break
			}
			if foundNotSpaceChar {
				// The tab is inside the text, so it is part of the value, which is still a slice of the source.
				// The loop has already moved the column over it.
				// Do not move it again: the cursor would be a byte ahead of idx,
				// and the scan after the closing quote would step over the line break without counting the line.
				if copied {
					value = utf8.AppendRune(value, c)
				}
			} else {
				// The tab and the whitespace after it are dropped, so the value differs from the source from here on.
				// Add that whitespace to the origin:
				// it is in the document, and the token's end is counted from the origin.
				// Without it the end would fall short, and a verbatim copy would cut the closing quote.
				keep(idx)
				for i := idx + 1; i <= idx+progress; i++ {
					ctx.addOriginBuf(rune(src[i]))
				}
				idx += progress
				s.progressColumn(ctx, progress)
			}
			continue
		case c != '"':
			if copied {
				value = utf8.AppendRune(value, c)
			}
			isFirstLineChar = false
			continue
		default:
			// This is the closing quote.
			s.progressColumn(ctx, 1)
			text := src[startIndex:idx]
			if copied {
				text = string(value)
				s.quoted = value[:0]
			}

			ctx.holdQuotedOnly(startIndex, idx)

			return token.MakeDoubleQuote(text, ctx.origin(), srcpos), nil
		}
	}
	s.progressColumn(ctx, 1)

	return token.Token{}, ErrInvalidToken("a double-quoted scalar is not closed by '\"'", token.Invalid(ctx.origin(), srcpos))
}

// isCodePointEscape reports whether marker starts an escape with the digits of a code point.
// Such an escape takes more of the source than the backslash and the marker.
func isCodePointEscape(marker rune) bool {
	return marker == 'x' || marker == 'u' || marker == 'U'
}

// hexToInt returns the value of a hexadecimal digit, and false if b is not one.
//
// Callers must check the second result.
// Subtracting '0' from any rune gives a number,
// so without the check an escape with invalid digits would decode to some other character and not return an error.
func hexToInt(b rune) (int, bool) {
	switch {
	case b >= '0' && b <= '9':
		return int(b) - '0', true
	case b >= 'a' && b <= 'f':
		return int(b) - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return int(b) - 'A' + 10, true
	default:
		return 0, false
	}
}

// hexDigitsToInt returns the value of b read as hexadecimal digits, and false if one of its bytes is not a digit.
func hexDigitsToInt(b string) (int, bool) {
	sum := 0
	for i := range len(b) {
		digit, isHex := hexToInt(rune(b[i]))
		if !isHex {
			return 0, false
		}
		sum += digit << (uint(len(b)-i-1) * 4)
	}

	return sum, true
}

// escapeNamesNoCharacter is the error message for a "\uXXXX" or "\UXXXXXXXX" whose code point is not a character.
const escapeNamesNoCharacter = "found an escaped code point that is not a character"

// escapedRune returns the character for the code point of an escape, and false if there is none.
//
// "\U" takes eight hexadecimal digits, up to 0xFFFFFFFF.
// That is past the largest code point, and past the int32 of a rune: "\UFFFFFFFF" converts to -1.
// utf8.AppendRune writes U+FFFD for any rune it cannot encode,
// so without this check the scalar would hold a replacement character the document never wrote, with no error.
//
// utf8.ValidRune also rejects D800 to DFFF: each is one half of a UTF-16 pair and is not a character alone.
// The caller combines a pair such as "\uD83D\uDE00" before it calls escapedRune.
//
// Test the range before converting to rune, because the conversion can wrap.
func escapedRune(codeNum int) (rune, bool) {
	if codeNum < 0 || codeNum > utf8.MaxRune {
		return 0, false
	}

	r := rune(codeNum)

	return r, utf8.ValidRune(r)
}
