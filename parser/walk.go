// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"errors"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser/internal/group"
	"github.com/go-openapi/go-yaml/parser/internal/key"
	"github.com/go-openapi/go-yaml/token"
)

// Kind names what encloses a node passed to a [Visitor]: a collection, or the anchor, tag or "?" written on the node.
type Kind uint8

const (
	// KindNone marks a document's root, which nothing encloses.
	KindNone Kind = iota
	// KindMapping is a mapping. Its entries are keys, each followed by its value.
	KindMapping
	// KindSequence is a sequence. Its entries are values.
	KindSequence
	// KindAnchor is an anchor, which encloses the node it names.
	KindAnchor
	// KindTag is a tag, which encloses the node it types.
	KindTag
	// KindKey is a mapping key written with "?", which encloses the key node.
	KindKey
)

// String returns the kind's name in lower case: "none" for [KindNone] and for any undefined value.
func (k Kind) String() string {
	switch k {
	case KindMapping:
		return "mapping"
	case KindSequence:
		return "sequence"
	case KindAnchor:
		return "anchor"
	case KindTag:
		return "tag"
	case KindKey:
		return "key"
	default:
		return "none"
	}
}

// Cursor gives the position of the walk, for the node passed to a [Visitor].
//
// Read it during the call: the walk updates it for the next node.
// Copy an answer to use it later.
//
// The walk keeps the stack of open nodes, so a visitor does not need one of its own.
// Leave receives the same answers as Enter.
//
// For the position of a node in the source, read [ast.Node.GetToken].
// The token of a block mapping changes during the walk:
// it is the first key until the parse reads that key's ':', and the ':' after that.
type Cursor interface {
	// Depth counts the nodes enclosing the node: collections, and the anchors, tags and "?" keys written on
	// them, each of which adds a level. A document's root is at depth 0.
	//
	// Match a Leave to its Enter by depth and not by node:
	// the parse reuses its cells, so two nodes of one document often share a pointer.
	Depth() int
	// In names the node enclosing this one: a mapping, a sequence, or the anchor, tag or "?" written on it.
	//
	// A node under an anchor, a tag or a "?" has that property as In, not the collection around the property.
	// It is [KindNone] for a document's root, which IsRoot reports directly.
	In() Kind
	// IsRoot reports whether the node is the body of a document.
	//
	// The walk passes no DocumentNode, so read IsRoot and Document to see the next document begin.
	// Implement [DocumentVisitor] to be called when a document ends, an empty one included.
	IsRoot() bool
	// IsKey reports whether the node is a mapping key.
	// Its value is the next node passed in the same mapping.
	// The node itself does not record whether it is a key or a value.
	//
	// IsKey is set on the outermost node of the key: the "?" of an explicit key, or the anchor or tag written on a key.
	// The node inside arrives with IsKey false and In set to [KindKey], [KindAnchor] or [KindTag],
	// so a visitor that names a key by its content must track the enclosing key itself.
	// In "!!str 1: v" the walk passes the tag, marked as a key, then "v":
	// it does not pass a tagged scalar key on its own.
	IsKey() bool
	// Document indexes the node's document in the Docs of the [ast.File] that [Parser.Walk] returns.
	//
	// The walk passes no node for an empty document, but still counts it:
	// "---" over "---" over "b: 2" passes one mapping, at Document 1.
	//
	// Each "%YAML" or "%TAG" line counts as a document of its own, ahead of the one it applies to.
	// "%YAML 1.2" over "---" over "a: 1" puts the mapping at Document 1, and two directive lines put it at 2.
	// To find the nth document a reader sees, skip the documents whose node is an [ast.DirectiveNode].
	Document() int
	// Schema returns the schema of the node's document, which its "%YAML" line sets,
	// or [WithYAMLVersion] where the document has none.
	Schema() token.Schema
}

