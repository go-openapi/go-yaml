// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package codec_test

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// linkedMerges returns n mappings, each merging the one before it.
func linkedMerges(n int) string {
	var b strings.Builder
	b.WriteString("a0: &a0 {x: 1}\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "a%d: &a%d {<<: *a%d, k%d: 1}\n", i, i, i-1, i)
	}

	return b.String()
}

// nestedMerges returns a mapping of width entries under depth "<<" keys written in place, each value behind prefix.
func nestedMerges(prefix string, depth, width int) string {
	var b strings.Builder
	b.WriteString("a: " + strings.Repeat("{<<: "+prefix, depth) + "{")
	for i := range width {
		fmt.Fprintf(&b, "k%d: 1,", i)
	}
	b.WriteString(strings.Repeat("}", depth+1) + "\n")

	return b.String()
}

// allocatedBy returns the fewest bytes that run allocates over a few runs. A garbage collection between two runs
// empties the pools, and the next run allocates its parser again.
func allocatedBy(t *testing.T, run func() error) float64 {
	t.Helper()

	fewest := math.Inf(1)
	for range 5 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		require.NoError(t, run())
		runtime.ReadMemStats(&after)
		fewest = min(fewest, float64(after.TotalAlloc-before.TotalAlloc))
	}

	return fewest
}

// TestNestedMergesAreReadOnce checks that a source is not copied again at each level that merges it.
//
// It compares the bytes allocated for a document and for one twice as long, which unlike a time do not depend on the
// machine. A chain writes n mappings of up to n entries, so its cost is quadratic, a factor of 4: copying at each level
// makes it 8. A nest writes one mapping, so its cost is linear, a factor of 2: copying makes it 4.
func TestNestedMergesAreReadOnce(t *testing.T) { //nolint:paralleltest // it reads the allocations of the process
	for _, doc := range []struct {
		name string
		src  func(n int) string
		most float64
	}{
		{"a chain of aliases", linkedMerges, 5.5},
		{"in place", func(n int) string { return nestedMerges("", n, 2*n) }, 3},
		{"in place, tagged", func(n int) string { return nestedMerges("!!map ", n, 2*n) }, 3},
	} {
		for _, route := range limitsRoutes[map[string]map[string]int]() {
			if strings.Contains(route.name, "by the tree") && doc.name != "a chain of aliases" {
				// CommentToMap renders the path of each node, which is as long as the nest is deep.
				continue
			}
			t.Run(doc.name+"/"+route.name, func(t *testing.T) {
				small, large := doc.src(100), doc.src(200)
				ratio := allocatedBy(t, func() error { return route.run(large) }) /
					allocatedBy(t, func() error { return route.run(small) })
				assert.Lessf(t, ratio, doc.most, "expected the allocations to grow with the entries read")
			})
		}
	}
}
