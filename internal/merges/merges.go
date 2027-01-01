// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package merges applies the "<<" keys of a mapping, in the same order for every reader.
//
// In the merge type, a mapping's own keys take precedence over the keys of a "<<",
// and an earlier source over a later one.
// A source may itself have a "<<", under the same rule.
// To get that result, read the mapping's own entries first,
// then each source depth first, and keep the first entry of each key.
//
// A reader that builds the merged content of each source,
// then copies it into the mapping above, copies an entry once for each link of the chain.
// [Fold] visits every source once for each "<<" that names it.
// [github.com/go-openapi/go-yaml/internal/limits.Merges] limits that count.
package merges

// Fold calls read on each source, then on the sources that read returns for it, depth first and in order.
//
// Read the mapping's own entries before calling Fold.
// read handles the entries written in its source:
// it keeps those whose key has no entry yet, and returns the sources of the "<<" keys it finds.
// It may also return the elements of a sequence as sources.
//
// Fold stops at the first error and returns it.
// It does not detect a source that merges itself.
func Fold[S any](sources []S, read func(S) ([]S, error)) error {
	for _, source := range sources {
		nested, err := read(source)
		if err != nil {
			return err
		}
		if len(nested) == 0 {
			continue
		}
		if err := Fold(nested, read); err != nil {
			return err
		}
	}

	return nil
}