// Closing is the [Cursor] that [Visitor.Leave] receives, with the answers that need the whole node read.
type Closing interface {
	Cursor
	// HoldsKey reports whether the mapping being left wrote name as a key itself.
	//
	// It returns false when the node is not a mapping.
	//
	// name is the key's name as [ast.KeyName] gives it.
	// An integer is named in decimal whatever base the document wrote it in, so "7" and "007" are one name.
	// A float is named by its value, so "1" and "1.0" are two.
	// The parse has already computed the names for its duplicate check.
	//
	// HoldsKey compares names, and two distinct keys may share one:
	// in "1: a" and "\"1\": b" the integer and the string are both named "1".
	// Use HoldsKey in a writer that writes each member name once.
	// To compare keys as YAML 1.2.2 section 3.2.1.1 does, read ast.MappingNode.Duplicates.
	HoldsKey(name string) bool
}

// ErrSkipNode makes [Parser.Walk] skip the node's content.
// Return it from [Visitor.Enter].
//
// The walk does not call Leave for a skipped node.
// The parse still reads the node's content, so skipping it saves the calls and not the parsing.
//
// Returned from [Visitor.Leave] it has no meaning and stops the walk, as any other error does.
var ErrSkipNode = errors.New("skip this node's content")

// ErrKeepNode makes [Parser.Walk] pass the node whole to Leave.
// Return it from [Visitor.Enter].
//
// The walk passes nothing inside the node, as for [ErrSkipNode], but it calls Leave,
// and the node then holds all its content: a mapping its entries, a sequence its values.
// Use [ast.Clone] in Leave to keep it, since the parse reuses its cells and tokens once Leave returns.
//
// The walk holds the node's cells and tokens from Enter until Leave returns, so a kept subtree costs its
// own size and no more. Keep the nodes you want and skip the rest to read a large document with the memory
// of its matches.
//
// A scalar and a node with no content are whole already, so for them ErrKeepNode has the effect of nil.
// Returned from [Visitor.Leave] it has no meaning and stops the walk, as any other error does.
var ErrKeepNode = errors.New("keep this node whole")

// ErrStopWalk stops the walk with no error. Return it from [Visitor.Enter] or [Visitor.Leave].
//
// The walk makes no further call, not even the Leave of an open node, and the parse reads no further.
// [Parser.Walk] returns a nil error and a file holding the documents read before the one the walk stopped in.
// Use it once the visitor has what it needs.
// Walk then does not report an error later in the stream, because the parse does not read that far.
// [github.com/go-openapi/go-yaml/codec.JSONTokens.Tokens] returns it when the range body breaks.
//
// A visitor that returns [ErrSkipNode] for everything instead reads the whole stream,
// and still receives the Leave of every node it had open.
var ErrStopWalk = errors.New("stop the walk")

// Visitor receives each node of a document as [Parser.Walk] reaches it.
//
// Enter comes before the node's content and Leave after it,
// so a writer opens a collection on Enter and closes it on Leave.
// A scalar gets Enter, then Leave at once.
//
// A node is valid until its Leave returns.
// The parse reuses the tokens and the node cells behind the walk, so copy what is needed before then.
// Use [ast.Clone] to keep a scalar: the copy owns its tokens.
//
// A mapping or a sequence reaches Leave without its entries.
// The walk passes them one by one and does not keep them, so its Values are empty and it renders as "{}" or "[]".
// Build what you need from the entries as they arrive,
// or return [ErrKeepNode] from Enter to receive the collection whole instead of its entries.
// A collection used as a mapping key or under an anchor also arrives whole,
// because the parse needs it to name the key or to resolve an alias.
//
// Under [WithComments] a node carries at its Leave the comments the parsed tree gives it: the one above it, the one
// closing its line, and the one on a "?" or ':' line that goes to it. A comment after the ',' that follows a
// collection, or a node with an anchor or tag, in a flow collection reaches the tree only after that node's Leave.
//
// Do not key a map on the node pointer.
// Because the parse reuses node cells, two different nodes of one document often share a pointer.
// Key on the token's offset, or on the node's value.
//
// A walk can pass more values than the document writes.
// The parse reads "&!" as a tag on the empty node followed by an anchor on the empty node,
// so the walk passes two roots at depth 0 in one document, or two values after one mapping key.
// Do not assume a mapping alternates key and value.
type Visitor interface {
	// Enter is called before the node's content.
	//
	// Return nil to receive the content, [ErrSkipNode] to skip it, [ErrKeepNode] to receive the node whole at Leave
	// instead, and any other error to stop the walk.
	// Leave is not called for a node Enter skipped or failed on.
	Enter(node ast.Node, at Cursor) error
	// Leave is called after the node's content, and its Cursor gives the same answers as in Enter.
	//
	// Leave receives the same node as Enter, filled in by what the parse has read since.
	// The token of a block mapping changes in between:
	// Enter sees the first entry's key, or its '?', and Leave the entry's ':', as [ast.MappingNode.Start] describes.
	// In "name: app" Enter reads 1:1 and Leave 1:5.
	//
	// Return an error to stop the walk.
	Leave(node ast.Node, at Closing) error
}

