// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// stressSources maps the name of each stress document to the function that builds it.
// Each one strains a case that is hard for a token store that reclaims memory behind the parse.
//
// The five workloads rewritten from JSON resemble real documents, and measure ordinary cost.
// Do not size a reclaiming store on them:
// none holds an anchor, a comment or a flow collection of more than one element,
// and their widest level has 1,789 entries against 293,142 tokens, so any store would look good.
var stressSources = map[string]func() string{
	"flow_wide":         flowWide,
	"flow_nested":       flowNested,
	"flow_long_scalars": flowLongScalars,
	"anchors_far":       anchorsFar,
	"anchors_many":      anchorsMany,
	"anchors_nested":    anchorsNested,
	"map_wide":          mapWide,
	"comments_dense":    commentsDense,
}

// stress writes the stress documents into dir.
func stress(dir string) error {
	for name, build := range stressSources {
		src := []byte(build())
		if err := writeGzip(filepath.Join(dir, name+".yaml.gz"), src); err != nil {
			return fmt.Errorf("writing %s: %w", name, err)
		}

		fmt.Fprintf(os.Stdout, "%-18s %8d bytes, %d lines\n", name, len(src), strings.Count(string(src), "\n"))
	}

	return nil
}

// flowWide builds one flow sequence and nothing else.
//
// The sequence has tens of thousands of tokens and closes on the last one,
// so a store that reclaims behind the parse can reclaim nothing until the document ends.
func flowWide() string {
	const members = 30000

	var b strings.Builder
	b.Grow(members * 10)
	b.WriteString("wide: [")

	for i := range members {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "v%06d", i)
	}
	b.WriteString("]\n")

	return b.String()
}

// flowNested builds flow collections nested deeper than in any handwritten document.
//
// Each open level holds a token that the parse needs until the level closes,
// so the number of live tokens grows with the depth and not with the width.
// This document also makes the descent's stack of token references grow the most.
func flowNested() string {
	const depth, entries = 120, 300

	opening, closing := strings.Repeat("[", depth), strings.Repeat("]", depth)

	var b strings.Builder
	for i := range entries {
		fmt.Fprintf(&b, "k%04d: %s%d%s\n", i, opening, i, closing)
	}

	return b.String()
}

// flowLongScalars builds a flow sequence of a few long scalars.
//
// A store sized in tokens does not see its cost:
// the document is 500 kB in a few thousand tokens, and each scalar points at a wide stretch of the source.
func flowLongScalars() string {
	const members, width = 1200, 380

	filler := strings.Repeat("long scalar text ", 1+width/17)[:width]

	var b strings.Builder
	b.WriteString("scalars: [")
	for i := range members {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%q", fmt.Sprintf("%04d %s", i, filler))
	}
	b.WriteString("]\n")

	return b.String()
}

// anchorsFar defines an anchor in the first entry and refers to it in the last.
//
// The store must keep the anchored tokens until the last alias that refers to them, which here is the whole document.
func anchorsFar() string {
	const entries = 8000

	var b strings.Builder
	b.WriteString("base: &base\n  name: shared\n  value: 1\n")
	for i := range entries {
		fmt.Fprintf(&b, "k%05d:\n  a: %d\n  b: text%05d\n", i, i, i)
	}
	b.WriteString("tail: *base\n")

	return b.String()
}

// anchorsMany spreads anchors evenly through a document, with an alias to each one just after it.
//
// Each anchor marks the block it falls in, so a store that keeps a whole block for one anchor keeps the whole document.
// Each alias comes right after its anchor, so nothing needs to be kept for long.
func anchorsMany() string {
	const anchors = 4000

	var b strings.Builder
	for i := range anchors {
		fmt.Fprintf(&b, "a%05d: &n%05d\n  v: %d\n  t: text%05d\n", i, i, i, i)
		fmt.Fprintf(&b, "r%05d: *n%05d\n", i, i)
	}

	return b.String()
}

// anchorsNested nests anchors three deep inside anchored subtrees,
// and refers to the inner ones from inside the outer subtree.
// An alias after the subtree refers to the outer one.
//
// A store cannot mark a block with a flag here, because the marks nest.
// It must count the open anchors: a block inside two of them must outlive both.
func anchorsNested() string {
	const groups = 800

	var b strings.Builder
	for i := range groups {
		fmt.Fprintf(&b, `g%04d: &o%04d
  i: &i%04d
    d: &d%04d [%d, %d]
    rd: *d%04d
  ri: *i%04d
r%04d: *o%04d
`, i, i, i, i, i, i+1, i, i, i, i)
	}

	return b.String()
}

// mapWide builds one mapping of fifty thousand keys.
//
// The parse gathers the entries of a level before it builds the node above them,
// so the widest level sets how many entries are live at once.
// No handwritten workload is this wide, but a generated document can be.
func mapWide() string {
	const keys = 50000

	var b strings.Builder
	const bytesPerKey = len("key000000: value000000\n")
	b.Grow(keys * bytesPerKey)
	for i := range keys {
		fmt.Fprintf(&b, "key%06d: value%06d\n", i, i)
	}

	return b.String()
}

// commentsDense builds long runs of comment lines between entries.
//
// The descent reads past comments to find the next token, without a limit:
// it reads a whole run of comments, and every one of them is live meanwhile.
func commentsDense() string {
	const blocks, lines = 60, 300

	var b strings.Builder
	for i := range blocks {
		fmt.Fprintf(&b, "k%04d: %d\n", i, i)
		for j := range lines {
			fmt.Fprintf(&b, "# a comment standing between two entries, number %d of block %d\n", j, i)
		}
	}
	b.WriteString("last: done\n")

	return b.String()
}
