// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlgen_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/go-openapi/conformance-suites/yaml/yamlgen"
	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
)

// TestTheWalkHandsOverTheTreeInOrder walks a drawn stream with parser.Walk and matches every handover against
// the tree parser.ParseBytes builds for the same text.
//
// The visitor answers each Enter with nil, ErrSkipNode or ErrKeepNode, drawn per node, and the match follows the
// answer: a skipped node gets no content and no Leave, a kept node gets no content and a Leave holding the whole
// node. Otherwise the walk hands over a mapping's entries key then value, a sequence's values, and the node under
// an anchor, a tag or a "?", each with the Depth, In, IsKey, IsRoot and Document the tree gives it. Leave answers
// as Enter did, and LeaveDocument runs once per document, in order.
//
// A node handed over whole is compared with the tree's node by ast.Node.String at its Leave, comments included.
// The walk hands over whole any node a visitor keeps, a collection under an anchor or a "?", and a few shapes the
// parse builds before handing them over: a tag on a scalar key or on the empty node ("!!str 1: v", "- !t"), and a
// "?" over the merge key.
//
// parser/walkdigest_test.go pins one digest over fixed documents. This draws documents no fixed set holds.
func TestTheWalkHandsOverTheTreeInOrder(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		docs := yamlgen.Streams().Draw(rt, "stream")
		style := yamlgen.Styles().Draw(rt, "style")
		src := []byte(yamlgen.WriteStream(docs, style).Text)

		file, parseErr := parser.ParseBytes(src, parser.WithComments())

		rec := &walkRecorder{answer: func() int { return rapid.IntRange(0, 9).Draw(rt, "answer") }}
		_, walkErr := parser.New(parser.WithComments()).Walk(src, rec)

		if parseErr != nil {
			if walkErr == nil {
				rt.Fatalf("ParseBytes refuses and the walk does not:\n%s\n---\nParseBytes: %v", src, parseErr)
			}

			return
		}
		if walkErr != nil {
			rt.Fatalf("the walk refuses and ParseBytes does not:\n%s\n---\nwalk: %v", src, walkErr)
		}

		m := &walkMatcher{events: rec.events}
		for n, doc := range file.Docs {
			if doc.Body != nil {
				m.node(doc.Body, walkAt{root: true, doc: n})
			}
			m.documentEnd(n)
		}
		if m.err == nil && m.pos < len(m.events) {
			m.failf("the walk hands over more than the tree holds")
		}
		if m.err != nil {
			rt.Fatalf("%v\n%s\n---\n%s", m.err, src, m.trace())
		}
	})
}

// walkAt holds the answers a Cursor gives for one handover.
type walkAt struct {
	depth int
	in    parser.Kind
	key   bool
	root  bool
	doc   int
}

func (a walkAt) String() string {
	return fmt.Sprintf("depth=%d in=%v key=%v root=%v doc=%d", a.depth, a.in, a.key, a.root, a.doc)
}

// inside returns the place of a node that n encloses.
func (a walkAt) inside(in parser.Kind, key bool) walkAt {
	return walkAt{depth: a.depth + 1, in: in, key: key, doc: a.doc}
}

func cursorAt(at parser.Cursor) walkAt {
	return walkAt{depth: at.Depth(), in: at.In(), key: at.IsKey(), root: at.IsRoot(), doc: at.Document()}
}

type walkEventKind uint8

const (
	walkEnter walkEventKind = iota
	walkLeave
	walkDocumentEnd
)

// walkEvent copies one handover out of the walk, which reuses its nodes once Leave returns.
type walkEvent struct {
	kind     walkEventKind
	typ      ast.NodeType
	at       walkAt
	answer   error  // the visitor's answer to an Enter
	rendered string // ast.Node.String at a Leave
	doc      int    // the index LeaveDocument received
}

func (e walkEvent) String() string {
	switch e.kind {
	case walkEnter:
		answer := "nil"
		if e.answer != nil {
			answer = e.answer.Error()
		}

		return fmt.Sprintf("enter %v %v (%s)", e.typ, e.at, answer)
	case walkLeave:
		return fmt.Sprintf("leave %v %v %q", e.typ, e.at, e.rendered)
	default:
		return fmt.Sprintf("end of document %d", e.doc)
	}
}

// walkRecorder is a parser.DocumentVisitor that records every handover and answers each Enter as answer draws.
type walkRecorder struct {
	answer func() int
	events []walkEvent
}

func (r *walkRecorder) Enter(node ast.Node, at parser.Cursor) error {
	var answer error
	switch r.answer() {
	case 0:
		answer = parser.ErrSkipNode
	case 1:
		answer = parser.ErrKeepNode
	}
	r.events = append(r.events, walkEvent{kind: walkEnter, typ: node.Type(), at: cursorAt(at), answer: answer})

	return answer
}

func (r *walkRecorder) Leave(node ast.Node, at parser.Closing) error {
	r.events = append(r.events, walkEvent{kind: walkLeave, typ: node.Type(), at: cursorAt(at), rendered: node.String()})

	return nil
}

