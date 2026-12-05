// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package expand_test

import (
	"fmt"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// snippet:source
const src = `defaults: &defaults
  timeout: 30s   # per request
  retries: 3
regions: &regions [eu-west, us-east]

billing:
  <<: *defaults
  retries: 5
  regions: *regions
search:
  <<: *defaults
`

// endsnippet:source

// Example expands the aliases: each one becomes a copy of the node it names.
func Example() {
	// snippet:aliases
	file, err := parser.ParseBytes([]byte(src), parser.WithComments(), parser.WithMergeKeys())
	if err != nil {
		fmt.Println(err)

		return
	}
	for _, doc := range file.Docs {
		if err := ast.ExpandAliases(doc); err != nil {
			fmt.Println(err)

			return
		}
	}
	fmt.Print(file.String())
	// endsnippet:aliases

	// Output:
	// defaults:
	//   timeout: 30s # per request
	//   retries: 3
	// regions: [eu-west, us-east]
	//
	// billing:
	//   <<:
	//     timeout: 30s # per request
	//     retries: 3
	//   retries: 5
	//   regions: [eu-west, us-east]
	// search:
	//   <<:
	//     timeout: 30s # per request
	//     retries: 3
}

// Example_merges folds the merges: each "<<" entry becomes the entries it brings in.
func Example_merges() {
	// snippet:merges
	file, err := parser.ParseBytes([]byte(src), parser.WithComments(), parser.WithMergeKeys())
	if err != nil {
		fmt.Println(err)

		return
	}
	for _, doc := range file.Docs {
		if err := ast.ExpandAliases(doc); err != nil {
			fmt.Println(err)

			return
		}
		if err := ast.FoldMerges(doc); err != nil {
			fmt.Println(err)

			return
		}
	}
	fmt.Print(file.String())
	// endsnippet:merges

	// Output:
	// defaults:
	//   timeout: 30s # per request
	//   retries: 3
	// regions: [eu-west, us-east]
	//
	// billing:
	//   retries: 5
	//   regions: [eu-west, us-east]
	//   timeout: 30s
	// search:
	//   timeout: 30s
	//   retries: 3
}
