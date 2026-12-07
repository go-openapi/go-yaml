// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package normalize_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/transform"
)

// snippet:source
const src = `%YAML 1.1
---
# Billing service
name: 'billing'      # shown in the dashboard
enabled: yes
replicas: 0x03
timeout: 1_500.50
started: 2001-12-14
mode: on
labels: !!map
  team: "payments"
  tier: !!str 1
  note: "a long label
    on two lines"
`

// endsnippet:source

// Example normalizes a YAML 1.1 file: it strips the comments, single-quotes the strings and writes each scalar in
// its canonical form.
func Example() {
	// snippet:normalize
	err := transform.Walk(os.Stdout, []byte(src), transform.Normalize(
		transform.StripComments(),
		transform.QuoteStyle(transform.SingleQuote),
		transform.CanonicalScalars(),
	))
	// endsnippet:normalize
	if err != nil {
		fmt.Println(err)
	}

	// Output:
	// %YAML 1.1
	// ---
	// name: 'billing'
	// enabled: true
	// replicas: 3
	// timeout: 1500.5
	// started: !!timestamp 2001-12-14
	// mode: true
	// labels:
	//   team: 'payments'
	//   tier: '1'
	//   note: >-
	//     a long label
	//     on two lines
}

// Example_readsAlike converts the source and the normalized document to JSON under each YAML version, and prints
// the keys whose reading depends on the version. The source reads two ways; the normalized document reads one way.
func Example_readsAlike() {
	var out bytes.Buffer
	if err := transform.Walk(&out, []byte(src), transform.Normalize(transform.CanonicalScalars())); err != nil {
		fmt.Println(err)

		return
	}

	// snippet:readback
	docs := []struct {
		name string
		yaml []byte
	}{{"source", []byte(src)}, {"normalized", out.Bytes()}}
	for _, doc := range docs {
		// The %YAML line would fix the version, so read the document without it.
		body, _ := bytes.CutPrefix(doc.yaml, []byte("%YAML 1.1\n"))
		for _, v := range []parser.YAMLVersion{parser.YAML11, parser.YAML12} {
			js, err := codec.ToJSON(body, parser.WithYAMLVersion(v))
			if err != nil {
				fmt.Println(err)

				continue
			}
			var got map[string]json.RawMessage
			if err := json.Unmarshal(js, &got); err != nil {
				fmt.Println(err)

				continue
			}
			fmt.Printf("%-10s %s: enabled=%s timeout=%s started=%s mode=%s\n",
				doc.name, v, got["enabled"], got["timeout"], got["started"], got["mode"])
		}
	}
	// endsnippet:readback

	// Output:
	// source     1.1: enabled=true timeout=1500.50 started="2001-12-14T00:00:00Z" mode=true
	// source     1.2: enabled="yes" timeout="1_500.50" started="2001-12-14" mode="on"
	// normalized 1.1: enabled=true timeout=1500.5 started="2001-12-14T00:00:00Z" mode=true
	// normalized 1.2: enabled=true timeout=1500.5 started="2001-12-14T00:00:00Z" mode=true
}
