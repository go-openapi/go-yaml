// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package run interprets one playground Go file with ixgo, against the
// go-yaml packages compiled into the host.
//
// A file with Example functions runs each one and checks it against its
// "// Output:" comment, as go test does. A file without any runs main.
package run

import (
	"errors"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/scanner"
	"go/token"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/goplus/ixgo"
	"golang.org/x/tools/go/ssa"

	// go-yaml's packages, exported by qexp.
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/ast"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/codec"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/errors"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/expressions"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/parser"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/token"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/transform"
	_ "github.com/go-openapi/go-yaml/hack/playground/exports/github.com/go-openapi/go-yaml/transform/colorize"

	// The standard-library packages a snippet may import.
	_ "github.com/go-openapi/go-yaml/hack/playground/stdlib"
)

// Mode names how a file was run.
const (
	ModeExamples = "examples"
	ModeMain     = "main"
)

// Envelope is the result of one run, written as JSON on the host's stdout.
type Envelope struct {
	// Mode is ModeExamples or ModeMain. It is empty when the file did not
	// parse.
	Mode string `json:"mode,omitempty"`

	// Stdout holds what main printed. Examples keep their own output.
	Stdout string `json:"stdout,omitempty"`

	// Error is the first problem that stopped the file: a syntax or type
	// error, or a panic or a non-zero exit in main.
	Error *Problem `json:"error,omitempty"`

	Examples []Example `json:"examples,omitempty"`

	// Documents are the file's YAML documents, drawn by the host. They are
	// set whenever the file parses, even if it does not type-check.
	Documents []Document `json:"documents,omitempty"`

	// LoadMs covers parsing, type-checking and building SSA. RunMs covers
	// running main or every example.
	LoadMs float64 `json:"loadMs"`
	RunMs  float64 `json:"runMs"`

	Runtime *Runtime `json:"runtime,omitempty"`
}

// Problem is an error with its position in the file, when it has one.
type Problem struct {
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Col     int    `json:"col,omitempty"`
	// Window holds the lines of source around a YAML error, as
	// errors.FormatError draws them.
	Window string `json:"window,omitempty"`
}

// Example is the run of one Example function.
type Example struct {
	Name      string  `json:"name"`
	Got       string  `json:"got"`
	Want      string  `json:"want"`
	HasOutput bool    `json:"hasOutput"`
	Unordered bool    `json:"unordered,omitempty"`
	Passed    bool    `json:"passed"`
	Error     string  `json:"error,omitempty"`
	Ms        float64 `json:"ms"`
}

// Runtime holds the Go runtime's memory figures, read after the run. Under
// WebAssembly, Sys is the high-water mark: linear memory never shrinks.
type Runtime struct {
	Sys         uint64 `json:"sys"`
	HeapAlloc   uint64 `json:"heapAlloc"`
	TotalAlloc  uint64 `json:"totalAlloc"`
	Collections uint32 `json:"collections"`
}

// File runs src, the text of one Go file called name.
func File(name string, src []byte) Envelope {
	var env Envelope

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		env.Error = syntaxProblem(err)

		return env
	}

	env.Documents = documents(fset, f)
	units := utf16Units(src)
	for i := range env.Documents {
		env.Documents[i].From = units[env.Documents[i].From]
	}

	examples := doc.Examples(f)
	switch {
	case f.Name.Name == "main" && hasMain(f):
		env.Mode = ModeMain
	case len(examples) > 0:
		env.Mode = ModeExamples
	default:
		env.Error = &Problem{Message: "nothing to run: the file declares neither func main in package main, nor an Example function"}

		return env
	}

	// ixgo treats a file named *_test.go as part of a test package; main must
	// not be one.
	loadName := "example_test.go"
	if env.Mode == ModeMain {
		loadName = "main.go"
	}

	ctx := ixgo.NewContext(0)
	start := time.Now()
	pkg, err := load(ctx, loadName, string(src))
	env.LoadMs = millis(time.Since(start))
	if err != nil {
		env.Error = loadProblem(err)
		env.Runtime = measure()

		return env
	}

	start = time.Now()
	if env.Mode == ModeMain {
		env.Stdout, env.Error = runMain(ctx, pkg)
	} else {
		for _, ex := range examples {
			env.Examples = append(env.Examples, runExample(ctx, pkg, ex))
		}
	}
	env.RunMs = millis(time.Since(start))
	env.Runtime = measure()

	return env
}

