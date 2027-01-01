// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package run

import (
	"bytes"
	"encoding/json"
	"errors"
	goast "go/ast"
	gotoken "go/token"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
	"github.com/go-openapi/go-yaml/transform/colorize"
)

// Document is one YAML document of the Go file: a top-level const or var set
// to a raw string literal. The host draws it with compiled go-yaml, so a
// document renders even when the file does not type-check.
//
// Every offset counts UTF-16 code units, as JavaScript strings do. From and
// To in a Token, Node or Span count from the document's first byte; add
// Document.From to place them in the Go file.
type Document struct {
	// Name is the constant or variable that holds the document.
	Name string `json:"name"`
	// Line is the line of the opening backquote in the Go file.
	Line int `json:"line"`
	// From is the offset of the document in the Go file, just past the backquote.
	From int `json:"from"`

	Tokens []Token `json:"tokens"`

	// Tree is the parse: a FileNode holding one node per document of the
	// stream. It is nil when the parse fails.
	Tree *Node `json:"tree,omitempty"`

	// JSON is the stream's first document, converted by codec.ToJSON and
	// indented. JSONError is set instead when the conversion fails.
	JSON      string   `json:"json,omitempty"`
	JSONError *Problem `json:"jsonError,omitempty"`

	// Spans holds the class that transform/colorize gives to each part of the source.
	Spans []Span `json:"spans,omitempty"`

	// Error is the parse error, with the source window drawn by
	// errors.FormatError. Line and Col count in the document.
	Error *Problem `json:"error,omitempty"`
}

// Token is one token of the scanner.
type Token struct {
	Type  string `json:"type"`
	Value string `json:"value"`
	Line  int    `json:"line"`
	Col   int    `json:"col"`
	From  int    `json:"from"`
	To    int    `json:"to"`
}

// Node is one node of the parse.
type Node struct {
	Type string `json:"type"`
	// Value is a scalar's text, an anchor's name or a tag. An alias's name is
	// its child.
	Value    string  `json:"value,omitempty"`
	Path     string  `json:"path,omitempty"`
	Line     int     `json:"line,omitempty"`
	Col      int     `json:"col,omitempty"`
	From     int     `json:"from"`
	Children []*Node `json:"children,omitempty"`
}

// Span is a part of the source with its colorize class.
type Span struct {
	Class string `json:"class"`
	From  int    `json:"from"`
	To    int    `json:"to"`
}

// documents lists the file's YAML documents and renders each one.
func documents(fset *gotoken.FileSet, f *goast.File) []Document {
	var docs []Document
	for _, decl := range f.Decls {
		gd, ok := decl.(*goast.GenDecl)
		if !ok || (gd.Tok != gotoken.CONST && gd.Tok != gotoken.VAR) {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*goast.ValueSpec)
			if !ok {
				continue
			}
			for i, v := range vs.Values {
				lit, ok := v.(*goast.BasicLit)
				if !ok || lit.Kind != gotoken.STRING || !strings.HasPrefix(lit.Value, "`") || i >= len(vs.Names) {
					continue
				}
				pos := fset.Position(lit.Pos())
				doc := render(strings.Trim(lit.Value, "`"))
				doc.Name = vs.Names[i].Name
				doc.Line = pos.Line
				doc.From = pos.Offset + 1 // byte offset; File turns it into UTF-16
				docs = append(docs, doc)
			}
		}
	}

	return docs
}

// render draws one document: its tokens, its tree, its JSON and its colors.
func render(text string) Document {
	src := []byte(text)
	units := utf16Units(src)
	at := func(offset int) int { return units[min(max(offset, 0), len(src))] }

	var doc Document

	file, err := parser.ParseBytes(src, parser.WithComments(), parser.WithTokens(func(tk token.Token) {
		doc.Tokens = append(doc.Tokens, Token{
			Type:  tk.Type.String(),
			Value: tk.Value,
			Line:  int(tk.Position.Line),
			Col:   int(tk.Position.Column),
			From:  at(tk.Position.Offset()),
			To:    at(textEnd(src, tk.Position.Offset(), tk.EndOffset())),
		})
	}))
	if err != nil {
		doc.Error = yamlProblem(err)

		return doc
	}

	doc.Tree = tree(file, at)
	doc.Spans = spans(src, file, at)

	out, err := codec.ToJSON(src)
	if err != nil {
		doc.JSONError = yamlProblem(err)
	} else {
		var buf bytes.Buffer
		if json.Indent(&buf, out, "", "  ") == nil {
			doc.JSON = buf.String()
		} else {
			doc.JSON = string(out)
		}
	}

	return doc
}

func yamlProblem(err error) *Problem {
	p := &Problem{Message: err.Error(), Window: yamlerrors.FormatError(err, false, true)}

	if yerr, ok := errors.AsType[*yamlerrors.Error](err); ok {
		p.Message = yerr.GetMessage()
		if tk := yerr.GetToken(); tk != nil {
			p.Line = int(tk.Position.Line)
			p.Col = int(tk.Position.Column)
		}
	}

	return p
}

