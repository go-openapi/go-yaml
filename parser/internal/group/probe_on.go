// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build yamlprobe

package group

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/go-openapi/go-yaml/internal/probe"
)

// deadSeq and deadGroup mark a cell the grouper has released.
//
// The stamp goes in an existing field of the cell.
// A separate set of released cells needs a map lookup on every accessor, under the lock the parallel gates need,
// and that takes the workloads past ten minutes.
//
// The stamp leaves raw and Group as they were.
// Clearing the cell would make the descent fail on a nil group further down without reporting the read,
// and one pass would then find one violation instead of all of them.
//
// The scanner never gives a token a negative sequence, and no group is built with the type 0xFF.
const (
	deadSeq   int            = -0x0BAD
	deadGroup TokenGroupType = 0xFF
)

// readerOf lists the parser frames that led to a read of a released cell.
// The probe describes only the first few failures of an invariant, so readerOf runs a handful of times.
func readerOf() string {
	var pcs [12]uintptr
	n := runtime.Callers(4, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])

	var b strings.Builder
	for {
		f, more := frames.Next()
		if strings.Contains(f.Function, "go-yaml/parser.") && !strings.Contains(f.Function, "checkLive") {
			fmt.Fprintf(&b, "        %s:%d\n", f.Function, f.Line)
		}
		if !more {
			break
		}
	}

	return b.String()
}

func poisonLeaves(cells []TapeToken) {
	probe.Count("grouper.leaf.released", int64(len(cells)))
	for i := range cells {
		cells[i].seq = deadSeq
	}
}

func poisonGroups(cells []TokenGroup) {
	probe.Count("grouper.group.released", int64(len(cells)))
	for i := range cells {
		cells[i].Type = deadGroup
	}
}

// reviveLeaf and reviveGroup do nothing: Take zeroes the cell it returns, so a cell in use again carries no stamp.
func reviveLeaf(_ *TapeToken) {}

func reviveGroup(_ *TokenGroup) {}

// checkLive reports a read of t after the grouper released its cell.
// at names the accessor that read it, for the report.
func (t *TapeToken) checkLive(at string) {
	if t == nil || t.seq != deadSeq {
		return
	}
	probe.Check("grouper.leaf.live", false, func() string {
		return fmt.Sprintf("%s read a leaf the grouper had taken back, from\n%s", at, readerOf())
	})
}

func (g *TokenGroup) checkLive(at string) {
	if g == nil || g.Type != deadGroup {
		return
	}
	probe.Check("grouper.group.live", false, func() string {
		var keyed int
		if g.a != nil {
			keyed = g.a.seq
		}

		return fmt.Sprintf("%s read a group of %d keyed at %d, from\n%s", at, g.n, keyed, readerOf())
	})
}
