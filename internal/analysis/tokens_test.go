// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package analysis

import (
	"testing"

	"github.com/go-openapi/go-yaml/internal/analysis/workloads"
)

// TestTokenDensity reports what one token costs.
//
// The counts turn the allocation profile into a per-token figure.
// A token.Token is 56 bytes in one object.
func TestTokenDensity(t *testing.T) {
	all, err := workloads.All()
	if err != nil {
		t.Fatal(err)
	}

	for _, w := range all {
		tokens := tokenize(t, string(w.Data))
		t.Logf("%-18s %8d bytes %8d tokens %5.1f bytes/token",
			w.Name, len(w.Data), len(tokens), float64(len(w.Data))/float64(len(tokens)))
	}
}
