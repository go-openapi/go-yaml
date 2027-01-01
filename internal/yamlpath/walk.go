// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlpath

import (
	"reflect"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/internal/parserpool"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// readByWalking returns the first node of src that matches p, without building the document's tree.
//
// It returns the same node or error as FilterFile on the parsed file.
// It skips every branch off the path, keeps a match whole with [parser.ErrKeepNode], and clones it.
// The walk holds src and the path step of every node it reads before the match.
func (p *Path) readByWalking(src []byte) (ast.Node, error) {
	w := &pathWalker{steps: p.steps(), copyPaths: parserpool.Keeps(src)}
	// The walk records no path by default.
	// Record them here, because cloneWithPaths copies the match's paths onto its clone,
	// to return a node with the same paths as FilterFile.
	//
	// The parser comes from a pool.
	// It goes back once the match is cloned, and only when the call returns no error.
	parse := parserpool.Take(parser.WithNodePaths())
	if _, err := parse.Walk(src, w); err != nil {
		return nil, err
	}
	if w.found == nil {
		return nil, p.errNotFound()
	}
	parserpool.Put(parse, src)

	return w.found, nil
}

// steps returns the path's steps after the root, in order.
func (p *Path) steps() []pathNode {
	var steps []pathNode
	root, _ := p.node.(*rootNode)
	if root == nil {
		return nil
	}
	for step := root.child; step != nil; step = childOf(step) {
		steps = append(steps, step)
	}

	return steps
}

func childOf(step pathNode) pathNode {
	switch s := step.(type) {
	case *selectorNode:
		return s.child
	case *indexNode:
		return s.child
	case *indexAllNode:
		return s.child
	default:
		// The tree filter ignores the steps after "..name", so the walk does too.
		return nil
	}
}

type walkFrameKind uint8

const (
	// frameKeep is a node kept whole: the match of the path, or one match of a recursive step.
	frameKeep walkFrameKind = iota
	// frameSelect is a mapping read by a ".name" step.
	frameSelect
	// frameIndex is a sequence read by a "[k]" step.
	frameIndex
	// frameAll is a sequence read by a "[*]" step that is not the last step.
	frameAll
	// frameRecursive is a mapping or a sequence read by a "..name" step.
	frameRecursive
)

// walkFrame holds the state of an open node.
// Enter adds one for every node it does not skip, and Leave removes it.
type walkFrame struct {
	kind walkFrameKind
	// step is the index of the step that reads this node.
	step int

	// result is the result of the node's matched child, for a select or an index frame.
	// delivered records that it has already been passed up: the rest of the node cannot change it.
	result    ast.Node
	delivered bool

	// pending records that the last key matched, so the walker must read the next value.
	// done records that a ".name" step has matched: the tree filter reads the first match only.
	pending bool
	done    bool

	// count counts a sequence's entries, and found records that "[k]" reached entry k.
	count int
	found bool

	// name is the key of a ".name" step, and index the k of a "[k]" step.
	name  string
	index uint

	// results holds the results of the entries of a "[*]" sequence, without the nil ones.
	results []ast.Node

	// rec collects the matches of the recursive step.
	// Every frame below the step's first node shares it.
	// root marks that first node, whose Leave passes the matches up.
	rec     *recursiveMatch
	root    bool
	mapping bool
}

// recursiveMatch collects the matches of a "..name" step, as recursiveNode.filterNode does on a tree.
//
// start is a copy of the token of the step's first node, because the walk reuses the token once the node closes.
// For a mapping or a sequence, Leave makes the copy.
type recursiveMatch struct {
	step   *recursiveNode
	start  *token.Token
	values []ast.Node
}

// pathWalker is a [parser.Visitor] that finds the first match of a path.
type pathWalker struct {
	steps  []pathNode
	frames []walkFrame
	found  ast.Node
	// copyPaths records that the parser goes back to its pool, so a match must copy its paths.
	copyPaths bool
}

func (w *pathWalker) Enter(node ast.Node, at parser.Cursor) error {
	if at.IsRoot() {
		// A new document starts, so the previous one had no match: the walk stops at the first match.
		w.frames = w.frames[:0]
		if _, isDirective := node.(*ast.DirectiveNode); isDirective {
			return parser.ErrSkipNode
		}

		return w.read(node, 0)
	}

	top := &w.frames[len(w.frames)-1]
	switch top.kind {
	case frameSelect:
		return w.enterSelected(top, node, at)
	case frameIndex:
		entry := top.count
		top.count++
		if uint(entry) != top.index {
			return parser.ErrSkipNode
		}
		top.found = true

		return w.read(node, top.step+1)
	case frameAll:
		return w.read(node, top.step+1)
	case frameRecursive:
		return w.enterRecursive(top, node, at)
	default:
		// The walk passes no child of a kept node.
		return nil
	}
}

func (w *pathWalker) Leave(node ast.Node, _ parser.Closing) error {
	top := w.frames[len(w.frames)-1]
	w.frames = w.frames[:len(w.frames)-1]

	switch top.kind {
	case frameKeep:
		kept := cloneWithPaths(node, w.copyPaths)
		if top.rec != nil {
			top.rec.values = append(top.rec.values, kept)
			below, err := top.rec.step.filterNode(kept)
			if err != nil {
				return err
			}
			top.rec.values = append(top.rec.values, below.Values...)

			return nil
		}

		return w.deliver(kept)
	case frameSelect:
		if top.delivered {
			return nil
		}

		return w.deliver(nil)
	case frameIndex:
		if !top.found {
			return errOutOfRange(top.index, top.count)
		}

		return nil
	case frameAll:
		out, _ := cloneWithPaths(node, w.copyPaths).(*ast.SequenceNode)
		out.Values = top.results

		return w.deliver(out)
	default:
		if top.root {
			// A block collection's token changes between Enter and Leave, and the tree filter reads the last one.
			top.rec.start = node.GetToken().Clone()

			return w.deliver(top.rec.answer())
		}

		return nil
	}
}

// enterSelected reads a key or a value of a mapping under a ".name" step.
func (w *pathWalker) enterSelected(top *walkFrame, node ast.Node, at parser.Cursor) error {
	if top.done {
		return parser.ErrSkipNode
	}
	if at.IsKey() {
		key, err := selectorKey(node.GetToken().Value)
		if err != nil {
			return err
		}
		top.pending = key == top.name

		return parser.ErrSkipNode
	}
	if !top.pending {
		return parser.ErrSkipNode
	}
	top.pending, top.done = false, true

	return w.read(node, top.step+1)
}

// enterRecursive reads a node below the first node of a "..name" step.
//
// The tree filter searches mappings and sequences only, and takes the whole value under a matching key.
// The walk keeps such a value, and Leave searches the copy for further matches.
func (w *pathWalker) enterRecursive(top *walkFrame, node ast.Node, at parser.Cursor) error {
	if top.mapping && at.IsKey() {
		// recursiveNode compares the key's token with its quotes, so do the same here.
		top.pending = node.GetToken().Value == top.rec.step.selector

		return parser.ErrSkipNode
	}
	if top.pending {
		top.pending = false
		w.frames = append(w.frames, walkFrame{kind: frameKeep, rec: top.rec})

		return parser.ErrKeepNode
	}

	return w.descend(node, top.rec, false)
}

// descend adds a frame for a mapping or a sequence under a recursive step, and skips any other node.
func (w *pathWalker) descend(node ast.Node, rec *recursiveMatch, root bool) error {
	switch node.(type) {
	case *ast.MappingNode:
		w.frames = append(w.frames, walkFrame{kind: frameRecursive, rec: rec, root: root, mapping: true})
	case *ast.SequenceNode:
		w.frames = append(w.frames, walkFrame{kind: frameRecursive, rec: rec, root: root})
	default:
		if root {
			// On any other node a recursive step has no match, and still returns an empty sequence.
			if err := w.deliver(rec.answer()); err != nil {
				return err
			}
		}

		return parser.ErrSkipNode
	}

	return nil
}

// read adds the frame that step needs to read node, or keeps node whole if there is no step left.
func (w *pathWalker) read(node ast.Node, step int) error {
	if step == len(w.steps) {
		w.frames = append(w.frames, walkFrame{kind: frameKeep})

		return parser.ErrKeepNode
	}

	switch s := w.steps[step].(type) {
	case *selectorNode:
		if node.Type() != ast.MappingType {
			return errNotAMapping(node.Type())
		}
		w.frames = append(w.frames, walkFrame{kind: frameSelect, step: step, name: s.name()})
	case *indexNode:
		if node.Type() != ast.SequenceType {
			return errNotASequence(node.Type())
		}
		w.frames = append(w.frames, walkFrame{kind: frameIndex, step: step, index: s.selector})
	case *indexAllNode:
		if node.Type() != ast.SequenceType {
			return errNotASequence(node.Type())
		}
		if step+1 == len(w.steps) {
			// "[*]" as the last step returns the sequence itself.
			w.frames = append(w.frames, walkFrame{kind: frameKeep})

			return parser.ErrKeepNode
		}
		w.frames = append(w.frames, walkFrame{kind: frameAll, step: step, results: []ast.Node{}})
	case *recursiveNode:
		return w.descend(node, &recursiveMatch{step: s, start: node.GetToken().Clone()}, true)
	}

	return nil
}

// deliver passes a node's result to the enclosing frame, or ends the walk if there is none.
func (w *pathWalker) deliver(answer ast.Node) error {
	return w.deliverTo(len(w.frames)-1, answer)
}

// deliverTo passes answer to the frame at index at, then to the frames above it unless that frame is a "[*]" step.
//
// A ".name" step returns its first match and a "[k]" step entry k, so neither needs the rest of its node:
// the result goes up at once, and the walk stops at the first document with a match.
func (w *pathWalker) deliverTo(at int, answer ast.Node) error {
	if at < 0 {
		if answer == nil {
			return nil
		}
		w.found = answer

		return parser.ErrStopWalk
	}

	parent := &w.frames[at]
	if parent.kind == frameAll {
		if answer != nil {
			parent.results = append(parent.results, answer)
		}

		return nil
	}
	parent.result, parent.delivered = answer, true

	return w.deliverTo(at-1, answer)
}

// answer returns the sequence of the matches of a recursive step, as recursiveNode.filter builds it.
func (r *recursiveMatch) answer() ast.Node {
	return &ast.SequenceNode{
		BaseNode: ast.BaseNode{},
		Start:    r.start,
		Values:   r.values,
	}
}

// cloneWithPaths copies node with [ast.Clone], and sets on every node of the copy the path of the original.
//
// Clone drops the path, since a copy is usually put somewhere else.
// The tree filter returns the parsed node itself, with its path, so the walk must return the paths too.
// The copy has the same structure as the original, so [ast.Walk] visits its nodes in the same order.
//
// The original's path steps are in the parser's slabs,
// which the next parse overwrites once the parser is back in its pool.
// With copyPaths, each path is copied whole with [ast.PathNode.Literal].
// That costs a string per node: on golang_source, "$.tree" took 2.2 times as long.
// Only a parser that the pool keeps, which read a small source, needs it.
func cloneWithPaths(node ast.Node, copyPaths bool) ast.Node {
	cloned := ast.Clone(node)

	var paths []*ast.PathNode
	ast.Walk(nodeLister(func(n ast.Node) {
		paths = append(paths, n.GetPathNode())
	}), node)

	var copies []ast.PathNode
	if copyPaths {
		copies = make([]ast.PathNode, len(paths))
	}
	next := 0
	ast.Walk(nodeLister(func(n ast.Node) {
		switch {
		case next >= len(paths) || paths[next] == nil:
		case copyPaths:
			copies[next].Literal(paths[next].String())
			n.SetPathNode(&copies[next])
		default:
			n.SetPathNode(paths[next])
		}
		next++
	}), cloned)

	return cloned
}

// nodeLister is a visitor that calls itself on every node [ast.Walk] visits, and skips the typed nil nodes of a tree.
type nodeLister func(ast.Node)

func (f nodeLister) Visit(n ast.Node) ast.Visitor {
	if n != nil && !reflect.ValueOf(n).IsNil() {
		f(n)
	}

	return f
}
