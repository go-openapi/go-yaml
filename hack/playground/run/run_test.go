// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package run_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-openapi/go-yaml/hack/playground/run"
)

// recipeFiles lists the example files under docs/examples, without the
// tutorial.
func recipeFiles(t *testing.T, root string) []string {
	t.Helper()

	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "tutorial" {
			// The tutorial imports its own internal/answer package, which the
			// playground does not carry yet.
			return fs.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, "_test.go") {
			files = append(files, path)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 17 {
		t.Fatalf("found %d recipe files under %s, want at least 17", len(files), root)
	}

	return files
}

// generic names the recipes that call generic go-yaml API, which qexp does
// not export. They must fail to load, and name the missing symbol.
var generic = map[string]string{
	"decoding/selfdecode/example_test.go": "CustomUnmarshaler",
}

func TestEveryRecipeRuns(t *testing.T) {
	root := filepath.Join("..", "..", "..", "docs", "examples")
	files := recipeFiles(t, root)

	for _, path := range files {
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		t.Run(rel, func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			env := run.File("example_test.go", src)

			if symbol, ok := generic[rel]; ok {
				if env.Error == nil || !strings.Contains(env.Error.Message, symbol) {
					t.Fatalf("want a load error naming %s, got %+v", symbol, env.Error)
				}

				return
			}

			if env.Error != nil {
				t.Fatalf("load: %+v", env.Error)
			}
			if env.Mode != run.ModeExamples || len(env.Examples) == 0 {
				t.Fatalf("want examples, got mode %q with %d", env.Mode, len(env.Examples))
			}
			for _, ex := range env.Examples {
				if !ex.Passed {
					t.Errorf("%s: error %q\ngot:\n%s\nwant:\n%s", ex.Name, ex.Error, ex.Got, ex.Want)
				}
			}
		})
	}
}

func TestMainRunsAndKeepsItsOutput(t *testing.T) {
	src := `package main

import (
	"fmt"
	"strings"

	"github.com/go-openapi/go-yaml/codec"
)

type Upper string

func (u *Upper) UnmarshalText(b []byte) error { *u = Upper(strings.ToUpper(string(b))); return nil }

func main() {
	var v struct{ Name Upper; Ports []int }
	err := codec.Unmarshal([]byte("name: api\nports: [80, 443]\n"), &v)
	fmt.Println(v, err)
}
`
	env := run.File("main.go", []byte(src))
	if env.Error != nil {
		t.Fatalf("error: %+v", env.Error)
	}
	if env.Mode != run.ModeMain {
		t.Fatalf("mode %q, want %q", env.Mode, run.ModeMain)
	}
	if got, want := env.Stdout, "{API [80 443]} <nil>\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	if len(env.Timings) != 2 || env.Timings[0].Name != "load" || env.Timings[1].Name != "run" {
		t.Errorf("timings %+v, want load then run", env.Timings)
	}
	if env.Runtime == nil || env.Runtime.Sys == 0 {
		t.Errorf("runtime %+v, want the memory figures", env.Runtime)
	}
}

func TestATypeErrorKeepsItsPosition(t *testing.T) {
	src := "package main\n\nfunc main() {\n\tvar x int = \"no\"\n\t_ = x\n}\n"
	env := run.File("main.go", []byte(src))
	if env.Error == nil {
		t.Fatal("want a type error")
	}
	if env.Error.Line != 4 || env.Error.Col == 0 {
		t.Fatalf("position %d:%d, want line 4 with a column (%s)", env.Error.Line, env.Error.Col, env.Error.Message)
	}
}

func TestASyntaxErrorKeepsItsPosition(t *testing.T) {
	env := run.File("main.go", []byte("package main\n\nfunc main() {\n"))
	if env.Error == nil || env.Error.Line == 0 {
		t.Fatalf("want a positioned syntax error, got %+v", env.Error)
	}
}

func TestAFailingExampleKeepsGotAndWant(t *testing.T) {
	src := `package x_test

import "fmt"

func Example() {
	fmt.Println("got")
	// Output: want
}

func Example_noOutput() {
	fmt.Println("unchecked")
}
`
	env := run.File("example_test.go", []byte(src))
	if env.Error != nil || len(env.Examples) != 2 {
		t.Fatalf("error %+v, %d examples", env.Error, len(env.Examples))
	}
	failed := env.Examples[0]
	if failed.Passed || failed.Got != "got" || failed.Want != "want" {
		t.Fatalf("got %+v", failed)
	}
	unchecked := env.Examples[1]
	if !unchecked.Passed || unchecked.HasOutput || unchecked.Got != "unchecked" {
		t.Fatalf("got %+v", unchecked)
	}
}

func TestAPanicInMainIsAnError(t *testing.T) {
	src := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"before\")\n\tpanic(\"boom\")\n}\n"
	env := run.File("main.go", []byte(src))
	if env.Error == nil || !strings.Contains(env.Error.Message, "boom") {
		t.Fatalf("want an error naming the panic, got %+v", env.Error)
	}
	if env.Stdout != "before\n" {
		t.Fatalf("stdout %q, want the output before the panic", env.Stdout)
	}
}

func TestNothingToRunIsAnError(t *testing.T) {
	env := run.File("main.go", []byte("package lib\n\nfunc F() {}\n"))
	if env.Error == nil || env.Mode != "" {
		t.Fatalf("want an error and no mode, got %+v", env)
	}
}