func (r *walkRecorder) LeaveDocument(_ *ast.DocumentNode, n int) error {
	r.events = append(r.events, walkEvent{kind: walkDocumentEnd, doc: n})

	return nil
}

// walkMatcher consumes the recorded handovers against a tree and keeps the first mismatch.
type walkMatcher struct {
	events []walkEvent
	pos    int
	err    error
}

func (m *walkMatcher) failf(format string, args ...any) {
	if m.err == nil {
		m.err = fmt.Errorf("at handover %d: "+format, append([]any{m.pos}, args...)...)
	}
}

func (m *walkMatcher) next() (walkEvent, bool) {
	if m.err != nil {
		return walkEvent{}, false
	}
	if m.pos >= len(m.events) {
		m.failf("the walk ends before the tree does")

		return walkEvent{}, false
	}
	e := m.events[m.pos]
	m.pos++

	return e, true
}

// entersBelow reports whether the next handover enters a node one level below at.
func (m *walkMatcher) entersBelow(at walkAt) bool {
	return m.err == nil && m.pos < len(m.events) &&
		m.events[m.pos].kind == walkEnter && m.events[m.pos].at.depth == at.depth+1
}

func (m *walkMatcher) documentEnd(n int) {
	e, ok := m.next()
	if !ok {
		return
	}
	if e.kind != walkDocumentEnd || e.doc != n {
		m.failf("want the end of document %d, got %v", n, e)
	}
}

// node matches the handovers of one tree node standing at at.
func (m *walkMatcher) node(want ast.Node, at walkAt) {
	e, ok := m.next()
	if !ok {
		return
	}
	if e.kind != walkEnter || e.typ != want.Type() || e.at != at {
		m.failf("want enter %v %v, got %v", want.Type(), at, e)

		return
	}

	switch {
	case errors.Is(e.answer, parser.ErrSkipNode):
		return
	case errors.Is(e.answer, parser.ErrKeepNode):
		m.leave(want, at, true)

		return
	}

	whole := m.content(want, at)
	m.leave(want, at, whole)
}

// content matches what the walk hands over inside want, and reports whether want arrives whole at its Leave.
func (m *walkMatcher) content(want ast.Node, at walkAt) bool {
	switch n := want.(type) {
	case *ast.MappingNode:
		for _, entry := range n.Values {
			m.node(entry.Key, at.inside(parser.KindMapping, true))
			m.node(entry.Value, at.inside(parser.KindMapping, false))
		}

		return false
	case *ast.SequenceNode:
		for _, value := range n.Values {
			m.node(value, at.inside(parser.KindSequence, false))
		}

		return false
	case *ast.AnchorNode:
		m.node(n.Value, at.inside(parser.KindAnchor, false))

		return true
	case *ast.MappingKeyNode:
		// A "?" over the merge key comes whole, its anchors and tags included: parseExplicitMergeKey reads it quietly.
		if n.IsMergeKey() {
			return true
		}
		m.node(n.Value, at.inside(parser.KindKey, false))

		return true
	case *ast.TagNode:
		// A tag over a collection, an anchor or a tag always hands its node over.
		// One over a scalar or the empty node may come whole, as "!!str 1: v" does.
		if isLeaf(n.Value) && !m.entersBelow(at) {
			return true
		}
		m.node(n.Value, at.inside(parser.KindTag, false))

		// The walk empties a collection it hands over entry by entry, and the tag renders what it encloses.
		return isLeaf(n.Value)
	case *ast.MappingValueNode, *ast.DocumentNode:
		m.failf("a %v stands where the walk hands nodes over", want.Type())

		return false
	default:
		return true
	}
}

// leave matches the Leave of want, and compares the rendering when the node arrives whole.
func (m *walkMatcher) leave(want ast.Node, at walkAt, whole bool) {
	e, ok := m.next()
	if !ok {
		return
	}
	if e.kind != walkLeave || e.typ != want.Type() || e.at != at {
		m.failf("want leave %v %v, got %v", want.Type(), at, e)

		return
	}
	if !whole {
		return
	}
	if e.rendered != want.String() {
		m.failf("leave %v renders %q, the tree renders %q", want.Type(), e.rendered, want.String())
	}
}

// isLeaf reports whether n holds no node of its own: a scalar, the empty node or the merge key.
// It is not ast.ScalarNode, which an anchor, a tag and an alias implement too.
func isLeaf(n ast.Node) bool {
	switch n.(type) {
	case *ast.MappingNode, *ast.SequenceNode, *ast.MappingKeyNode, *ast.AnchorNode, *ast.TagNode, *ast.AliasNode:
		return false
	default:
		return n != nil
	}
}

// trace lists the handovers up to the mismatch, indented by depth.
func (m *walkMatcher) trace() string {
	var b strings.Builder
	for i, e := range m.events {
		if i > m.pos+2 {
			fmt.Fprintf(&b, "... %d more\n", len(m.events)-i)

			break
		}
		mark := "  "
		if i == m.pos-1 {
			mark = "> "
		}
		fmt.Fprintf(&b, "%s%*s%v\n", mark, 2*e.at.depth, "", e)
	}

	return b.String()
}
