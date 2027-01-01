// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlcorpus_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	yamlembed "github.com/go-openapi/conformance-suites/yaml/corpus"
	"github.com/go-openapi/conformance-suites/yaml/yamlgen/yamlbuild"
	"github.com/go-openapi/testify/v2/require"

	yamlparser "github.com/go-openapi/go-yaml/parser"
)

// messageTemplates reads every literal the parser and scanner build a syntax
// error from, in every package under parser/ and internal/scanner/.
//
// NewSyntax and ErrInvalidToken are the two constructors. Taking the first
// argument's string literal misses the handful assembled at runtime, which is
// why the count here is a floor on the vocabulary rather than the whole of it.
func messageTemplates(t *testing.T) []string {
	t.Helper()

	var out []string

	for _, root := range []string{"../../../parser", "../../../internal/scanner"} {
		fset := token.NewFileSet()

		// File by file, through every package under root: parser.ParseDir is
		// deprecated, and parser/internal/group builds syntax errors of its own.
		err := filepath.WalkDir(filepath.Clean(root), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			name := entry.Name()
			if entry.IsDir() {
				if name == "testdata" {
					return filepath.SkipDir
				}

				return nil
			}

			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}

			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}

			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}

				if name := calleeName(call.Fun); name != "NewSyntax" && name != "ErrInvalidToken" {
					return true
				}

				if lit, ok := literal(call.Args[0]); ok {
					out = append(out, lit)
				}

				return true
			})

			return nil
		})
		require.NoError(t, err, root)
	}

	sort.Strings(out)

	return out
}

func calleeName(e ast.Expr) string {
	switch fun := e.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	default:
		return ""
	}
}

// literal reads a string literal, a concatenation of them, or the format string
// of a Sprintf that builds one.
func literal(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}

		s, err := strconv.Unquote(v.Value)

		return s, err == nil
	case *ast.BinaryExpr:
		left, okL := literal(v.X)
		right, okR := literal(v.Y)

		return left + right, okL && okR
	case *ast.CallExpr:
		if calleeName(v.Fun) == "Sprintf" && len(v.Args) > 0 {
			return literal(v.Args[0])
		}
	}

	return "", false
}

// verbs stands a plausible substitution in for each format verb, so that a
// template normalizes the way a real message does.
var verbs = strings.NewReplacer("%q", "'x'", "%s", "'x'", "%c", "'x'", "%v", "'x'", "%d", "1", "%T", "'x'")

// TestTheParserVocabularyGapIsMeasured reports the complaints nothing reaches.
//
// Asserted as a ceiling rather than a set: a fix that makes the parser say
// something new should not fail this, and a corpus that stops reaching one
// should.
func TestTheParserVocabularyGapIsMeasured(t *testing.T) {
	templates := messageTemplates(t)

	signature := map[string]string{}
	for _, tmpl := range templates {
		signature[yamlbuild.RefusalSignature(errors.New(verbs.Replace(tmpl)))] = tmpl
	}

	_, cases, err := yamlembed.CompactSuite()
	require.NoError(t, err)

	drawn := map[string]bool{}

	for _, c := range cases {
		if _, perr := yamlparser.ParseBytes(c.Src, yamlparser.WithComments()); perr != nil {
			drawn[yamlbuild.RefusalSignature(perr)] = true
		}
	}

	for _, r := range yamlbuild.Refusals() {
		if _, perr := yamlparser.ParseBytes([]byte(r.Src), yamlparser.WithComments()); perr != nil {
			drawn[yamlbuild.RefusalSignature(perr)] = true
		}
	}

	for _, pin := range messagePins {
		if _, perr := yamlparser.ParseBytes([]byte(pin.src), pin.opts...); perr != nil {
			drawn[yamlbuild.RefusalSignature(perr)] = true
		}
	}

	var unreached []string

	for sig, tmpl := range signature {
		if !drawn[sig] {
			unreached = append(unreached, tmpl)
		}
	}

	sort.Strings(unreached)

	t.Logf("%d message templates in the source, %d signatures drawn, %d templates unreached",
		len(signature), len(drawn), len(unreached))

	for _, u := range unreached {
		t.Logf("  unreached: %s", u)
	}

	// The ceiling moves down as documents are added and up only if the parser
	// grows a message nothing provokes. Lower it when it drops.
	//
	// Read a move of one or two as a reshuffle and not as a loss.
	// Every generator change moves rapid's byte stream, and only a handful of documents reach each of the last messages.
	// Adding a draw to drawInt and never acting on it costs two templates by itself.
	//
	// Some of the unreached templates are guards between two layers.
	// parseScalarTag reports "a scalar tag stands on a node that is not a scalar",
	// and an earlier check catches every such document.
	// The check for the merge key's ':' is kept on purpose.
	//
	// No document reaches the refusal of a source at or above maxSourceLen, because the bound is 1 TiB less a byte.
	// sourceTooLong is a predicate of its own, so that a test can read its edge at any size.
	//
	// messagePins covers messages the corpus does not draw.
	const ceiling = 8

	if len(unreached) > ceiling {
		t.Errorf("%d templates unreached, and the ceiling is %d: either a new message arrived with no "+
			"document behind it, or the corpus stopped reaching one", len(unreached), ceiling)
	}
}
