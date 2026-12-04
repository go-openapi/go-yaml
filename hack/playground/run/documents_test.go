// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package run_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/go-openapi/go-yaml/hack/playground/run"
)

// slice returns the text between two UTF-16 offsets of src, as the app
// cuts it from the editor.
func slice(src string, from, to int) string {
	units := utf16.Encode([]rune(src))

	return string(utf16.Decode(units[from:to]))
}

// broken names the documents that must fail to parse.
var broken = map[string]bool{
	"decoding/stream/broken": true,
	"documents/subtree/src":  true,
}

// checkDocument checks one recipe document: a parse error with its window for
// a document in broken, otherwise a tree, JSON or its error, colorized spans,
// and tokens whose offsets land on their text in the Go file.
func checkDocument(t *testing.T, src, id string, doc run.Document) {
	t.Helper()

	if broken[id] {
		if doc.Error == nil || doc.Error.Line == 0 || !strings.Contains(doc.Error.Window, "^") {
			t.Fatalf("want a parse error with its position and window, got %+v", doc.Error)
		}

		return
	}
	if doc.Error != nil {
		t.Fatalf("parse: %+v", doc.Error)
	}
	if doc.Tree == nil || len(doc.Tree.Children) == 0 {
		t.Fatal("no tree")
	}
	if doc.JSON == "" && doc.JSONError == nil {
		t.Fatal("neither JSON nor a JSON error")
	}
	if len(doc.Spans) == 0 {
		t.Fatal("no colorized spans: the rendering did not match the source")
	}
	for _, s := range doc.Spans {
		if text := slice(src, doc.From+s.From, doc.From+s.To); strings.TrimSpace(text) == "" {
			t.Fatalf("span %+v covers %q", s, text)
		}
	}
	for _, tk := range doc.Tokens {
		if text := slice(src, doc.From+tk.From, doc.From+tk.To); text != strings.TrimSpace(text) {
			t.Fatalf("token %s %q at %d-%d reads %q, with blanks", tk.Type, tk.Value, tk.From, tk.To, text)
		}
	}
}

func TestEveryRecipeDocumentRenders(t *testing.T) {
	root := filepath.Join("..", "..", "..", "docs", "examples")
	count := 0

	for _, path := range recipeFiles(t, root) {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))

		for _, doc := range run.File("example_test.go", src).Documents {
			count++
			id := filepath.ToSlash(rel) + "/" + doc.Name
			t.Run(id, func(t *testing.T) { checkDocument(t, string(src), id, doc) })
		}
	}

	// 14 recipe files hold their YAML in raw strings; anchors and stream hold two.
	if count < 16 {
		t.Fatalf("found %d documents, want at least 16", count)
	}
}

func TestOffsetsCountUTF16Units(t *testing.T) {
	src := "package main\n\n// café ☕\nconst src = `a: 𝄞x\nb: é`\n\nfunc main() {}\n"

	docs := run.File("main.go", []byte(src)).Documents
	if len(docs) != 1 {
		t.Fatalf("want 1 document, got %d", len(docs))
	}

	doc := docs[0]
	for _, tk := range doc.Tokens {
		if tk.Type != "String" {
			continue
		}
		if got := slice(src, doc.From+tk.From, doc.From+tk.To); got != tk.Value {
			t.Errorf("token %q at %d-%d reads %q", tk.Value, tk.From, tk.To, got)
		}
	}
}

func TestOnlyTopLevelRawStringsAreDocuments(t *testing.T) {
	src := "package main\n\n" +
		"const quoted = \"a: 1\\n\"\n\n" +
		"var raw = `b: 2`\n\n" +
		"func main() {\n\tinner := `c: 3`\n\t_ = inner\n}\n"

	docs := run.File("main.go", []byte(src)).Documents
	if len(docs) != 1 || docs[0].Name != "raw" || docs[0].Line != 5 {
		t.Fatalf("want only raw on line 5, got %+v", docs)
	}
}

func TestATypeErrorKeepsTheDocuments(t *testing.T) {
	src := "package main\n\nconst src = `a: 1`\n\nfunc main() { var n int = \"x\"; _ = n }\n"

	env := run.File("main.go", []byte(src))
	if env.Error == nil {
		t.Fatal("want a type error")
	}
	if len(env.Documents) != 1 || env.Documents[0].Tree == nil {
		t.Fatalf("want the document drawn, got %+v", env.Documents)
	}
}
