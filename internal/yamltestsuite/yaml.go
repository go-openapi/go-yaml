// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamltestsuite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
)

type TestSuite struct {
	Name    string
	InYAML  []byte
	InJSON  []any
	OutYAML []byte
	Error   bool

	// hasJSON records that an in.json file is present, even an empty one, which leaves InJSON empty.
	// An empty in.json is an expectation: the stream holds no document.
	// The empty-stream case relies on it.
	hasJSON bool
}

// HasExpectation reports whether the fixture states a result for its document.
//
// Nine of the vendored cases carry only in.yaml, with no in.json, no out.yaml and no error marker.
// Most are empty-key or explicit-key cases.
// A missing error marker does not mean that the document must be accepted, so do not score the library on these cases.
func (t *TestSuite) HasExpectation() bool {
	return t.Error || t.hasJSON || t.OutYAML != nil
}

// fixturesDir returns the directory of the vendored YAML Test Suite, testdata/internal/yamltestsuite in this module.
func fixturesDir() string {
	_, file, _, _ := runtime.Caller(0) //nolint:dogsled

	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "internal", "yamltestsuite")
}

// TestSuites reads the vendored YAML Test Suite.
func TestSuites() ([]*TestSuite, error) {
	return suitesIn(fixturesDir())
}

// suiteName returns the name of the suite that a fixture file belongs to:
// its directory relative to dir, with forward slashes on every OS, as in "trailing-whitespace-in-streams/02".
//
// Do not cut the path on "/": filepath.Walk returns Windows paths with "\\".
func suiteName(dir, path string) string {
	rel, err := filepath.Rel(dir, filepath.Dir(path))
	if err != nil {
		return filepath.ToSlash(path)
	}

	return filepath.ToSlash(rel)
}

// suitesIn reads the test suites under dir, one per directory holding an in.yaml.
func suitesIn(dir string) ([]*TestSuite, error) {
	testMap := make(map[string]*TestSuite)
	if err := filepath.Walk(dir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			// Walk passes a nil info with an error, so check the error first.
			return err
		}
		if info.IsDir() {
			return nil
		}
		name := suiteName(dir, path)
		if _, exists := testMap[name]; !exists {
			testMap[name] = &TestSuite{}
		}
		f, err := os.ReadFile(path) //nolint:gosec // walks the YAML test suite checked out with the repository
		if err != nil {
			return err
		}
		fileName := filepath.Base(path)
		switch fileName {
		case "in.yaml":
			testMap[name].InYAML = f
		case "in.json":
			dec := json.NewDecoder(bytes.NewReader(f))
			var inJSON []any
			for {
				var v any
				if err := dec.Decode(&v); err != nil {
					if err == io.EOF {
						break
					}
					return fmt.Errorf("failed to decode json: %s: %s: %w", name, string(f), err)
				}
				inJSON = append(inJSON, v)
			}
			testMap[name].InJSON = inJSON
			testMap[name].hasJSON = true
		case "out.yaml":
			testMap[name].OutYAML = f
		case "error":
			testMap[name].Error = true
		}
		testMap[name].Name = name
		return nil
	}); err != nil {
		return nil, err
	}

	tests := make([]*TestSuite, 0, len(testMap))
	for _, test := range testMap {
		if test.InYAML == nil {
			continue
		}
		tests = append(tests, test)
	}
	sort.Slice(tests, func(i, j int) bool {
		return tests[i].Name < tests[j].Name
	})
	return tests, nil
}