// DocumentVisitor is a [Visitor] that is also told where each document of the stream ends.
//
// [Parser.Walk] calls LeaveDocument once the parse has read a document: after the Leave of its body, and before
// the next document opens. It is called for every entry of the Docs of the [ast.File] that Walk returns, an empty
// document and one holding only a "%YAML" or "%TAG" directive included, and n is the index [Cursor.Document] gave
// the document's nodes.
//
// doc is valid until LeaveDocument returns, as a node is until its Leave returns.
// Its Body holds the root node, without its content.
//
// Return [ErrStopWalk] to end the walk after this document: Walk returns no error and a file ending with doc.
// Return any other error to stop the walk, as from Leave.
// LeaveDocument is not called once a visitor has stopped the walk or returned an error.
type DocumentVisitor interface {
	Visitor
	LeaveDocument(doc *ast.DocumentNode, n int) error
}

// walkState holds the state of a walk.
// Parser.walk is nil when the parse is not walking, and every hook below then returns at once.
type walkState struct {
	visitor Visitor
	// documents is visitor as a [DocumentVisitor], or nil when it is not one.
	documents DocumentVisitor
	// in and index hold the enclosing kind at each depth, and the number of entries walked within it.
	// key records whether the node opened at that depth is a mapping key, so that Leave reports the same as Enter.
	in    []Kind
	index []int
	key   []bool
	// keyNext is set when the next node passed to the visitor is a mapping key.
	// A key may be a scalar, an anchor, a tag or a "?" around one of those, and different functions pass each.
	// The first of them to pass a node clears the flag, so the key is marked once.
	keyNext bool
	// skip counts the depths open from a skipped node down,
	// which the parser reads without passing anything to the visitor.
	// skipKeyNext holds the value of keyNext when the skip started, and the node's own leave restores it:
	// the keys inside the node set keyNext, and nothing clears it since they are not passed.
	skip        int
	skipKeyNext bool
	// keeping is true inside a node for which Enter returned [ErrKeepNode].
	// The parser keeps its content until its Leave.
	// The walk passes nothing inside it, so at most one such node is open at a time.
	keeping bool
	// quiet counts the open calls to [Parser.quiet], during which the walk passes nothing.
	// A block scalar, for one, reads its content through parseToken, and that content is part of the literal.
	quiet int
	// document is the index of the stream's document being walked, counted from 0.
	document int
	// err holds the first error a visitor returned.
	// Once it is set the walk passes no more nodes, and [Parser.Walk] returns it.
	err error
	// stopped is set when a visitor returns [ErrStopWalk].
	// The walk then passes no more nodes, and Walk returns no error.
	stopped bool
	// file is the file the parser fills.
	// Walk returns it when a visitor stops the walk.
	file *ast.File
	// curKey is the result of IsKey for the current node, set just before each call to the visitor.
	curKey bool
	// HoldsKey reads keys.
	// keyBase is the index in it of the first key of the mapping being left.
	// keyBase is -1 outside a mapping's own Leave.
	keys    *key.Ledger
	keyBase int
	// schema returns the schema of the current document, for Schema.
	schema func() token.Schema
	// comment holds a comment already read for the next node to pass.
	// comments holds the one each open node took, so that the node has it at its Leave, as the tree's node does.
	// See [Parser.pendComment].
	comment  pendingComment
	comments []pendingComment
	// commentErr holds the first error from attaching a pending comment.
	// The parser returns it.
	commentErr error
}