func hasMain(f *ast.File) bool {
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "main" {
			return true
		}
	}

	return false
}

func load(ctx *ixgo.Context, name, code string) (pkg *ssa.Package, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("ixgo panic: %v", p)
		}
	}()

	return ctx.LoadFile(name, code)
}

func runMain(ctx *ixgo.Context, pkg *ssa.Package) (out string, problem *Problem) {
	finish := capture()
	defer func() {
		if p := recover(); p != nil {
			problem = &Problem{Message: fmt.Sprintf("panic: %v", p)}
		}
		out = finish()
	}()

	interp, err := ctx.NewInterp(pkg)
	if err != nil {
		return "", &Problem{Message: err.Error()}
	}

	code, err := interp.RunMain()
	switch {
	case err != nil:
		return "", runProblem(err)
	case code != 0:
		return "", &Problem{Message: "exit status " + strconv.Itoa(code)}
	default:
		return "", nil
	}
}

func runExample(ctx *ixgo.Context, pkg *ssa.Package, ex *doc.Example) (r Example) {
	r.Name = "Example" + ex.Name
	r.Want = strings.TrimSpace(ex.Output)
	r.HasOutput = ex.Output != "" || ex.EmptyOutput
	r.Unordered = ex.Unordered

	finish := capture()
	start := time.Now()
	defer func() {
		if p := recover(); p != nil {
			r.Error = fmt.Sprintf("panic: %v", p)
		}
		r.Ms = millis(time.Since(start))
		r.Got = strings.TrimSpace(finish())
		r.Passed = r.Error == "" && (!r.HasOutput || same(r.Got, r.Want, r.Unordered))
	}()

	interp, err := ctx.NewInterp(pkg)
	if err == nil {
		err = interp.RunInit()
	}
	if err == nil {
		_, err = interp.RunFunc(r.Name)
	}
	if err != nil {
		r.Error = err.Error()
	}

	return r
}

// same compares two outputs as go test does: line by line, ignoring trailing
// spaces, and in any order for an "// Unordered output:" comment.
func same(got, want string, unordered bool) bool {
	norm := func(s string) []string {
		lines := strings.Split(s, "\n")
		for k := range lines {
			lines[k] = strings.TrimRight(lines[k], " \t")
		}

		return lines
	}
	g, w := norm(got), norm(want)
	if !unordered {
		return strings.Join(g, "\n") == strings.Join(w, "\n")
	}

	count := map[string]int{}
	for _, l := range g {
		count[l]++
	}
	for _, l := range w {
		count[l]--
	}
	for _, c := range count {
		if c != 0 {
			return false
		}
	}

	return true
}

func syntaxProblem(err error) *Problem {
	var list scanner.ErrorList
	if errors.As(err, &list) && len(list) > 0 {
		return &Problem{Message: list[0].Msg, Line: list[0].Pos.Line, Col: list[0].Pos.Column}
	}

	return &Problem{Message: err.Error()}
}

// positioned matches "name.go:12:3: message", the shape of go/types errors,
// which ixgo passes on as text.
var positioned = regexp.MustCompile(`(?m)^(?:[^\s:]+\.go):(\d+):(\d+):\s*(.*)$`)

func loadProblem(err error) *Problem {
	text := err.Error()
	if m := positioned.FindStringSubmatch(text); m != nil {
		line, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2])

		return &Problem{Message: m[3], Line: line, Col: col}
	}

	return &Problem{Message: text}
}

func runProblem(err error) *Problem {
	if exit, ok := errors.AsType[ixgo.ExitError](err); ok {
		return &Problem{Message: "exit status " + strconv.Itoa(int(exit))}
	}

	return &Problem{Message: err.Error()}
}

func measure() *Runtime {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	return &Runtime{Sys: m.Sys, HeapAlloc: m.HeapAlloc, TotalAlloc: m.TotalAlloc, Collections: m.NumGC}
}

func millis(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
