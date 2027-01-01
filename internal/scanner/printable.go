// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package scanner

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
	"unsafe"

	"github.com/go-openapi/go-yaml/internal/scanner/swar"
	"github.com/go-openapi/go-yaml/token"
)

// byteOrderMark is YAML 1.2's c-byte-order-mark.
//
// nb-char is c-printable without b-char and without this character, so no node may hold a byte order mark:
// it is valid only in a document prefix.
// Scanner.checkByteOrderMark rejects one anywhere else, and the scan steps over the valid ones,
// so the scanner reads a file whose editor wrote a mark.
//
// The scanner ignores what a mark indicates about the encoding.
//
// # YAML spec
//
// The spec lets a stream announce UTF-16 or UTF-32 with a BOM.
// This library only supports UTF-8: this is a deliberate departure from YAML 1.2.2.
//
// The mark of a UTF-16 stream is two bytes that form no character, so validateStream rejects it.
const byteOrderMark = '\ufeff'

// byteOrderMarkText holds the three bytes of the mark, for the prefix tests that step over several marks in a row.
const byteOrderMarkText = string(byteOrderMark)

// validateStream checks that a YAML stream may hold every character of text,
// and returns the offsets of the characters that are valid only in a quoted scalar.
//
// A stream holds only c-printable characters,
// which exclude the control characters below 0x20 other than tab, line feed and carriage return.
//
// A quoted scalar holds nb-json characters instead, which are all the characters from 0x20 up:
// they add DEL, the C1 controls, U+FFFE and U+FFFF.
// See [quotedOnly].
// validateStream cannot tell where the quoted scalars are, so it returns the offset of each such character,
// and the scan rejects those found outside a quoted scalar.
//
// validateStream also rejects a byte that is part of no character.
// It reads the string, where the rest of the scanner reads runes,
// because a conversion to runes replaces each such byte with U+FFFD and hides the error.
func validateStream(text string) ([]int, error) {
	var held []int
	for from := 0; ; {
		at := firstUnprintable(text[from:])
		if at < 0 {
			return held, nil
		}
		at += from

		r, width := utf8.DecodeRuneInString(text[at:])
		if !quotedOnly(r) {
			return nil, unprintableErr(text, at)
		}
		held = append(held, at)
		from = at + width
	}
}

// quotedOnly reports whether r is in nb-json and not in c-printable:
// DEL, the C1 controls except NEL, U+FFFE and U+FFFF.
//
// YAML 1.2.2 section 5.1:
// "To ensure JSON compatibility, YAML processors must allow all non-C0 characters inside quoted scalars."
// RFC 8259 allows these characters raw inside a JSON string, so a JSON document that holds one is also YAML.
func quotedOnly(r rune) bool {
	return r == 0x7F || r >= 0x80 && r <= 0x9F && r != 0x85 || r == 0xFFFE || r == 0xFFFF
}

// validateJSONText checks that text is valid in JSON:
// UTF-8, with no control character below 0x20 other than tab, line feed and carriage return.
// RFC 8259 allows no other control character raw, inside or outside a string.
func validateJSONText(text string) error {
	for i := 0; i < len(text); {
		c := text[i]
		if c < utf8.RuneSelf {
			if c < 0x20 && c != 0x09 && c != 0x0A && c != 0x0D {
				return ErrInvalidToken(fmt.Sprintf("found character %q that JSON text may not hold raw", rune(c)),
					token.Invalid(text[i:i+1], streamPosition(text, i)))
			}
			i++

			continue
		}

		r, width := utf8.DecodeRuneInString(text[i:])
		if r == utf8.RuneError && width <= 1 {
			return ErrInvalidToken("found a byte that is part of no character",
				token.Invalid(text[i:i+1], streamPosition(text, i)))
		}
		i += width
	}

	return nil
}

// firstUnprintable returns the offset of the first byte that is not part of a c-printable character, or -1.
//
// It reads eight bytes at a time while they are ASCII, which covers nearly all the bytes of nearly every document.
// One test on the word finds DEL, and any control character other than tab, line feed and carriage return.
// For a word with a byte over 0x7f, it steps through the run one character at a time,
// because above 0x7f c-printable is defined on characters and not on bytes.
// The word loop resumes after the run.
func firstUnprintable(text string) int {
	// The word loads need a []byte, as in Context.reset.
	// The slice is a view of the string's bytes: it copies nothing and allocates nothing.
	raw := unsafe.Slice(unsafe.StringData(text), len(text))

	i := 0
	for i+8 <= len(text) {
		w := binary.LittleEndian.Uint64(raw[i:])
		if w&swar.HighBits == 0 {
			if m := swar.ControlMask(w) &^ swar.AllowedControlMask(w); m != 0 {
				return i + swar.FirstByte(m)
			}
			i += 8

			continue
		}

		next, bad := readNonASCII(text, w, i)
		if bad >= 0 {
			return bad
		}
		i = next
	}

	return firstUnprintableTail(text, i)
}