// pendingComment is a comment that the parser has read before its node.
//
// head is the comment above the node, and colon the token of a ':' or ',' whose line the comment closes.
// line is a comment that the parser moves to the node once it is built, such as one on a "?" line,
// which goes to the key.
type pendingComment struct {
	head  *ast.CommentGroupNode
	colon *group.TapeToken
	line  *ast.CommentGroupNode
}

// pendComment records c for the next node passed to the visitor, and returns the previous pending comment.
// The walk attaches c to the node before its Leave.
//
// The parser attaches a head comment once the node is built, and the ':' comment once the entry is built.
// A walk has already passed the node by then.
// Without pendComment, a kept mapping arrives without the comment above it,
// and a key without the comment closing its line.
//
// Call [Parser.tookComment] after building the node, with c and the comment pendComment returned.
// If the node was not passed, because it was skipped or is inside a kept node, the parser attaches the comment itself.
// tookComment restores the previous comment, which is still pending for its own node:
// inside a kept node, the comment above a mapping is pending while the mapping's entries pend theirs.
func (p *Parser) pendComment(c pendingComment) pendingComment {
	if p.walk == nil {
		return pendingComment{}
	}
	prev := p.walk.comment
	p.walk.comment = c

	return prev
}

// tookComment reports whether a node passed to the visitor took the pending comment c, and restores prev.
func (p *Parser) tookComment(c, prev pendingComment) bool {
	if p.walk == nil {
		return false
	}
	took := p.walk.comment != c
	p.walk.comment = prev

	return took
}

// takePendingComment returns the pending comment for the node about to be passed, and clears it.
func (p *Parser) takePendingComment() pendingComment {
	c := p.walk.comment
	p.walk.comment = pendingComment{}

	return c
}

// attachPending attaches c to node, as the parser would once node is built.
func (p *Parser) attachPending(ctx context, c pendingComment, node ast.Node) {
	var err error
	switch {
	case c.head != nil:
		err = setHeadComment(c.head, node)
	case c.colon != nil:
		err = setLineComment(ctx, node, c.colon)
	case c.line != nil && node.GetComment() == nil:
		c.line.SetPathNode(node.GetPathNode())
		err = node.SetComment(c.line)
	}
	if err != nil && p.walk.commentErr == nil {
		p.walk.commentErr = err
	}
}

// walkState implements [Cursor] and [Closing] for the current node.
// The methods read the stacks above when called, so a visitor that calls none pays nothing for them.

func (w *walkState) Depth() int { return len(w.in) }

func (w *walkState) In() Kind {
	if n := len(w.in); n > 0 {
		return w.in[n-1]
	}

	return KindNone
}

func (w *walkState) IsRoot() bool { return len(w.in) == 0 }

func (w *walkState) IsKey() bool { return w.curKey }

func (w *walkState) Document() int { return w.document }

func (w *walkState) Schema() token.Schema { return w.schema() }

func (w *walkState) HoldsKey(name string) bool {
	if w.keys == nil || w.keyBase < 0 {
		return false
	}

	return w.keys.Holds(w.keyBase, name)
}

// renew returns an empty state for the next walk of the same parser.
//
// w may be nil.
// Otherwise renew reuses w, its file, and the capacity of its stacks.
func (w *walkState) renew() *walkState {
	if w == nil {
		return &walkState{keyBase: -1, file: &ast.File{Docs: []*ast.DocumentNode{}}}
	}
	clear(w.comments[:cap(w.comments)])
	clear(w.file.Docs)
	*w.file = ast.File{Docs: w.file.Docs[:0]}
	*w = walkState{
		keyBase: -1, file: w.file,
		in: w.in[:0], index: w.index[:0], key: w.key[:0], comments: w.comments[:0],
	}

	return w
}

