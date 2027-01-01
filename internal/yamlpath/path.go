// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlpath

import (
	"bytes"
	"fmt"
	"io"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/internal/excerpt"
	"github.com/go-openapi/go-yaml/internal/nocopy"
	"github.com/go-openapi/go-yaml/parser"
)

// Path is a parsed YAML Path: a chain of steps from the root.
type Path struct {
	node pathNode
}

// String returns the path as text, such as "$.a[0]".
func (p *Path) String() string {
	return p.node.String()
}

// ReadNode reads the YAML stream r and returns the first node that matches the path.
//
// It returns the same node as [Path.FilterFile] on the parsed stream,
// but walks the stream instead of building the whole tree.
// It skips every branch off the path, keeps only the match, and stops there.
// It does not report a syntax error after the match.
//
// ReadNode uses more memory than the node it returns.
// It reads all of r first, and the walk records the path of every node it reads before the match,
// so that the returned node has the same paths as with FilterFile.
// On golang_source that is 3.6 MiB of text and, for a match at its end, 3.5 MiB of path steps.
//
// The node is a copy with its own tokens.
// When the node is most of the document, the copy makes ReadNode slower than a parse:
// 206 ms against 155 ms for the whole of golang_source.
// For one scalar of it, ReadNode takes 4 MB against 60 MB.
func (p *Path) ReadNode(r io.Reader) (ast.Node, error) {
	if p.node == nil {
		return nil, ErrInvalidPath
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		return nil, err
	}

	return p.readByWalking(buf.Bytes())
}

// FilterFile returns the first node that p matches in the documents of f, or [ErrNotFoundNode].
func (p *Path) FilterFile(f *ast.File) (ast.Node, error) {
	for _, doc := range f.Docs {
		// A directive is no target: a path addresses the document body.
		if doc.Body != nil && doc.Body.Type() == ast.DirectiveType {
			continue
		}
		node, err := p.FilterNode(doc.Body)
		if err != nil {
			return nil, err
		}
		if node != nil {
			return node, nil
		}
	}
	return nil, p.errNotFound()
}

// FilterNode returns the node that p matches under node, or nil for a nil node.
func (p *Path) FilterNode(node ast.Node) (ast.Node, error) {
	if node == nil {
		return nil, nil
	}
	n, err := p.node.filter(node)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// MergeFromReader parses src and merges each of its documents into the node that p matches in dst.
func (p *Path) MergeFromReader(dst *ast.File, src io.Reader) error {
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, src); err != nil {
		return err
	}
	file, err := parser.ParseBytes(buf.Bytes())
	if err != nil {
		return err
	}
	if err := p.MergeFromFile(dst, file); err != nil {
		return err
	}
	return nil
}

// MergeFromFile merges each document of src into the node that p matches in dst, with [ast.Merge].
func (p *Path) MergeFromFile(dst *ast.File, src *ast.File) error {
	base, err := p.FilterFile(dst)
	if err != nil {
		return err
	}
	for _, doc := range src.Docs {
		if err := ast.Merge(base, doc); err != nil {
			return err
		}
	}
	return nil
}

// MergeFromNode merges src into the node that p matches in dst, with [ast.Merge].
func (p *Path) MergeFromNode(dst *ast.File, src ast.Node) error {
	base, err := p.FilterFile(dst)
	if err != nil {
		return err
	}
	if err := ast.Merge(base, src); err != nil {
		return err
	}
	return nil
}

// ReplaceWithReader parses src and replaces the nodes that p matches in dst with it, as ReplaceWithFile does.
func (p *Path) ReplaceWithReader(dst *ast.File, src io.Reader) error {
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, src); err != nil {
		return err
	}
	file, err := parser.ParseBytes(buf.Bytes())
	if err != nil {
		return err
	}
	if err := p.ReplaceWithFile(dst, file); err != nil {
		return err
	}
	return nil
}

// ReplaceWithFile replaces the nodes that p matches in dst with each document of src in turn.
func (p *Path) ReplaceWithFile(dst *ast.File, src *ast.File) error {
	for _, doc := range src.Docs {
		if err := p.ReplaceWithNode(dst, doc); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceWithNode replaces the nodes that p matches in dst with node.
func (p *Path) ReplaceWithNode(dst *ast.File, node ast.Node) error {
	for _, doc := range dst.Docs {
		// A directive is no target: a path addresses the document body.
		if doc.Body != nil && doc.Body.Type() == ast.DirectiveType {
			continue
		}
		if docNode, isDoc := node.(*ast.DocumentNode); isDoc {
			node = docNode.Body
		}
		if err := p.node.replace(doc.Body, node); err != nil {
			return err
		}
	}
	return nil
}

// AnnotateSource parses source and returns the lines around the node that p matches, with a caret under it.
func (p *Path) AnnotateSource(source []byte, colored bool) ([]byte, error) {
	file, err := parser.ParseBytes(source)
	if err != nil {
		return nil, err
	}
	node, err := p.FilterFile(file)
	if err != nil {
		return nil, err
	}
	return []byte(excerpt.Source(nocopy.String(source), 1, node.GetToken(), colored)), nil
}

// errNotFound returns an [ErrNotFoundNode] that quotes the path.
func (p *Path) errNotFound() error {
	return fmt.Errorf("failed to find path ( %s ): %w", p.node, ErrNotFoundNode)
}
