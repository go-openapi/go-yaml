// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"io"
	"strings"

	"github.com/go-openapi/go-yaml/token"
)

// File holds the documents of one YAML stream, in order.
type File struct {
	Name string
	Docs []*DocumentNode
	// text holds the rendered file while Read returns it, and read counts the bytes returned so far.
	// They belong to the file because a cursor on every node would cost 8 bytes per node,
	// and no caller needs a reader on a single node.
	text []byte
	read int
}

// Read renders the file and reads the text out, so that you can pass a parsed file as an [io.Reader].
//
// Read renders the documents at the first call, and renders them again only after it has returned [io.EOF].
// A node changed in between does not change the text being read.
func (f *File) Read(p []byte) (int, error) {
	if f.text == nil {
		f.text = []byte(f.String())
	}
	if f.read >= len(f.text) {
		f.text, f.read = nil, 0

		return 0, io.EOF
	}

	n := copy(p, f.text[f.read:])
	f.read += n

	return n, nil
}

// String returns every document as text.
func (f *File) String() string {
	return defaultRenderer.File(f)
}

// DocumentNode is one document of a stream: its "---", its body and its "...".
type DocumentNode struct {
	BaseNode

	Start *token.Token // position of DocumentHeader ( `---` )
	End   *token.Token // position of DocumentEnd ( `...` )
	Body  Node
	// StartComment is the comment on the "---" line, and EndComment the comment on the "..." line.
	// A comment above a "---" belongs to the document's body, as does a comment on the body's last line.
	//
	// A document may carry both, as in "--- # a" over a body over "... # b",
	// so each has its own field beside the inherited BaseNode.Comment.
	StartComment *CommentGroupNode
	EndComment   *CommentGroupNode
	// FootComment holds the comments written after the body, where the body has
	// no slot of its own for them: a scalar, a block scalar or a flow collection
	// at the root. "x" over "# note" holds "# note" here, and the renderer writes
	// it below the body, before any "...". A block mapping or sequence keeps the
	// comments after it in its own FootComment.
	FootComment *CommentGroupNode
	// Anchors maps the name of each anchor of this document to the node it names.
	// The parser fills the map as it reads,
	// so a caller that walks the tree during the parse sees only the anchors declared so far.
	// It is nil for a document that declares none.
	//
	// An anchor belongs to its document, so each document of a stream has its own map.
	// When a document declares a name twice, Anchors holds the last declaration.
	// Read [AliasNode.Target] for the node a particular alias names, which is the last one declared before the alias.
	Anchors map[string]Node
	// Schema is the schema that resolves the document's plain scalars.
	// The document's "%YAML" line sets it, or the parser's WithYAMLVersion where the document has none.
	// The zero value is [token.Schema12].
	//
	// A node carries no version, so read Schema before you parse a rendered part of the document again.
	// Under 1.1 "yes" is true and "<<" merges, and under 1.2 they are a string and an ordinary key.
	Schema token.Schema
}

// Type returns [DocumentType].
func (d *DocumentNode) Type() NodeType { return DocumentType }

// GetToken returns the token of the document's body.
//
// It returns nil for a document with no body, such as the document of an empty source.
func (d *DocumentNode) GetToken() *token.Token {
	if d.Body == nil {
		return nil
	}
	return d.Body.GetToken()
}

// String renders the document with the default [Renderer].
func (d *DocumentNode) String() string {
	return defaultRenderer.String(d)
}

// DirectiveNode is a directive, such as "%YAML 1.2", above a document.
type DirectiveNode struct {
	BaseNode

	// Start is '%' token.
	Start *token.Token
	// Name is directive name e.g.) "YAML" or "TAG".
	Name Node
	// Values is directive values e.g.) "1.2" or "!!" and "tag:clarkevans.com,2002:app/".
	Values []Node
}

// Type returns [DirectiveType].
func (n *DirectiveNode) Type() NodeType { return DirectiveType }

// GetToken returns n.Start, the "%".
func (n *DirectiveNode) GetToken() *token.Token {
	return n.Start
}

// String returns the directive line.
func (n *DirectiveNode) String() string {
	values := make([]string, 0, len(n.Values))
	for _, val := range n.Values {
		values = append(values, directiveWord(val))
	}
	return strings.Join(append([]string{"%" + directiveWord(n.Name)}, values...), " ")
}

// directiveWord returns the text of a directive's name or parameter, as written.
// It adds the comment that ends the line when the word is the last one.
//
// YAML 1.2.2 section 6.8 reads each word as ns-char+ and has no quoting, so the word is written as its token holds it.
// Rendering it as a scalar would quote a word that starts with an indicator:
// "%{YAML 1.2" would give "%'{YAML' 1.2", a directive with another name.
func directiveWord(n Node) string {
	tk := n.GetToken()
	if tk == nil {
		return n.String()
	}

	if comment := n.GetComment(); comment != nil {
		return addCommentString(tk.Value, comment)
	}

	return tk.Value
}