// fail records the first error a visitor returned.
// For [ErrStopWalk], it stops the walk with no error.
//
// It stops with a walkStopped panic, which parseUntilStopped recovers.
// An error value would have to go unchanged through every error path of the descent, to tell a stop from a parse error.
// Deferred cleanup still runs, and leave passes no more nodes once stopped is set, so nothing panics twice.
func (w *walkState) fail(err error) {
	if errors.Is(err, ErrStopWalk) {
		w.stopped = true
		panic(walkStopped{})
	}
	if w.err == nil {
		w.err = err
	}
}

// walkStopped is the panic value that ends the descent once a visitor has returned [ErrStopWalk].
type walkStopped struct{}

// done reports whether the walk has stopped passing nodes.
func (w *walkState) done() bool { return w.err != nil || w.stopped }

// Walk reads the YAML stream src and passes each node to v as the parse reaches it.
//
// Walk is experimental: its contract may change without a deprecation.
// Use [Parser.Parse] for a stable API.
// The last entry of a block reaches v only once the parse reads the next token that is not a comment.
//
// Walk does not build the tree. A collection keeps none of its entries,
// so the memory a walk holds grows with the depth of the document and not with its length.
// The returned [ast.File] holds the documents without their bodies, which went to v.
// On error the file is nil.
//
// A node is valid until its Leave returns, as [Visitor] describes.
//
// Walk records no node path, so [ast.Node.GetPath] returns "" for the nodes v receives. Pass [WithNodePaths] to
// record them, at the cost of a path step for every key and element of the stream.
//
// Walk enters an anchor before the node it names and leaves it after, and [Cursor.In] is [KindAnchor] for that node.
// A writer then has the anchor open while it writes the node.
//
// A visitor that returns [ErrStopWalk] stops the walk and the parse, and Walk returns no error.
//
// When a visitor returns any other error, Walk makes no further call and returns that error.
// The parse still reads the rest of the stream.
// If it finds an error there, Walk returns the parse error and drops the visitor's,
// so keep the error in the visitor to read it in that case.
//
// Walk returns [ErrParserReused] when p has already read a stream since [New] or the last [Parser.Reset].
func (p *Parser) Walk(src []byte, v Visitor) (*ast.File, error) {
	if p.used {
		return nil, ErrParserReused
	}
	p.used = true
	p.walk = p.walked.renew()
	p.walk.visitor, p.walk.keys, p.walk.schema = v, &p.keys, p.schemaInForce
	p.walk.documents, _ = v.(DocumentVisitor)
	defer func() { p.walked, p.walk = p.walk, nil }()

	p.begin(src)

	// begin pinned the tape for a full parse.
	// A walk does not keep its tokens, so unpin the tape: the tail then moves as the descent reads.
	p.tokens.Unpin()
	defer p.tokens.ReleaseAll()

	file, err := p.parseUntilStopped(p.newContext())
	if err != nil {
		return nil, p.drawUnder(src, err)
	}
	if p.walk.err != nil {
		return nil, p.walk.err
	}

	return file, nil
}

// parseUntilStopped runs the parse, and returns the documents read so far if a visitor returns [ErrStopWalk].
func (p *Parser) parseUntilStopped(ctx context) (file *ast.File, err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if _, stopped := r.(walkStopped); !stopped {
			panic(r)
		}
		file, err = p.walk.file, nil
	}()

	return p.parse(ctx)
}

// walking reports whether this parse passes nodes to a visitor.
func (p *Parser) walking() bool { return p.walk != nil }

// openAnchor pins the tape and records the sequence of the anchor's first token.
func (p *Parser) openAnchor(ctx context) {
	if p.walk == nil || p.tokens == nil {
		return
	}

	var from int
	if tk := ctx.currentToken(); tk != nil {
		from = tk.Seq()
	}
	p.anchorFrom = append(p.anchorFrom, from)
	p.tokens.Pin()
}

// closeAnchor saves the chunks the anchor covers and releases the pin.
//
// The descent is at the anchored node's last token or just past it, so the save covers at most one extra token.
// That can keep one extra chunk, and never drops a chunk the node needs.
func (p *Parser) closeAnchor(ctx context) {
	if p.walk == nil || p.tokens == nil || len(p.anchorFrom) == 0 {
		return
	}

	from := p.anchorFrom[len(p.anchorFrom)-1]
	p.anchorFrom = p.anchorFrom[:len(p.anchorFrom)-1]

	to := p.tokens.Len()
	if tk := ctx.currentToken(); tk != nil {
		to = tk.Seq()
	}
	p.tokens.Save(from, to)
	p.tokens.Unpin()
}

