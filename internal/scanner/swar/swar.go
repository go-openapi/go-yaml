// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package swar scans eight bytes of a document at a time, in one register.
//
// Each mask function reads one little-endian word and returns a mask with one lane per byte:
// the high bit of a lane is set where that byte matches, and clear elsewhere.
// The caller writes its own loop, tests the mask against zero,
// and calls [FirstByte] to find the first byte that matched.
//
// This package holds only the per-word arithmetic, and no loop.
// A helper that holds the loop is too large to inline:
// go-openapi/core's JSON lexer measured cost 98 against the budget of 80, and lost the speed it was written for.
// Every function here is small enough to inline, which TestInlinable checks.
//
//nolint:mnd // mnd is not really fit to analyze a low-level swag utility.
package swar

import "math/bits"

const (
	lo   = ^uint64(0) / 255 // 0x0101010101010101, the low bit of every lane
	high = lo * 0x80        // 0x8080808080808080, the high bit of every lane
)

// HighBits is the high bit of every lane.
//
// Use it to check that a run of bytes is all ASCII: OR its words into acc and test acc&HighBits == 0.
// Each byte is then one character,
// so a count of bytes is a count of characters and a column can advance by the length of the run.
// A bulk skip needs this check.
const HighBits = high

// FirstByte returns the index, 0 to 7, of the lowest-addressed lane set in mask.
// mask must be non-zero and have only lane high bits set, as the mask functions return.
func FirstByte(mask uint64) int { return bits.TrailingZeros64(mask) >> 3 }

// Broadcast copies b into all eight lanes.
func Broadcast(b byte) uint64 { return lo * uint64(b) }

// LanesZero flags exactly the lanes of x that are zero.
//
// ControlMask and AllowedControlMask are built from it.
// A lane is zero if and only if its high bit is clear in both x and the sum,
// and the add cannot carry from one lane to the next.
//
// The form "(x - lo) &^ x & high" is cheaper, but it can flag a lane because a lower lane borrowed.
// That is harmless when the caller takes only [FirstByte].
// It is wrong when the caller tests the mask for emptiness, or uses it to clear lanes of another mask.
func LanesZero(x uint64) uint64 { return ^(((x &^ high) + ^high) | x) & high }

// ControlMask flags the lanes that hold a control character: a byte under 0x20, or DEL.
//
// Every lane of w must hold a byte under 0x80, which a caller establishes with w&[HighBits] == 0.
//
// A byte under 0x80 is then under 0x20 exactly when its top three bits are clear.
// That takes one AND and one [LanesZero], which is less than the range compare of a general "less than".
//
// YAML 1.2's c-printable allows three of these characters: see [AllowedControlMask].
// To find the bytes a stream may not hold, write:
//
//	ControlMask(w) &^ AllowedControlMask(w)
//
// The two are separate functions because together they cost 93 against the inline budget of 80.
// A mask function that does not inline adds a call to the caller's loop.
func ControlMask(w uint64) uint64 {
	return LanesZero(w&(lo*0xE0)) | LanesZero(w^(lo*0x7F))
}

// AllowedControlMask flags the lanes that hold a control character allowed by YAML 1.2's c-printable:
// tab, line feed or carriage return.
//
// See [ControlMask].
func AllowedControlMask(w uint64) uint64 {
	m := LanesZero(w ^ (lo * 0x09))
	m |= LanesZero(w ^ (lo * 0x0A))

	return m | LanesZero(w^(lo*0x0D))
}

// SpaceMask flags the lanes that do not hold a space, so a run of spaces ends at the first lane it sets.
//
// Use it to step over the indentation of a line, which is only spaces because YAML rejects a tab there.
// Over the analysis workloads the mean run is 2.4 to 10.8 spaces,
// and golang_source holds 52% of its bytes in runs of eight or more.
func SpaceMask(w uint64) uint64 {
	// This is the saturating form, and not (q-lo)&^q, which borrows across lanes:
	// a lane that matches leaves 0xff behind it and the borrow goes into the lanes above.
	// That form is enough when the caller reads only the lowest flagged lane with [FirstByte],
	// because a borrow can only flag a higher one.
	//
	// This mask flags the bytes that do not match, so the borrow would change the lanes the caller reads.
	// The first non-space of "  !!null" would be at byte 4 instead of 2,
	// and two spaces of indentation would hide the "!!".
	//
	// Clearing the high bit of every lane before the add keeps the carry inside its lane:
	// 0x7f + 0x7f is 0xfe and does not reach the next.
	x := w ^ (lo * 0x20)
	y := ((x & ^high) + ^high) | x

	return y & high
}

// atLeast flags the lanes that hold a byte of n or more.
//
// Every lane of w must hold a byte under 0x80, and n must be under 0x80 too.
// The result is then exact.
// Setting every high bit puts each lane at 0x80+c,
// and 0x80+c-n never goes below 1, so it cannot borrow from the next lane.
// The high bit then stays set exactly where c >= n.
//
// The cheaper form "(q-lo)&^q" borrows across lanes, which is only safe when [FirstByte] reads the lowest flagged lane.
// The callers combine this mask with others before reading it, so it has to be exact.
func atLeast(w uint64, n byte) uint64 { return ((w | high) - Broadcast(n)) & high }

// LetterMask flags the lanes that hold an ASCII letter, upper or lower case.
//
// Every lane of w must hold a byte under 0x80, which a caller establishes with w&[HighBits] == 0.
//
// The scanner steps over letters and digits in bulk inside a plain scalar.
// None of them is among the 25 characters the scan has a case for,
// so its character loop would only append each byte of such a run.
// Over the workload corpus that covers 37% to 64% of the document, in runs that average 5.1 to 8.1 bytes.
// That is about one word each, so this function has to inline.
// To find the bytes that end such a run, write:
//
//	^(LetterMask(w) | DigitMask(w)) & HighBits
//
// LetterMask and DigitMask are separate for the same reason as [ControlMask] and [AllowedControlMask]:
// together they cost 98 against the budget of 80.
//
// Setting the bit 0x20 maps A-Z onto a-z, and maps no other byte into that range:
// only 0x41-0x5A and 0x61-0x7A give a byte in 0x61-0x7A, since 0x40 becomes 0x60 and 0x5B becomes 0x7B.
func LetterMask(w uint64) uint64 {
	folded := w | (lo * 0x20)

	return atLeast(folded, 'a') &^ atLeast(folded, 'z'+1)
}

// DigitMask flags the lanes that hold an ASCII digit.
//
// Every lane of w must hold a byte under 0x80, which a caller establishes with w&[HighBits] == 0.
func DigitMask(w uint64) uint64 {
	return atLeast(w, '0') &^ atLeast(w, '9'+1)
}
