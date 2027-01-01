// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package corpus generates the synthetic documents the benchmarks run on.
//
// It lives under internal, so nothing outside this module can import it.
// The packages share it so that their benchmark numbers can be compared.
//
// Each shape exposes one behavior, and is not meant to be realistic:
//
//   - FlatMap is wide and shallow. Super-linear parsing shows up as the number of siblings at one level grows,
//     and a depth guard does not bound it.
//   - NestedDoc has the shape of a real OpenAPI specification. The number of siblings at any one level stays low,
//     so it understates the effect of width, and both shapes are needed.
//   - Anchored and BlockScalars cover the two constructs that constrain streaming:
//     anchors must be kept until the document ends, and the scanner does its least regular work on block scalars.
package corpus

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// FlatMap builds a mapping of n sibling keys at one level.
func FlatMap(n int) string {
	var b strings.Builder
	const entryBytes = 24 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: value%06d\n", i, i)
	}

	return b.String()
}

// FlatSequence builds a sequence of n entries at one level, the counterpart of FlatMap.
func FlatSequence(n int) string {
	var b strings.Builder
	const entryBytes = 16 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "- value%06d\n", i)
	}

	return b.String()
}

// FlatFlowMap builds a flow mapping of n entries on one line, the flow counterpart of FlatMap.
func FlatFlowMap(n int) string {
	var b strings.Builder
	const entryBytes = 24 // the bytes one entry writes, rounded up
	b.Grow(n*entryBytes + 2)

	b.WriteByte('{')
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "key%06d: value%06d", i, i)
	}
	b.WriteString("}\n")

	return b.String()
}

// FlatFlowSequence builds a flow sequence of n entries on one line, the flow counterpart of FlatSequence.
func FlatFlowSequence(n int) string {
	var b strings.Builder
	const entryBytes = 13 // the bytes one entry writes, rounded up
	b.Grow(n*entryBytes + 2)

	b.WriteByte('[')
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "value%06d", i)
	}
	b.WriteString("]\n")

	return b.String()
}

// NestedDoc builds an OpenAPI-shaped document with n sibling paths, each holding a small nested mapping.
func NestedDoc(n int) string {
	var b strings.Builder
	const entryBytes = 160 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)
	b.WriteString("openapi: 3.0.0\ninfo:\n  title: Corpus\n  version: 1.0.0\npaths:\n")

	for i := range n {
		fmt.Fprintf(&b,
			"  /res%d:\n    get:\n      operationId: getRes%d\n"+
				"      summary: a reasonably long summary line for realism\n"+
				"      responses:\n        '200':\n          description: ok\n", i, i)
	}

	return b.String()
}

// Anchored builds a document that defines one anchor and refers to it n times.
// A streaming parser must keep the anchored content in memory.
func Anchored(n int) string {
	var b strings.Builder
	const entryBytes = 32 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)
	b.WriteString("defaults: &defaults\n  timeout: 30\n  retries: 3\n  verbose: true\nitems:\n")

	for i := range n {
		fmt.Fprintf(&b, "  - name: item%06d\n    <<: *defaults\n", i)
	}

	return b.String()
}

// BlockScalars builds a mapping of n literal block scalars of three lines each.
func BlockScalars(n int) string {
	var b strings.Builder
	const entryBytes = 96 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "text%06d: |\n  first line of block %d\n  second line, a little longer\n  third\n", i, i)
	}

	return b.String()
}

// Quoted builds a mapping of n double-quoted values with no escape.
//
// When the text between the quotes is the value, the scanner can return a window on the source.
// This shape measures the gain.
func Quoted(n int) string {
	var b strings.Builder
	const entryBytes = 40 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: \"a plain enough value %06d\"\n", i, i)
	}

	return b.String()
}

// Escaped builds a mapping of n double-quoted values with escapes, one of them naming a code point.
//
// scanDoubleQuote reads these one character at a time and builds the value in a buffer.
// Compare with Quoted to get the cost of escaping.
func Escaped(n int) string {
	var b strings.Builder
	const entryBytes = 56 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: \"a\\tvalue\\nwith \\\"escapes\\\" and \\u00e9 %06d\"\n", i, i)
	}

	return b.String()
}

// Commented builds a mapping of n entries,
// each with a comment line above it and a comment at the end of its line, like a handwritten configuration file.
func Commented(n int) string {
	var b strings.Builder
	const entryBytes = 72 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "# what key%06d is for\nkey%06d: value%06d # and why\n", i, i, i)
	}

	return b.String()
}

// Flow builds a mapping of n entries whose values are flow collections.
// The scanner counts brackets in them instead of reading the indentation.
func Flow(n int) string {
	var b strings.Builder
	const entryBytes = 56 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: {name: item%06d, tags: [a, b, c], on: true}\n", i, i)
	}

	return b.String()
}

// CRLF builds the FlatMap document with Windows line endings.
// The scanner reads each "\r\n" as one line break.
func CRLF(n int) string {
	return strings.ReplaceAll(FlatMap(n), "\n", "\r\n")
}