// openWalkDocument records the index of the document the walk is about to read, for [Cursor.Document].
//
// parse calls it for every document and not at a document's first node, because an empty document has none:
// "---" over "---" over "b: 2" passes only the mapping, which belongs to document 1.
func (p *Parser) openWalkDocument(n int) {
	if p.walk == nil {
		return
	}
	p.walk.document = n
}

// leaveDocument calls LeaveDocument on a [DocumentVisitor] for doc, the document at index n of the stream.
func (p *Parser) leaveDocument(doc *ast.DocumentNode, n int) {
	if p.walk == nil || p.walk.documents == nil || p.walk.done() {
		return
	}
	if err := p.walk.documents.LeaveDocument(doc, n); err != nil {
		p.walk.fail(err)
	}
}

// releaseDocument releases the chunks saved for the document's anchors.
//
// An alias names an anchor of its own document, so nothing reads those chunks after the document ends.
func (p *Parser) releaseDocument() {
	if p.walk == nil || p.tokens == nil {
		return
	}
	p.tokens.ReleaseAll()
}

// enter passes a node to the visitor's Enter, before its content, and reports whether to descend into it.
func (p *Parser) enter(ctx context, node ast.Node, in Kind) bool { //nolint:unparam // reports whether to descend, like enterKey; no caller needs it yet
	return p.enterAs(ctx, node, in, false)
}

// enterKey passes a mapping key before its content, for the "?" that encloses a key.
func (p *Parser) enterKey(ctx context, node ast.Node, in Kind) bool { //nolint:unparam // reports whether to descend, like enter; no caller needs it yet
	return p.enterAs(ctx, node, in, true)
}

func (p *Parser) enterAs(ctx context, node ast.Node, in Kind, key bool) bool {
	_ = ctx
	if p.walk == nil || node == nil {
		return true
	}
	if p.walk.skip > 0 {
		p.walk.skip++

		return true
	}
	if p.walk.quiet > 0 || p.walk.done() {
		// Pass nothing inside this node: either the walk is quiet, or a visitor has already failed or stopped it.
		// leave ends the skip.
		p.startSkip()

		return true
	}

	// Call takeKey after the guards above: if this node is not passed, handKey still has to pass the key.
	// Call it even when key is true, so that the flag is always cleared.
	// Left set, it would mark the entry's value as a key too.
	if p.takeKey() {
		key = true
	}

	p.walk.curKey = key
	err := p.walk.visitor.Enter(node, p.walk)
	if errors.Is(err, ErrKeepNode) {
		p.keep()
	} else if err != nil {
		if !errors.Is(err, ErrSkipNode) {
			p.walk.fail(err)
		}
		// The node's own leave ends the skip, so the next node is passed again.
		p.startSkip()

		return false
	}

	p.walk.key = append(p.walk.key, key)
	p.walk.in = append(p.walk.in, in)
	p.walk.index = append(p.walk.index, 0)
	p.walk.comments = append(p.walk.comments, p.takePendingComment())

	return true
}

// keep starts reading a node whole for a visitor that returned [ErrKeepNode].
//
// keepsNothing returns false while keeping is set, so the descent keeps the node's content,
// and every markNodes and rewindNodes inside the node gets the same result.
// The marks and rewinds around the node run before Enter and after Leave, when keeping is false.
//
// keep pins the tape, as openAnchor does.
// leave unpins it without saving any chunk, because nothing reads a kept node once Leave returns.
func (p *Parser) keep() {
	p.walk.keeping = true
	// The node's own leave ends the skip and then passes the node.
	p.startSkip()
	if p.tokens != nil {
		p.tokens.Pin()
	}
}

// startSkip stops the walk from passing nodes below the one being entered, until its own leave.
func (p *Parser) startSkip() {
	p.walk.skip = 1
	p.walk.skipKeyNext = p.walk.keyNext
}

