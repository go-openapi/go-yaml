// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package sortkeys_test

import (
	"fmt"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// snippet:source
const src = `# Service settings

# The schema version
version: 2
name: billing     # shown in the dashboard
ports: {https: 443, http: 80}
limits:
  memory: 512Mi
  cpu: 500m

# Defaults
defaults: &d
  retries: 3
backup: *d
`

// endsnippet:source

// Example sorts the keys of each document with SortKeys and prints the file with its comments.
func Example() {
	// snippet:sort
	file, err := parser.ParseBytes([]byte(src), parser.WithComments())
	if err != nil {
		fmt.Println(err)

		return
	}
	for _, doc := range file.Docs {
		ast.SortKeys(doc)
	}
	fmt.Print(file.String())
	// endsnippet:sort

	// Output:
	// # Service settings
	//
	// backup: &d
	//   retries: 3
	//
	// # Defaults
	// defaults: *d
	// limits:
	//   cpu: 500m
	//   memory: 512Mi
	// name: billing # shown in the dashboard
	// ports: {http: 80, https: 443}
	// # The schema version
	// version: 2
}
