// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package workloads holds the YAML documents used to measure the parser.
//
// Five are JSON documents rewritten as block-style YAML:
// four from the corpus commonly used to compare JSON parsers (canada_geometry,
// citm_catalog, golang_source, twitter_status), and one Azure OpenAPI specification.
// SOURCE.md gives the origin of each, and how to rewrite them.
//
// JSON is YAML, so the files would parse as they are,
// but they would exercise only flow collections and double-quoted scalars.
// These documents use the layout a person writes:
// block mappings and sequences, plain scalars, and quotes only where a scalar needs them.
//
// JSON has no comments, so those five have none.
// commented_swagger is azure_swagger with comments added, and the only workload that reaches the comment code:
// the scanner drops a comment
// when the mode does not ask for it, the grouping removes a line comment from the token stream,
// and the parse attaches it to a node.
// Measure ParseComments on commented_swagger.
// The other workloads have nothing to attach.
//
// citm_catalog_flow is citm_catalog written in flow style, from its top-level mapping down:
// 10,937 flow mappings and 10,451 flow sequences, with one entry a line where a collection does not fit in 80 columns.
// It is the only workload that exercises flow collections with several entries.
// The others hold only "[]", "{}" and flow collections of a single element.
package workloads

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

//go:embed testdata/*.yaml.gz
var corpus embed.FS

// stressCorpus holds the documents built to strain a parser, which do not resemble real ones.
// [All] leaves them out, because its geomean measures the cost of an ordinary document,
// and a mapping of fifty thousand keys would distort it.
//
//go:embed testdata/stress/*.yaml.gz
var stressCorpus embed.FS

// Workload is one document, with the name of the file it came from.
type Workload struct {
	Name string
	Data []byte
}

// All returns every workload except the stress documents, decompressed and sorted by name.
func All() ([]Workload, error) {
	return readDir(corpus, "testdata")
}

// readDir returns every gzipped document directly under dir, sorted by name.
func readDir(fsys embed.FS, dir string) ([]Workload, error) {
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	out := make([]Workload, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".yaml.gz") {
			continue
		}

		data, err := readGzipped(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("loading workload %s: %w", name, err)
		}

		out = append(out, Workload{
			Name: strings.TrimSuffix(name, ".yaml.gz"),
			Data: data,
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out, nil
}

// Stress returns every stress document, decompressed and sorted by name.
//
// Each one strains a case that is hard for a token store that reclaims memory behind the parse:
// a flow collection spanning many blocks, an anchor referred to a whole document later, anchors inside anchored nodes,
// a level wider than any a person writes, and runs of comments long enough to make skipping them expensive.
// SOURCE.md describes each document.
func Stress() ([]Workload, error) {
	return readDir(stressCorpus, "testdata/stress")
}

// ByName returns the workload called name.
// It does not find the stress documents.
func ByName(name string) (Workload, error) {
	data, err := read(path.Join("testdata", name+".yaml.gz"))
	if err != nil {
		return Workload{}, fmt.Errorf("loading workload %s: %w", name, err)
	}

	return Workload{Name: name, Data: data}, nil
}

func read(name string) ([]byte, error) {
	return readGzipped(corpus, name)
}

func readGzipped(fsys embed.FS, name string) ([]byte, error) {
	raw, err := fsys.ReadFile(name)
	if err != nil {
		return nil, err
	}

	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gz.Close() }()

	return io.ReadAll(gz)
}