// leave passes a node to the visitor's Leave, after its content.
func (p *Parser) leave(ctx context, node ast.Node) {
	if p.walk == nil || node == nil {
		return
	}
	if p.walk.skip > 0 {
		p.walk.skip--
		if p.walk.skip == 0 {
			// The last key inside the node set keyNext and was never passed.
			// Left set, the flag marks the next node as a key, such as the next entry of a sequence.
			p.walk.keyNext = p.walk.skipKeyNext
		}
		if p.walk.skip > 0 || !p.walk.keeping {
			p.releaseSkipped(ctx)

			return
		}
	}
	kept := p.walk.keeping
	p.walk.keeping = false

	if c := p.walk.comments[len(p.walk.comments)-1]; c != (pendingComment{}) {
		p.attachPending(ctx, c, node)
	}
	p.walk.comments = p.walk.comments[:len(p.walk.comments)-1]
	p.walk.in = p.walk.in[:len(p.walk.in)-1]
	p.walk.index = p.walk.index[:len(p.walk.index)-1]
	p.walk.curKey = p.walk.key[len(p.walk.key)-1]
	p.walk.key = p.walk.key[:len(p.walk.key)-1]
	// The mapping's keys are still on the ledger here:
	// parseMap and parseFlowMap defer leave after the calls that close the mapping's keys, so leave runs first.
	// keyBase is the mapping's own base, from ctx.withMapping.
	p.walk.keyBase = -1
	if _, isMapping := node.(*ast.MappingNode); isMapping {
		p.walk.keyBase = ctx.keyBase
	}
	// The stacks are popped above even when the walk is done, so they stay consistent for the enclosing nodes.
	if !p.walk.done() {
		if err := p.walk.visitor.Leave(node, p.walk); err != nil {
			p.walk.fail(err)
		}
	}
	p.walk.keyBase = -1
	if kept && p.tokens != nil {
		p.tokens.Unpin()
	}
	p.count()
	p.readTo(ctx)
}

// markKey marks the next node passed to the visitor as a mapping key.
//
// Call it before parsing the key:
// a key that is an anchor, a tag or a "?" encloses its content,
// and the walk passes it as it opens, before parseMapKey returns.
func (p *Parser) markKey() {
	if p.walk != nil {
		p.walk.keyNext = true
	}
}

// takeKey reports whether markKey marked the node about to be passed, and clears the flag.
func (p *Parser) takeKey() bool {
	if p.walk == nil || !p.walk.keyNext {
		return false
	}
	p.walk.keyNext = false

	return true
}

// handKey passes a mapping key to the visitor, before its value is parsed.
//
// The walk passes a "?", an anchor, a tag or a collection as it opens, and clears markKey's flag then.
// Passing it again here would put the key in the mapping twice.
// If the flag is still set, the key has not been passed: parseScalarValue builds a scalar key without passing it.
func (p *Parser) handKey(ctx context, node ast.Node) {
	if p.walk != nil && !p.walk.keyNext {
		return
	}
	if anchor, isAnchor := node.(*ast.AnchorNode); isAnchor {
		if tag, isTag := anchor.Value.(*ast.TagNode); isTag {
			// "{&a1 !!str TRUE}": the anchor encloses the tag, and the tag sets the scalar's type.
			// Pass the tag inside the anchor, as for a key with a value, "{&a1 !!str TRUE: 1}".
			// With the anchor alone, a visitor reads the scalar untagged and takes the key for the boolean true.
			p.enterKey(ctx, anchor, KindAnchor)
			p.hand(ctx, tag)
			p.leave(ctx, anchor)

			return
		}
	}
	p.handAs(ctx, node, true)
}

// hand passes a node without content to the visitor, Enter then Leave.
func (p *Parser) hand(ctx context, node ast.Node) {
	p.handAs(ctx, node, false)
}

