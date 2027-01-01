// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package fuzzseeds provides the seed corpus that the fuzz targets share.
//
// It lives under internal because it is test support.
// It reads the vendored YAML Test Suite, and a copy of the corpus that the conformance module generates.
//
// A fuzzer that starts from an empty corpus spends its budget rediscovering that YAML has anchors.
// Starting from the test suite and the corpus, it spends the budget on new combinations.
package fuzzseeds

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	yamltestsuite "github.com/go-openapi/go-yaml/internal/yamltestsuite"
)

// All returns every seed document once, in a fixed order:
// the whole YAML Test Suite, valid and invalid alike,
// then the inputs reduced from issue reports, then the generated YAML corpus when it is present.
func All() ([]string, error) {
	tests, err := yamltestsuite.TestSuites()
	if err != nil {
		return nil, fmt.Errorf("loading the YAML Test Suite: %w", err)
	}
	if len(tests) == 0 {
		return nil, errors.New("the vendored YAML Test Suite is empty")
	}

	corpus, err := corpusSeeds()
	if err != nil {
		return nil, err
	}

	seeds := make([]string, 0, len(tests)+len(reducedReports)+len(corpus))
	for _, test := range tests {
		seeds = append(seeds, string(test.InYAML))
	}
	seeds = append(seeds, reducedReports...)
	seeds = append(seeds, corpus...)

	// The corpus repeats some documents of the suite, so the sources overlap.
	// Seeding a document twice costs a parse on every go test run and finds nothing new.
	return unique(seeds), nil
}

// unique returns seeds without the repeats, keeping the first occurrence so that the order stays fixed.
// It reuses the array of seeds.
func unique(seeds []string) []string {
	seen := make(map[string]struct{}, len(seeds))
	kept := seeds[:0]

	for _, seed := range seeds {
		if _, dup := seen[seed]; dup {
			continue
		}
		seen[seed] = struct{}{}
		kept = append(kept, seed)
	}

	return kept
}

// reducedReports lists inputs reduced from issue reports, and suite cases that this library reads differently.
// A fuzzing run then starts from the shapes known to be difficult.
//
// Add an input whenever a report is reduced to a minimal one, even if the defect is fixed:
// the seed then guards against its return.
var reducedReports = []string{
	"key:\n}",                           // goccy/go-yaml#890, reported as a SIGSEGV
	"foo: {a: 1,\n  # comment\n  b: 2}", // goccy/go-yaml#903, comments in flow maps
	"foo: 1\n\t\nbar: 2",                // yaml-test-suite DK95/4, a tab-only line
	"{foo\n: bar}",                      // yaml-test-suite 4MUZ/2, a flow key on its own line
	"k: {\n k\n :\n v\n }\n",            // yaml-test-suite VJP3/1, the general form of the same
	"---\n[ a, b, c, ]#invalid\n",       // yaml-test-suite 9JBA, a comment with no leading space
	"- !!str, xxx\n",                    // yaml-test-suite U99R, a comma inside a tag
	"[-]\n",                             // yaml-test-suite YJV2, a plain dash in flow context

	// Shapes that reach the error paths of the scanner, its least exercised part.
	"a: 'b",     // unterminated single quote
	`a: "b`,     // unterminated double quote
	`a: "\q"`,   // unrecognized escape
	`"\uZZZZ"`,  // malformed unicode escape
	"a: |z\n b", // invalid block scalar indicator
	"a: !!<>",   // malformed tag
	"a: @b",     // reserved indicator
	"a: `b",     // reserved indicator

	// Degenerate inputs.
	"\t",
	"\xef\xbb\xbf{}", // a leading UTF-8 BOM, which is not stripped today
	"---\n",
	"...\n",
	"",
}

// corpusPath is the path of a copy of the generated YAML corpus,
// which github.com/go-openapi/conformance-suites/yaml/corpus embeds.
//
// Importing that module would add a requirement for every user of this one, so corpusSeeds reads the copy by path.
// internal/testintegration does require the module, and its TestTheCorpusCopyIsTheEmbeddedOne checks the two are equal.
//
// internal/testintegration has its own go.mod, so a published copy of this module does not contain the file.
// All then returns the other seeds without an error.
const corpusPath = "../testintegration/yamlcorpus/testdata/yaml-compact.jsonl.gz"

// corpusCase holds the one field of a suite.Case that a seed needs.
//
// It is declared here and not imported, for the same reason as corpusPath.
// The artifact's first line is a header object with no "src", which decodes to the zero value and is skipped.
type corpusCase struct {
	Src []byte `json:"src"`
}

// corpusSeeds returns the documents of the stored YAML corpus, or nil when the file is absent.
//
// The corpus holds 28,385 documents, and reaches all 605 reachable buckets of the grammar.
// The YAML Test Suite reaches 561.
// About two thirds of the documents are well-formed, and the others are broken on purpose,
// so a fuzzer starts from shapes a parser must accept and shapes it must reject.
func corpusSeeds() ([]string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return nil, errors.New("cannot locate the fuzzseeds package")
	}

	f, err := os.Open(filepath.Join(filepath.Dir(file), corpusPath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening the YAML corpus: %w", err)
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("reading the YAML corpus: %w", err)
	}
	defer func() { _ = gz.Close() }()

	var seeds []string
	lines := bufio.NewScanner(gz)
	const initialLineBuffer = 64 * 1024
	lines.Buffer(make([]byte, 0, initialLineBuffer), maxCorpusLine)

	for lines.Scan() {
		var c corpusCase
		if err := json.Unmarshal(lines.Bytes(), &c); err != nil {
			return nil, fmt.Errorf("decoding a case of the YAML corpus: %w", err)
		}
		if len(c.Src) > 0 {
			seeds = append(seeds, string(c.Src))
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("reading the YAML corpus: %w", err)
	}

	return seeds, nil
}

// maxCorpusLine is the longest line of the artifact that corpusSeeds reads.
// Each line holds a small document in base64, and the longest in the stored corpus is well under this.
const maxCorpusLine = 1 << 20
