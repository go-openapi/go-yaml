// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package kyaml_test

import (
	"fmt"
	"os"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/parser"
)

// snippet:types
type Container struct {
	Name  string   `yaml:"name"`
	Image string   `yaml:"image"`
	Args  []string `yaml:"args"`
}

type Spec struct {
	Replicas   int         `yaml:"replicas"`
	Country    string      `yaml:"country"`
	Containers []Container `yaml:"containers"`
}

var spec = Spec{
	Replicas: 2,
	Country:  "NO", // YAML 1.1 reads the plain word as false
	Containers: []Container{
		{Name: "api", Image: "api:1.4", Args: []string{"--port", "8080"}},
	},
}

// endsnippet:types

// Example marshals the value as KYAML.
func Example() {
	// snippet:marshal
	out, err := codec.Marshal(spec, codec.KYAML())
	if err != nil {
		fmt.Println(err)

		return
	}
	fmt.Print(string(out))
	// endsnippet:marshal

	// Output:
	// ---
	// {
	//   replicas: 2,
	//   country: "NO",
	//   containers: [{
	//     name: "api",
	//     image: "api:1.4",
	//     args: [
	//       "--port",
	//       "8080",
	//     ],
	//   }],
	// }
}

// Example_compact marshals the value as KYAML on one line.
func Example_compact() {
	// snippet:compact
	out, err := codec.Marshal(spec, codec.KYAMLCompact())
	// endsnippet:compact
	if err != nil {
		fmt.Println(err)

		return
	}
	fmt.Print(string(out))

	// Output:
	// ---
	// {replicas: 2, country: "NO", containers: [{name: "api", image: "api:1.4", args: ["--port", "8080"]}]}
}

// snippet:source
const src = `# Deployment settings
replicas: 2
country: NO         # Norway
base: &base
  image: api:1.4
containers:
  - name: api
    <<: *base
    args: [--port, 8080]
`

// endsnippet:source

// Example_reformat reformats a parsed document as KYAML, keeping its comments.
func Example_reformat() {
	// snippet:reformat
	file, err := parser.ParseBytes([]byte(src), parser.WithComments(), parser.WithMergeKeys())
	if err != nil {
		fmt.Println(err)

		return
	}
	r := ast.NewRenderer(ast.WithLayout(ast.LayoutKYAML))
	if err := r.RenderFile(os.Stdout, file); err != nil {
		fmt.Println(err)
	}
	// endsnippet:reformat

	// Output:
	// ---
	// {
	//   # Deployment settings
	//   replicas: 2,
	//   country: "NO", # Norway
	//   base: {
	//     image: "api:1.4",
	//   },
	//   containers: [{
	//     name: "api",
	//     args: [
	//       "--port",
	//       8080,
	//     ],
	//     image: "api:1.4",
	//   }],
	// }
}