// EscapedDense builds a mapping of n double-quoted values made mostly of escapes:
// eight in a scalar of about forty characters.
//
// The scanner copies a scalar with one escape from the source up to the escape, and rewrites only the rest.
// It rewrites a scalar with many escapes almost entirely.
// The two costs differ, so both shapes are measured.
func EscapedDense(n int) string {
	var b strings.Builder
	const entryBytes = 64 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: \"a\\tb\\nc\\\"d\\\\e\\tf\\ng\\\"h %06d\"\n", i, i)
	}

	return b.String()
}

// EscapedSparse builds a mapping of n long double-quoted values with one escape each, near the end.
//
// The value stays a window on the source until the scanner reads the escape,
// so this shape shows whether the copy starts late enough.
func EscapedSparse(n int) string {
	var b strings.Builder
	const entryBytes = 96 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: \"a long enough run of plain text to be worth windowing\\t%06d\"\n", i, i)
	}

	return b.String()
}

// EscapedUnicode builds a mapping of n double-quoted values with the escapes that name a code point by its digits:
// \xXX, \uXXXX, \UXXXXXXXX and a UTF-16 surrogate pair.
//
// scanDoubleQuote reads furthest ahead for these escapes:
// it knows the length of a surrogate pair only once it has read the low half.
func EscapedUnicode(n int) string {
	var b strings.Builder
	const entryBytes = 72 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)

	for i := range n {
		fmt.Fprintf(&b, "key%06d: \"\\x41\\u00e9\\U0001F600\\uD83D\\uDE00 %06d\"\n", i, i)
	}

	return b.String()
}

// DeepIndent builds a document nested six levels deep,
// so that most lines open with a run of spaces long enough to skip in bulk.
//
// The other shapes are shallow, with indentation runs of one to three spaces, which real documents exceed.
// Over the analysis workloads the mean run is 2.4 to 10.8 spaces,
// and golang_source spends 52% of its bytes in runs of eight or more.
// Only this shape shows a scanner change that gains on long runs.
func DeepIndent(n int) string {
	var b strings.Builder
	const entryBytes = 128 // the bytes one entry writes, rounded up
	b.Grow(n * entryBytes)
	b.WriteString("root:\n  level1:\n    level2:\n      level3:\n        level4:\n          entries:\n")

	for i := range n {
		fmt.Fprintf(&b,
			"            - name: item%06d\n              kind: example\n"+
				"              spec:\n                value: %06d\n                enabled: true\n", i, i)
	}

	return b.String()
}

// Shapes lists the document shapes to measure separately.
// The order is fixed, so that benchmark outputs line up from run to run.
var Shapes = []struct {
	Name     string
	Generate func(int) string
}{
	{"flat", FlatMap},
	{"nested", NestedDoc},
	{"deepindent", DeepIndent},
	{"anchored", Anchored},
	{"blockscalars", BlockScalars},
}

// Sizes lists the document sizes, small enough for a full benchmark set to run in seconds.
// This set detects a change.
// The analysis module may run slowly, and charts the super-linear behavior of wide mappings.
var Sizes = []int{100, 1000}

// ScanShapes lists the shapes that each exercise one part of the scanner.
// They are separate from Shapes, so that results measured on Shapes stay comparable over time.
//
// Shapes measures the cost of a document, and ScanShapes the cost of a construct.
// Compare Escaped with Quoted for an escape, Commented for a comment, Flow for counting brackets instead of columns,
// and CRLF for a two-byte line break.
var ScanShapes = []struct {
	Name     string
	Generate func(int) string
}{
	{"quoted", Quoted},
	{"escaped", Escaped},
	{"escaped-dense", EscapedDense},
	{"escaped-sparse", EscapedSparse},
	{"escaped-unicode", EscapedUnicode},
	{"commented", Commented},
	{"flow", Flow},
	{"crlf", CRLF},
}

// ForEachDocument runs fn on every shape in Shapes at every size.
// It names each sub-benchmark, and reports its throughput and allocations.
func ForEachDocument(b *testing.B, fn func(*testing.B, []byte)) {
	b.Helper()
	forEach(b, Shapes, fn)
}

// ForEachScanDocument runs fn on both Shapes and ScanShapes.
// The scanner's benchmarks use it: Shapes for continuity, and ScanShapes to tell one change from another.
func ForEachScanDocument(b *testing.B, fn func(*testing.B, []byte)) {
	b.Helper()
	forEach(b, Shapes, fn)
	forEach(b, ScanShapes, fn)
}

func forEach(b *testing.B, shapes []struct {
	Name     string
	Generate func(int) string
}, fn func(*testing.B, []byte),
) {
	b.Helper()

	for _, shape := range shapes {
		for _, size := range Sizes {
			src := []byte(shape.Generate(size))

			b.Run(shape.Name+"-"+strconv.Itoa(size), func(b *testing.B) {
				b.SetBytes(int64(len(src)))
				b.ReportAllocs()
				fn(b, src)
			})
		}
	}
}
