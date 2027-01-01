// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlgen_test

import (
	"fmt"
	"os"
	"sort"
	"sync"
	"testing"

	"github.com/go-openapi/conformance-suites/yaml/yamlgen"
)

// tally counts how often each ledger entry was drawn, and how often it actually
// diverged.
//
// It reports rather than asserts, because how often a shape is drawn depends on
// how many cases the run was asked for: at the default hundred a rare shape is
// often not drawn at all, and an entry whose predicate is very slightly wider
// than its defect can be drawn once and not diverge. Failing on either would be
// a test that fails on Tuesdays.
//
// The ratchet lives in defects_test.go instead, where each entry has one pinned
// document that diverges deterministically. What the counts are good for is
// judging a predicate: drawn and diverged should be equal, and a gap between
// them means the entry is tolerating documents that are fine.
//
// # One thing they do assert
//
// Every tally feeds a package-wide total that TestMain checks after the run.
// An entry drawn many times and never diverging is either fixed or matching a family it is not in.
// Both cost the same: every document it matches is excused from the property and never compared,
// which can be over 1,000 documents a run.
// A predicate that matches any tagged null,
// for a defect that needs a resolving key on the line below, is such an entry.
type tally struct {
	mx     sync.Mutex
	drawn  map[string]int
	failed map[string]int
}

func newTally() *tally {
	return &tally{drawn: make(map[string]int), failed: make(map[string]int)}
}

func (c *tally) record(name string, diverged bool) {
	c.mx.Lock()
	defer c.mx.Unlock()

	c.drawn[name]++
	if diverged {
		c.failed[name]++
	}
}

func (c *tally) report(t *testing.T, p yamlgen.Property) {
	t.Helper()

	c.mx.Lock()
	defer c.mx.Unlock()

	entries := yamlgen.Entries(ledger, p)
	names := make([]string, 0, len(entries))
	for _, d := range entries {
		names = append(names, d.Name)
	}
	sort.Strings(names)

	for _, name := range names {
		drawn, failed := c.drawn[name], c.failed[name]
		if drawn == 0 {
			t.Logf("ledger %q: not drawn in this run", name)

			continue
		}

		t.Logf("ledger %q: drawn %d times, diverged %d", name, drawn, failed)
	}

	totals.add(c.drawn, c.failed)
}

// suspectAfter is how many draws an entry has to reach before never diverging
// counts against it.
//
// The number depends on the lowest rate at which a live entry diverges: 3 times in 805 draws, or 0.373%.
// At that rate, 329 draws show zero divergence about three runs in ten,
// so a threshold of 200 would fail a correct tree.
//
// 1,500 makes a false alarm rare: 0.99627^1500 is under half a percent.
//
// If the check fires intermittently, compare the entry's rate against 0.373% first.
// A threshold problem and a predicate that misses its defect give the same failure message.
//
// A high threshold catches a stale entry late, which costs nothing:
// the entry's own pin fails on a plain "go test", see [yamlgen.Divergence.Pin].
// This check catches the case the pin cannot:
// an entry whose defect is live and whose predicate is so wide that it never lands on it.
const suspectAfter = 1500

// totals accumulates every tally in the package, since each property test has
// its own and an entry claims several.
var totals = &tally{drawn: make(map[string]int), failed: make(map[string]int)}

func (c *tally) add(drawn, failed map[string]int) {
	c.mx.Lock()
	defer c.mx.Unlock()

	for name, n := range drawn {
		c.drawn[name] += n
	}

	for name, n := range failed {
		c.failed[name] += n
	}
}

// stale returns the entries drawn past [suspectAfter] that never diverged.
func (c *tally) stale() []string {
	c.mx.Lock()
	defer c.mx.Unlock()

	var out []string

	pins := map[string]string{}
	for _, d := range ledger {
		pins[d.Name] = d.Pin
	}

	for name, drawn := range c.drawn {
		if drawn >= suspectAfter && c.failed[name] == 0 {
			out = append(out, fmt.Sprintf("%q: drawn %d times across the properties and never diverged; run %s",
				name, drawn, pins[name]))
		}
	}

	sort.Strings(out)

	return out
}

// TestMain runs the package and then holds the ledger to its own counts.
func TestMain(m *testing.M) {
	code := m.Run()

	if suspect := totals.stale(); len(suspect) > 0 {
		fmt.Fprintln(os.Stderr, "\nledger entries whose predicate never lands on the defect:")
		for _, line := range suspect {
			fmt.Fprintln(os.Stderr, "  "+line)
		}
		fmt.Fprintln(os.Stderr,
			"Every document matched here was excused from its property and never compared, and none\n"+
				"of them diverged, so the predicate is matching a family the defect is not in and\n"+
				"wants narrowing. Run the pin named above first: it reproduces the entry with one\n"+
				"document, so if it fails the defect is fixed and the entry goes to fixed_test.go as\n"+
				"a TestFixed instead.")

		if code == 0 {
			code = 1
		}
	}

	os.Exit(code)
}