// readNonASCII reads the word at i, which has a byte over 0x7f, and steps over the run of non-ASCII characters in it.
// It returns the offset of the next ASCII byte and -1,
// or the offset of the first invalid character as its second result.
//
// It reads the whole run and not one character.
// Otherwise, a document in a script of three bytes to the character would load and test a word for every character,
// and every test would fail the same way.
// It is a separate function to keep the word loop above small.
// The run is the cold path: twitter_status, the workload with the most non-Latin text, reaches it for one word in five.
func readNonASCII(text string, w uint64, i int) (int, int) {
	// Test the ASCII bytes before the first byte over 0x7f in the word, as usual.
	k := swar.FirstByte(w & swar.HighBits)
	if m := (swar.ControlMask(w) &^ swar.AllowedControlMask(w)) & (1<<(8*k) - 1); m != 0 {
		return 0, i + swar.FirstByte(m)
	}
	i += k

	for i < len(text) && text[i] >= utf8.RuneSelf {
		r, width := utf8.DecodeRuneInString(text[i:])
		if r == utf8.RuneError && width <= 1 {
			return 0, i
		}
		if !printable(r) {
			return 0, i
		}
		i += width
	}

	return i, -1
}

// firstUnprintableTail checks the last bytes of the source, fewer than eight, one character at a time.
func firstUnprintableTail(text string, i int) int {
	for i < len(text) {
		if c := text[i]; c < utf8.RuneSelf {
			if !printableASCII(c) {
				return i
			}
			i++

			continue
		}

		r, width := utf8.DecodeRuneInString(text[i:])
		if r == utf8.RuneError && width <= 1 {
			// This byte is not text.
			// The width of 1 distinguishes it from a U+FFFD the author wrote.
			return i
		}
		if !printable(r) {
			return i
		}
		i += width
	}

	return -1
}

// unprintableErr returns the error for the invalid character at offset i, which firstUnprintable found.
func unprintableErr(text string, i int) error {
	r, width := utf8.DecodeRuneInString(text[i:])
	if r == utf8.RuneError && width <= 1 {
		return ErrInvalidToken("found a byte that is part of no character",
			token.Invalid(text[i:i+1], streamPosition(text, i)))
	}

	return ErrInvalidToken(
		fmt.Sprintf("found character %q that a YAML stream may not hold", r),
		token.Invalid(string(r), streamPosition(text, i)),
	)
}

// printableASCII is [printable] for the bytes below utf8.RuneSelf:
// one range, and the three line and tab characters outside it.
func printableASCII(c byte) bool {
	return c >= 0x20 && c <= 0x7E || c == 0x09 || c == 0x0A || c == 0x0D
}

// streamPosition returns the position of byte i, for the error about an invalid character.
//
// Line, column and offset all count from 1, and offset counts characters and not bytes.
// A line ends at a line feed, a carriage return and line feed, or a carriage return alone, as in the scan:
// the error token is returned with the other tokens, and its position has to come after theirs.
func streamPosition(text string, i int) token.Position {
	line, column, offset := 1, 1, 1
	for j, r := range text[:i] {
		offset++
		if r == '\n' || r == '\r' && (j+1 == len(text) || text[j+1] != '\n') {
			line++
			column = 1

			continue
		}
		column++
	}

	return token.At(line, column, offset, 0)
}

// printable reports whether r is in YAML 1.2's c-printable.
//
//nolint:mnd // we have a lot of runes to check and making them constants won't really improve readability.
func printable(r rune) bool {
	switch {
	case r == 0x09 || r == 0x0A || r == 0x0D:
		return true
	case r >= 0x20 && r <= 0x7E:
		return true
	case r == 0x85:
		return true
	case r >= 0xA0 && r <= 0xD7FF:
		return true
	case r >= 0xE000 && r <= 0xFFFD:
		return true
	default:
		return r >= 0x10000 && r <= 0x10FFFF
	}
}
