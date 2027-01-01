// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Command gen rewrites JSON benchmark documents as block-style YAML, and stores them with the other workloads.
//
// It produced ../testdata.
// See ../SOURCE.md for the origin of the JSON and for the two adjustments below:
//
//	go run ./gen -json ../../../../../core/json/testdata/workloads -out ../testdata
//
// Without -json, it does not rewrite the JSON documents and needs no checkout of go-openapi/core.
// It rebuilds commented_swagger and citm_catalog_flow from the stored azure_swagger and citm_catalog,
// and the stress documents:
//
//	go run ./gen -out testdata
//
// The output is the same on every machine:
// gzip level 9, no modification time, and the operating system byte set to 255.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	v3 "go.yaml.in/yaml/v3"

	"github.com/go-openapi/go-yaml"
	"github.com/go-openapi/go-yaml/codec"
)

// sources maps each JSON document to rewrite to its subdirectory.
var sources = map[string]string{
	"canada_geometry": "standard",
	"citm_catalog":    "standard",
	"golang_source":   "standard",
	"twitter_status":  "standard",
	"azure_swagger":   "additional",
}

func main() {
	jsonDir := flag.String("json", "", "the workloads directory of a go-openapi/core checkout; leave it out to rebuild only "+
		commentedName+" and "+flowName)
	outDir := flag.String("out", "testdata", "where to write the .yaml.gz files")
	flag.Parse()

	if *jsonDir != "" {
		for name, sub := range sources {
			if err := rewrite(filepath.Join(*jsonDir, sub, name+".json.gz"), filepath.Join(*outDir, name+".yaml.gz")); err != nil {
				fmt.Fprintf(os.Stderr, "gen: %s: %v\n", name, err)
				os.Exit(1)
			}
		}
	}

	// The commented and flow-style workloads are made from stored ones, so rebuild them in every case.
	if err := annotate(*outDir); err != nil {
		fmt.Fprintf(os.Stderr, "gen: %s: %v\n", commentedName, err)
		os.Exit(1)
	}

	if err := rewriteFlow(*outDir); err != nil {
		fmt.Fprintf(os.Stderr, "gen: %s: %v\n", flowName, err)
		os.Exit(1)
	}

	if err := stress(filepath.Join(*outDir, "stress")); err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		os.Exit(1)
	}
}

// rewrite reads the gzipped JSON document from, and writes it to the file to as gzipped YAML.
func rewrite(from, to string) error {
	raw, err := readGzip(from)
	if err != nil {
		return err
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	value, err := ordered(dec)
	if err != nil {
		return fmt.Errorf("decoding: %w", err)
	}

	out, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Errorf("writing YAML: %w", err)
	}

	fmt.Fprintf(os.Stdout, "%-18s %8d bytes of JSON -> %8d of YAML\n", filepath.Base(from), len(raw), len(out))

	return writeGzip(to, out)
}

// ordered decodes a JSON document with codec.MapSlice for the objects, which keeps the order of their keys.
// yaml.Marshal sorts the keys of a map, and the documents would no longer resemble their source.
func ordered(dec *json.Decoder) (any, error) {
	tk, err := dec.Token()
	if err != nil {
		return nil, err
	}

	switch t := tk.(type) {
	case json.Delim:
		switch t {
		case '{':
			var items codec.MapSlice
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return nil, err
				}
				value, err := ordered(dec)
				if err != nil {
					return nil, err
				}
				name, ok := key.(string)
				if !ok {
					return nil, fmt.Errorf("an object key decoded as %T", key)
				}
				if err := items.Set(name, value); err != nil {
					return nil, err
				}
			}
			_, err := dec.Token() // the closing brace

			return items, err
		case '[':
			list := []any{}
			for dec.More() {
				value, err := ordered(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, value)
			}
			_, err := dec.Token() // the closing bracket

			return list, err
		}

		return nil, fmt.Errorf("unexpected %v", t)
	case json.Number:
		return rawNumber(t), nil
	case string:
		// YAML normalizes line breaks inside a scalar, so a string holding CRLF does not survive a round trip.
		// Normalize them here, so that each document reads back as itself.
		return yamlString(strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n")), nil
	default:
		return t, nil
	}
}

// rawNumber is a JSON number written as a plain scalar with the digits of the source, not those of a float64.
type rawNumber string

//nolint:unparam // the error result is the BytesMarshaler signature
func (n rawNumber) MarshalYAML() ([]byte, error) { return []byte(n), nil }

// yamlString returns s, or s in double quotes
// when the plain scalar that yaml.Marshal writes reads back as another value.
//
// This happens for "088253", which reads as the integer 88253 when written plain.
func yamlString(s string) any {
	out, err := yaml.Marshal(s)
	if err != nil {
		return quoted(s)
	}

	// Read back with go.yaml.in/yaml/v3 and not with this library,
	// because the scalar must be a string for every reader, and the two resolvers disagree about "088253".
	var back any
	if err := v3.Unmarshal(out, &back); err != nil {
		return quoted(s)
	}
	if got, ok := back.(string); ok && got == s {
		return s
	}

	return quoted(s)
}

// quoted is a string that marshals as a YAML double-quoted scalar.
type quoted string

//nolint:unparam // the error result is the BytesMarshaler signature
func (q quoted) MarshalYAML() ([]byte, error) {
	var b strings.Builder

	b.WriteByte('"')
	for _, r := range string(q) {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < ' ':
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')

	return []byte(b.String()), nil
}

func readGzip(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer func() { _ = gz.Close() }()

	return io.ReadAll(gz)
}

// writeGzip writes data to name, compressed.
// It sets no modification time and no operating system, so the file does not depend on the machine that wrote it.
func writeGzip(name string, data []byte) error {
	var buf bytes.Buffer

	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return err
	}
	gz.ModTime = time.Time{}
	gz.OS = 255

	if _, err := gz.Write(data); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}

	const outputPerm = 0o600

	return os.WriteFile(name, buf.Bytes(), outputPerm)
}