func (p *Parser) handAs(ctx context, node ast.Node, key bool) {
	if p.walk == nil || node == nil {
		return
	}
	if p.walk.skip > 0 || p.walk.quiet > 0 || p.walk.done() {
		p.releaseSkipped(ctx)

		return
	}
	// Call takeKey even when key is true, so that the flag is always cleared.
	// Left set, it would mark the entry's value as a key too.
	if p.takeKey() {
		key = true
	}

	p.walk.curKey = key
	p.walk.keyBase = -1
	if c := p.takePendingComment(); c != (pendingComment{}) {
		p.attachPending(ctx, c, node)
	}
	// The node has no content.
	// ErrSkipNode therefore only skips the Leave, and ErrKeepNode has the effect of nil.
	switch err := p.walk.visitor.Enter(node, p.walk); {
	case err == nil, errors.Is(err, ErrKeepNode):
		if err := p.walk.visitor.Leave(node, p.walk); err != nil {
			p.walk.fail(err)
		}
	case !errors.Is(err, ErrSkipNode):
		p.walk.fail(err)
	}
	p.count()
	p.readTo(ctx)
}

// releaseSkipped moves the tape's tail for a node the visitor did not receive, as leave and handAs do for the others.
//
// Without it, a visitor that skips the root or stops the walk holds every token to the end of the stream.
//
// It moves the tail at the same points as an ordinary walk, so every token that the descent reads again is still held.
// It does nothing while the walk is quiet, because an ordinary walk does not move the tail there.
// It does nothing inside a kept node either: the tape is pinned, and the node's own leave moves the tail.
func (p *Parser) releaseSkipped(ctx context) {
	if p.walk.quiet > 0 || p.walk.keeping {
		return
	}
	p.readTo(ctx)
}

// count records that one more entry of the current collection has been walked.
func (p *Parser) count() {
	if n := len(p.walk.index); n > 0 {
		p.walk.index[n-1]++
	}
}

// quiet stops the walk from passing nodes, and returns a func that undoes it.
//
// Use it for a node that reads its own content through the descent, such as a block scalar.
func (p *Parser) quiet() func() {
	if p.walk == nil {
		return func() {}
	}
	p.walk.quiet++

	return func() { p.walk.quiet-- }
}

// readTo moves the arena's tail to the position of the descent, so the chunks behind it can be refilled.
//
// The tail follows the outermost run, not the current token.
// Deep in a document, the descent still needs the tokens of every open level, which are behind the innermost run:
// parseMapEntry reads its key's group again after parsing the value.
//
// The outermost run moves only when a whole entry of the document is done, after the last read of its tokens.
func (p *Parser) readTo(ctx context) {
	_ = ctx
	if p.tokens == nil || p.body == nil {
		return
	}
	tk := p.body.at(p.body.idx)
	if tk == nil {
		return
	}
	p.tokens.SetTail(tk.Seq())

	if p.reader != nil {
		p.reader.g.Release(p.tokens.Released(), p.releasedByTape)
	}
}

// releasedByTape reports whether the tape has released the chunk holding seq.
//
// The group.Grouper calls it to test whether one of its cells is still live.
// The tape takes into account its tail, the chunks saved by holdRun, and those pinned by an anchor.
func (p *Parser) releasedByTape(seq int) bool {
	_, held := p.tokens.Generation(seq)

	return !held
}

// holdRun keeps the chunk holding seq while the parser reads the construct that starts there.
//
// Defer releaseRun right after calling it.
//
// The descent reads a construct's own tokens again after everything under it:
// parseMapEntry reads its key's group once the value below it is parsed,
// and a sequence reads the '-' its entries align on.
// The tail follows the outermost run and moves past those tokens, so holdRun must keep them.
//
// It keeps one chunk per open level, so the memory it holds grows with the document's depth, not its length.
//
// holdRun does not return an undo func, because the closure would escape to the heap,
// and holdRun runs once per mapping and once per sequence.
func (p *Parser) holdRun(seq int) {
	if p.walk == nil || p.tokens == nil {
		return
	}
	p.tokens.Save(seq, seq)
}

// releaseRun releases the chunk kept by holdRun.
func (p *Parser) releaseRun(seq int) {
	if p.walk == nil || p.tokens == nil {
		return
	}
	p.tokens.Release(seq, seq)
}