// tree copies the parse into plain nodes. ast.Walk makes no call after a
// node's children, so each visitor carries the node its children go into.
func tree(file *ast.File, at func(int) int) *Node {
	root := &Node{Type: "File"}
	for _, d := range file.Docs {
		ast.Walk(builder{parent: root, at: at}, d)
	}
	for _, d := range root.Children {
		hoist(d)
	}

	return root
}

// hoist moves each node's position to the earliest one in its subtree. A
// mapping's token is the ":" of its first entry, and a click on the mapping
// belongs on its first key.
func hoist(n *Node) {
	for _, c := range n.Children {
		hoist(c)
		if c.Line > 0 && (n.Line == 0 || c.From < n.From) {
			n.Line, n.Col, n.From = c.Line, c.Col, c.From
		}
	}
}

type builder struct {
	parent *Node
	at     func(int) int
}

func (b builder) Visit(n ast.Node) ast.Visitor {
	node := &Node{Type: n.Type().String(), Path: n.GetPath()}
	if tk := n.GetToken(); tk != nil {
		node.Line = int(tk.Position.Line)
		node.Col = int(tk.Position.Column)
		node.From = b.at(tk.Position.Offset())
	}
	switch n := n.(type) {
	case *ast.AnchorNode:
		// Text is the anchored node's text, a mapping's ":"; show the name.
		if n.Name != nil && n.Name.GetToken() != nil {
			node.Value = n.Name.GetToken().Value
		}
	case *ast.AliasNode:
		// The name is the alias's only child.
	case *ast.TagNode:
		if tk := n.GetToken(); tk != nil {
			node.Value = tk.Value
		}
	case ast.ScalarNode:
		node.Value = n.Text()
	}
	b.parent.Children = append(b.parent.Children, node)

	return builder{parent: node, at: b.at}
}

// colorize writes these marks around each span.
// A Go raw string cannot hold a NUL byte, so the marks never collide with the document's own text.
const (
	markOpen  = '\x00'
	markClose = '\x01'
)

var classes = []string{
	"key", "string", "integer", "float", "bool", "null", "anchor", "alias",
	"tag", "comment", "indicator", "marker", "directive",
}

func markTheme() colorize.Theme {
	style := func(class string) colorize.Style {
		k := slices.Index(classes, class)

		return colorize.Style{Prefix: string([]byte{markOpen, byte('a' + k)}), Suffix: string(markClose)}
	}

	return colorize.Theme{
		Key: style("key"), String: style("string"), Integer: style("integer"), Float: style("float"),
		Bool: style("bool"), Null: style("null"), Anchor: style("anchor"), Alias: style("alias"),
		Tag: style("tag"), Comment: style("comment"), Indicator: style("indicator"),
		Marker: style("marker"), Directive: style("directive"),
	}
}

// spans renders the file through colorize with markTheme, and reads the marks
// back as spans. It returns nil if the rendering is not the source with marks
// added.
func spans(src []byte, file *ast.File, at func(int) int) []Span {
	var buf bytes.Buffer
	r := ast.NewRenderer(ast.WithSource(src), ast.WithTransform(colorize.New(markTheme())))
	if err := r.VerbatimFile(&buf, file); err != nil {
		return nil
	}

	var (
		out    []Span
		offset int
		open   = -1
		class  string
	)
	marked := buf.Bytes()
	for i := 0; i < len(marked); i++ {
		switch c := marked[i]; c {
		case markOpen:
			if i+1 >= len(marked) {
				return nil
			}
			i++
			k := int(marked[i] - 'a')
			if k < 0 || k >= len(classes) {
				return nil
			}
			open, class = offset, classes[k]
		case markClose:
			if open >= 0 {
				out = append(out, Span{Class: class, From: at(open), To: at(offset)})
				open = -1
			}
		default:
			if offset >= len(src) || src[offset] != c {
				return nil
			}
			offset++
		}
	}
	if offset != len(src) {
		return nil
	}

	return out
}

// textEnd moves a token's end back over the blanks and line breaks the
// scanner read after its text, which Token.EndOffset includes.
func textEnd(src []byte, from, end int) int {
	end = min(end, len(src))
	for end > from {
		switch src[end-1] {
		case ' ', '\t', '\n', '\r':
			end--
		default:
			return end
		}
	}

	return end
}

// utf16Units maps each byte offset of src to the number of UTF-16 code units
// before it. Offsets inside a character map to the character's start.
func utf16Units(src []byte) []int {
	units := make([]int, len(src)+1)
	n := 0
	for i := 0; i < len(src); {
		r, size := utf8.DecodeRune(src[i:])
		for k := range size {
			units[i+k] = n
		}
		n += max(utf16.RuneLen(r), 1)
		i += size
	}
	units[len(src)] = n

	return units
}
