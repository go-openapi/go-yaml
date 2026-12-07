// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package blocklayout_test

import (
	"fmt"
	"os"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// snippet:source
const src = `name: billing
ports: [80, 443]          # public
env: {LOG: debug, TZ: UTC}
routes: [
  {path: /pay, auth: true},   # the checkout
  {path: /health},
  ]
tags: []
`

// endsnippet:source

// Example renders the flow collections in block style with LayoutBlock, and keeps their comments.
func Example() {
	// snippet:block
	file, err := parser.ParseBytes([]byte(src), parser.WithComments())
	if err != nil {
		fmt.Println(err)

		return
	}
	r := ast.NewRenderer(ast.WithLayout(ast.LayoutBlock))
	if err := r.RenderFile(os.Stdout, file); err != nil {
		fmt.Println(err)
	}
	// endsnippet:block

	// Output:
	// name: billing
	// ports: # public
	// - 80
	// - 443
	// env:
	//   LOG: debug
	//   TZ: UTC
	// routes:
	// - # the checkout
	//   path: /pay
	//   auth: true
	// - path: /health
	// tags: []
}
