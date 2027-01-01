// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"bytes"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec/internal/astutils"
	"github.com/go-openapi/go-yaml/codec/internal/codecutils"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/internal/limits"
	"github.com/go-openapi/go-yaml/internal/merges"
	"github.com/go-openapi/go-yaml/internal/nocopy"
	"github.com/go-openapi/go-yaml/internal/parserpool"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// JSONTokenKind gives the kind of a [JSONToken].
//
// A JSON document is made of nine kinds of token once its separators are left out. They are enough for a reader that
// colors by kind, indexes by key or records positions. No YAML feature reaches the tokens: no tags, anchors, styles
// or comments.
type JSONTokenKind uint8

const (
	// JSONInvalid is the zero value.
	// The conversion yields no token of this kind.
	JSONInvalid JSONTokenKind = iota
	// JSONObjectStart opens a mapping: "{".
	JSONObjectStart
	// JSONObjectEnd closes a mapping: "}".
	JSONObjectEnd
	// JSONArrayStart opens a sequence: "[".
	JSONArrayStart
	// JSONArrayEnd closes a sequence: "]".
	JSONArrayEnd
	// JSONKey holds a mapping key, as the string that names a JSON member.
	JSONKey
	// JSONString holds a string value, decoded.
	JSONString
	// JSONNumber holds a number value, as the digits JSON writes it with.
	JSONNumber
	// JSONBool holds true or false, in [JSONToken.Bool].
	JSONBool
	// JSONNull is a null value.
	JSONNull
)

// String returns the bracket a collection token writes, such as "{", or the name of any other kind, such as "key"
// or "number". It returns "invalid" for [JSONInvalid].
func (k JSONTokenKind) String() string {
	switch k {
	case JSONObjectStart:
		return "{"
	case JSONObjectEnd:
		return "}"
	case JSONArrayStart:
		return "["
	case JSONArrayEnd:
		return "]"
	case JSONKey:
		return "key"
	case JSONString:
		return "string"
	case JSONNumber:
		return "number"
	case JSONBool:
		return "bool"
	case JSONNull:
		return "null"
	default:
		return "invalid"
	}
}

// JSONToken is one token of the JSON that holds the same values as a YAML document.
//
// Value holds the text of a key, a string or a number, and is empty for the other kinds. A number keeps its digits
// instead of a parsed float, so a value that JSON can carry whole is not rounded. Bool holds true or false, and counts
// only when Kind is [JSONBool].
//
// A token's Value stays valid as long as the source does: the scanner returns either a window into the document or a
// string of its own, never a view of a buffer it reuses. The nodes of a walk, by contrast, are valid only until Leave
// returns.
//
// The conversion yields no token for a "," or a ":".
// An object is a [JSONObjectStart], its members as a [JSONKey] and a value each, then a [JSONObjectEnd].
type JSONToken struct {
	// Value is the text of a key, a string or a number, and empty otherwise.
	Value string
	// At gives the position of the token's first byte in the source. Offset is a
	// 0-based byte index, so src[At.Offset():] begins at the token, and Line
	// and Column count from 1 with Column counting characters.
	//
	// A block collection writes no "}" or "]", so its closer takes the position just past the last byte the
	// collection encloses.
	At token.Position
	// Kind gives the kind of the token.
	Kind JSONTokenKind
	// Bool is the value of a [JSONBool].
	Bool bool
}

// JSONTokens converts a YAML document to JSON tokens, and tracks the position of the conversion while it reads.
//
// Build one with [ToJSONTokens] and range over [JSONTokens.Tokens]. [JSONTokens.Depth] and [JSONTokens.Path] describe
// the token the range is on, and [JSONTokens.Err] returns the error that stopped it.
type JSONTokens struct {
	src  []byte
	opts []parser.Option
	err  error

	// budget caps the number of tokens one document may make.
	// A value of 0 sets no cap.
	// A later document of the stream is converted and dropped, and its tokens count against the cap too.
	// An alias writes its anchored node again,
	// so a document a few hundred bytes long can name more values than memory holds.
	budget int
	// bounded caps the values and the text written for aliases over the whole stream, as [ToJSON] needs: it has no
	// caller to stop the range. See limits.Values and limits.Text.
	bounded bool
	// oneDocument makes a stream of more than one document an error, instead of converting only its first.
	oneDocument bool
	// firstLine holds the line number of the first line of src, when src is part of a longer text. 0 means 1.
	firstLine int

	// depth counts the objects and arrays open around the current token.
	// A closing token has the depth it returns to.
	depth int
	// frames holds one jsonPathFrame per open collection. Together they give the path to the current token.
	frames []jsonPathFrame
}

// Budget caps the number of tokens one document may yield,
// and returns the receiver so that the call fits in the range statement.
//
// Each alias yields the tokens of its anchored node again,
// so a document of a few hundred bytes can name more values than memory holds.
// The depth limit and the size of a scalar do not bound that, and Budget does.
// Set it for input you did not write.
//
// The token past the budget stops the conversion with an error matching
// [github.com/go-openapi/go-yaml/errors.ErrNotJSON], at that token's position.
// The decoder and [ToJSON] bound aliases differently, with ErrExcessiveAliasing, and the two do not match.
//
// A budget of 0, which is the default, does not bound it.
func (s *JSONTokens) Budget(tokens int) *JSONTokens {
	s.budget = tokens

	return s
}

// OneDocument makes a stream of more than one document an error, and returns the receiver so that the call fits in
// the range statement.
//
// Without it, the conversion yields the first document of a stream,
// as [Unmarshal] decodes the first, and reads the others without yielding them.
// Use OneDocument when you build one JSON value, so that a second document is an error and not silently dropped.
//
// A "%YAML" or "%TAG" line does not count as a document of its own.
func (s *JSONTokens) OneDocument() *JSONTokens {
	s.oneDocument = true

	return s
}

// Err returns the error that stopped the conversion, or nil.
//
// A range over [JSONTokens.Tokens] ends without a sign on an error, as a lexer does, so call Err after the loop.
func (s *JSONTokens) Err() error { return s.err }

// Depth counts the objects and arrays open around the current token.
//
// An opening [JSONObjectStart] or [JSONArrayStart] counts the collection it opens.
// A root scalar is at depth 0. A root object's opener, its keys and its values are at 1,
// and a collection nested in it is at 2 from its opener on.
//
// A closing [JSONObjectEnd] or [JSONArrayEnd] has the depth it returns to, not the depth it closes,
// so the opener and the closer of one collection have different depths.
func (s *JSONTokens) Depth() int { return s.depth }

// Path returns the RFC 6901 JSON pointer to the current token.
//
// A key and its value share one pointer, the pointer of the member. The document's outermost value has the pointer "".
// Path builds the pointer from the open collections when it is called, so the conversion keeps no pointer between
// calls.
func (s *JSONTokens) Path() string { return string(s.AppendPath(nil)) }

// AppendPath appends [JSONTokens.Path] to dst and returns the result, so that a caller can reuse one buffer.
func (s *JSONTokens) AppendPath(dst []byte) []byte {
	for _, f := range s.frames {
		if !f.named {
			continue
		}
		dst = append(dst, '/')
		if f.array {
			dst = strconv.AppendInt(dst, int64(f.index), 10)

			continue
		}
		dst = codecutils.AppendPointerToken(dst, f.key)
	}

	return dst
}

// Tokens iterates the tokens of the first document, in the order JSON writes them, and stops at the first error.
//
// Breaking out of the range stops the parse. [JSONTokens.Depth] and [JSONTokens.Path] describe the token the loop body
// is running on, so call them inside the loop.
func (s *JSONTokens) Tokens() iter.Seq[JSONToken] {
	return func(yield func(JSONToken) bool) {
		s.err = nil
		s.depth = 0
		s.frames = s.frames[:0]

		firstLine := max(s.firstLine, 1)

		t := &jsonTokener{state: s, yield: yield, peek: -1}
		opts := append(append([]parser.Option{}, s.opts...),
			parser.WithOmitNodePaths(), parser.WithJSONCompatible())
		if firstLine > 1 {
			opts = append(opts, parser.WithFirstLine(firstLine))
		}

		p := parserpool.Take(opts...)
		t.allowRepeats = p.AllowsDuplicateMapKey()
		if _, err := p.Walk(s.src, t); err != nil && s.err == nil {
			s.err = err
		}
		if s.err == nil {
			// A token's Value is a slice of src or a string of its own, never the parser's memory. A range that
			// breaks early ends the walk without an error, and returns the parser too.
			parserpool.Put(p, s.src)
		}
		if s.err == nil && !t.stopped && t.handed == 0 {
			// The first document holds no node: the stream is empty, or the document has nothing between its markers.
			// Both convert to a null, as in [ToJSON].
			// The null takes the position of the start of the source, so every token of a stream carries a position.
			//
			// The walk may have ended in a later document, where emit yields nothing.
			// This null belongs to the first document, so reset ended before the call.
			t.ended = false
			t.emit(JSONToken{Kind: JSONNull, At: token.Position{Line: int32(firstLine), Column: 1}})
		}
		if s.err != nil {
			// The parser attaches the source to its own errors.
			// The conversion's own errors, such as a name-only pair or the budget, get it here,
			// so they print the lines around their position too.
			s.err = yamlerrors.WithSource(s.err, yamlerrors.Source{Text: nocopy.String(s.src), FirstLine: firstLine})
		}
	}
}

// jsonPathFrame records one collection on the path to the current token. It holds the key of the member being
// read, or the index of the element.
//
// named reports whether the frame has a key or an index yet.
// A collection's opening token has the collection's own pointer, and not the pointer of a member,
// so an unnamed frame writes no segment: "{" at the root has the pointer "", and the "[" of "tags" has "/tags".
type jsonPathFrame struct {
	key   string
	index int
	array bool
	named bool
	// wantsKey reports whether an object frame expects a member name next.
	// An object alternates key and value, but the parse can give two values for one entry:
	// it reads "&!" as an anchor and a second node.
	// wellFormed checks the alternation for this reason.
	wantsKey bool
}

// jsonTokener emits a document as JSON tokens while the parser walks it.
//
// Its memory grows with the document's shape, not its length:
// it holds the open collections, the pending key of each, and the tokens each "<<" brings in.
//
// The merged entries are the only part it cannot emit as it reads.
// A mapping's own key takes precedence over a merged one, so closeMapping applies the merges when the mapping closes,
// and finds the mapping's own keys with parser.Closing.HoldsKey.
type jsonTokener struct {
	state *JSONTokens
	yield func(JSONToken) bool

	// written records the keys written to the mappings open in maps, with their kind and position. Each frame owns
	// the records from its keyBase, and closeMapping drops them. See mergeClash.
	written []keyRecord
	// allowRepeats records that the parse runs under parser.WithAllowDuplicateMapKey.
	allowRepeats bool

	// stopped records that the range body asked to stop, or that the conversion failed.
	stopped bool
	// count counts the tokens emitted for the current document, against JSONTokens.budget.
	// handed counts the tokens yielded to the range body, and leaves out those collected for a merge.
	count  int
	handed int
	// built counts the values written for an alias over the whole stream, when JSONTokens.bounded is set.
	// Unlike count, it includes the tokens that are never yielded, and leaves out the keys and the closing brackets.
	built int
	// text counts the bytes of the keys and the scalars written for an alias, as built counts the values.
	text aliasText
	// outermost is the token of the alias being written out, the first of expanding, for the error past the budget.
	outermost *token.Token
	// merged counts the entries read by "<<" keys over the whole stream, and meter measures them.
	// A chain of merges multiplies these entries without making a token, so JSONTokens.budget does not bound them.
	// See limits.Merges.
	merged int
	meter  *astutils.AliasMeter

	// firstDoc holds the index of the document to convert.
	// A "%YAML" or "%TAG" line is a document of its own in the File's Docs, ahead of the one it applies to.
	// The document to convert is therefore the first one past the directives.
	// ended records that the walk is outside firstDoc.
	// rooted records that a root value has opened.
	// extraRoot holds a second root value until it emits a token.
	firstDoc int
	ended    bool
	// doc holds the index of the document the walk is in. count restarts at 0 when doc changes.
	doc       int
	rooted    bool
	extraRoot ast.Node

	// maps holds the open mappings, innermost last.
	maps []tokenMapFrame
	// tags holds the open tags, innermost last.
	tags []tokenTagMark
	// buffer collects the tokens while a "<<" value is read, and is nil otherwise.
	buffer *[]JSONToken
	// expanding names the anchors being written out again.
	// aliasTarget rejects an alias that reaches back into its own anchor.
	expanding []string
	// inPlace holds the "<<" sources written in place whose tokens are being collected, innermost last. A source can
	// merge in turn, as in "<<: {<<: {x: 1}, y: 2}", so the sources nest.
	inPlace []inPlaceSource
	// keys holds the open wrappers of the mapping keys, innermost last.
	// The walk passes a "?", an anchor and a tag before it parses the node under them,
	// so closeKey names the key when its wrapper closes.
	keys []tokenKeyMark
	// lastAt holds the position of the last token yielded.
	// closeAt uses it for the closer of a block collection,
	// which has no "}" or "]" of its own, when it lies past lastEndOffset.
	lastAt token.Position
	// lastEndFrom holds the start of the token whose text ends furthest into the source,
	// and lastEndOffset the offset just past that text.
	// closeAt places the closer of a block collection there.
	lastEndFrom   token.Position
	lastEndOffset int
	// omaps holds the open "!!omap" nodes, innermost last.
	// checkOrderedMaps checks each token against the shape the tag requires.
	omaps []omapMark
	// peek indexes the tag in tags whose first token decides whether it holds a scalar or a collection.
	// It is -1 when no tag waits on that token.
	peek int
	// keptMerge records that a "<<" value under a tag or an anchor is being read whole, at keptMergeDepth.
	// Its Leave passes it to mergeFromTree.
	// See collectMerge.
	keptMerge      bool
	keptMergeDepth int
	// suppress counts the open wrappers whose content emits no token of its own.
	// A key gives one token whatever it holds, and a tag naming a scalar type replaces its node's value.
	suppress int
}

func (t *jsonTokener) Enter(node ast.Node, at parser.Cursor) error {
	if t.stopped {
		return t.halted()
	}

	t.reachNode(node)

	if _, isDirective := node.(*ast.DirectiveNode); isDirective && at.IsRoot() {
		// A "%YAML" or "%TAG" line is a document of its own, ahead of the one it applies to.
		// It holds no value, so convert the next document instead.
		// Move on only while nothing has been yielded: a later directive does not open the first document.
		if doc := at.Document(); doc == t.firstDoc && t.handed == 0 {
			t.firstDoc = doc + 1
		}

		return parser.ErrSkipNode
	}

	if at.IsRoot() && at.Document() == t.firstDoc {
		// A JSON document holds one value, but the parse can read a document as two root nodes.
		// "&!" is an anchor named "!" on no node: the walk passes the anchor's null, then a second null.
		// Writing both gives "nullnull", which is not valid JSON.
		if t.rooted {
			// emit rejects the second root when it emits a token, and not before.
			// A walk also opens a second root for constructs that write nothing,
			// such as a property the parse read as a node of its own.
			// Those documents hold one value and convert.
			t.extraRoot = node
		}
		t.rooted = true
	}

	// A later document of the stream is converted like the first, so that its errors are returned.
	// emit yields none of its tokens.
	// The budget caps each document on its own, so count restarts at 0.
	doc := at.Document()
	if doc != t.doc {
		t.doc, t.count = doc, 0
		if t.meter != nil {
			// The parse reuses the nodes of the last document.
			t.meter.Reset()
		}
	}
	t.ended = doc != t.firstDoc
	if t.ended && t.state.oneDocument && doc > t.firstDoc {
		t.fail(yamlerrors.NewNotJSON("a stream of several documents has no single JSON root", node.GetToken()))

		return t.halted()
	}

	if frame := t.frame(); frame != nil && frame.mergeValue {
		return t.collectMerge(node, at)
	}

	if key, isKey := node.(ast.MapKeyNode); isKey && t.standsForAKey(at) && key.IsMergeKey() {
		// "<<" names no entry.
		// closeMapping emits the merged entries at the end of the mapping, once the mapping's own keys are known.
		//
		// Only a key can be a "<<", as in valueBuilder.Enter.
		// A "!!merge" TagNode written as a value is none: without this check, "a: !!merge" gives {"a":}.
		//
		// The walk enters an anchor written on the key, "&a <<: *b", before the "<<" under it, and leaves it after.
		// Setting merge on its mark stops closeKey from naming an entry when the anchor closes.
		if n := len(t.keys); n > 0 && t.keys[n-1].depth == at.Depth()-1 {
			t.keys[n-1].merge = true
		}
		if frame := t.frame(); frame != nil {
			frame.mergeValue = true
			frame.mergeSeq = -1
			frame.entries++
			// The parse also records a "<<" written twice as a repeat.
			// Count that repeat here, so that the next entry does not take it for its own.
			if frame.node != nil {
				frame.dups = len(frame.node.Duplicates)
			}
		}

		return parser.ErrSkipNode
	}

	if at.In() == parser.KindMapping && !at.IsKey() {
		if frame := t.frame(); frame != nil && t.settleEntry(frame) {
			return t.skipped()
		}
	}

	if at.IsKey() {
		return t.enterKey(node, at)
	}

	switch n := node.(type) {
	case *ast.MappingNode:
		t.open(JSONObjectStart, astutils.NodeAt(n))
		t.pushMap(n)
	case *ast.SequenceNode:
		t.open(JSONArrayStart, astutils.NodeAt(n))
	case *ast.AnchorNode:
		// The walk passes the node under an anchor on its own.
		// An alias reads ast.AliasNode.Target, so nothing is recorded here.
	case *ast.AliasNode:
		t.emitAlias(n, at)

		return t.skipped()
	case *ast.TagNode:
		t.openTag(n, false)
	default:
		t.emitScalarNode(node, t.nodeAt(node))
	}

	return t.halted()
}

// tokenMapFrame holds the state of one open mapping.
type tokenMapFrame struct {
	// brought holds the names that earlier "<<" runs put into this mapping,
	// and closeMapping checks a later run against them.
	// It leaves out the mapping's own keys:
	// the parse recorded them for its duplicate check, and parser.Closing.HoldsKey reads them.
	// It stays empty for a mapping with no "<<".
	brought []string
	// sources holds the tokens of each source named by a "<<" of this mapping, in document order.
	sources []mergeRun
	// keyBase indexes the first record of this frame in jsonTokener.written.
	keyBase int
	// mergeValue records that the next node is the value of a "<<", which collectMerge collects.
	// mergeSeq holds the depth of a sequence of merge sources, and is -1 when there is none.
	mergeValue bool
	mergeSeq   int
	// entries counts the entries read so far, "<<" included, for the cost of a "<<" naming the mapping.
	entries int

	// node holds the mapping. The parse appends to its Duplicates as it reads each key.
	// dups counts the Duplicates entries this frame has seen.
	node *ast.MappingNode
	dups int
	// pending holds the key of the entry being read until its value begins.
	// A key under an anchor, a tag or a "?" is complete before the parse records whether it repeats,
	// and a token already yielded cannot be taken back.
	pending    JSONToken
	hasPending bool
}

func (t *jsonTokener) Leave(node ast.Node, at parser.Closing) error {
	if t.stopped {
		return t.halted()
	}

	if t.keptMerge && at.Depth() == t.keptMergeDepth {
		// The walk passes nothing inside a kept node, so this Leave closes the "<<" value that collectMerge kept.
		t.keptMerge = false
		frame := t.frame()
		inSeq := frame.mergeSeq >= 0
		if !inSeq {
			frame.mergeValue = false
		}
		if t.countMerges(node, true) {
			t.mergeFromTree(node, inSeq, astutils.NodeAt(node))
		}

		return t.halted()
	}

	if t.closeKey(node, at) {
		return t.halted()
	}

	switch n := node.(type) {
	case *ast.MappingNode:
		if err := astutils.RefuseDuplicateKeys(n); err != nil {
			t.fail(err)

			return t.halted()
		}
		t.closeMapping(at, n.End)
	case *ast.SequenceNode:
		if frame := t.frame(); frame != nil && frame.mergeSeq == at.Depth() {
			frame.mergeSeq, frame.mergeValue = -1, false

			return t.halted()
		}
		t.close(JSONArrayEnd, t.closeAt(n.End))
	case *ast.TagNode:
		t.closeTag(n, at)
	}

	return t.halted()
}

// tokenKeyMark records the wrapper node of an open mapping key, and its depth.
//
// closeKey must match the depth and not the pointer.
// The parse reuses its node cells, so a node built inside this key may have the same pointer,
// and matching on the pointer would close the key early.
// A wrapper's Leave has the same depth as its Enter,
// and key wrappers nest strictly, so the depth identifies exactly one of them.
type tokenKeyMark struct {
	node  ast.Node
	depth int
	// merge marks a wrapper around a "<<", such as "&a <<: *b", which names no entry.
	merge bool
}

// tokenTagMark records one open tag.
// at holds the value of jsonTokener.count when the tag opened.
type tokenTagMark struct {
	at int
	// key marks a tag written on a mapping key.
	// Its resolved value names the entry.
	key bool
	// suppressed records that openTag held back the node under the tag.
	suppressed bool
	// peeking marks a tag that names a kind and not a scalar type.
	// The node under it is held back until its first token.
	// A collection token ends the hold, and the collection writes itself.
	// A scalar token is kept in held, and closeTag replaces it when the tag resolves to a value.
	peeking bool
	held    JSONToken
	heldSet bool
}

// nodeAt returns the source position of a node passed by the walk.
//
// An implicit null, as in "a:" or "- ", has no text.
// The parser gives its token the offset of the ":" or the "-" that implies it,
// and a column one or two past that indicator.
// nodeAt recounts the column from the offset, so the null points at its indicator.
// Without this, "c:" gives null at 1:4 and its closer "}" at 1:2.
func (t *jsonTokener) nodeAt(node ast.Node) token.Position {
	at := astutils.NodeAt(node)
	tk := node.GetToken()
	if tk == nil || tk.Type != token.ImplicitNullType {
		return at
	}

	src := t.state.src
	offset := at.Offset()
	if offset >= len(src) {
		return at
	}
	start := bytes.LastIndexByte(src[:offset], '\n') + 1
	column := 1
	for _, c := range src[start:offset] {
		if utf8.RuneStart(c) {
			column++
		}
	}

	return token.At(int(at.Line), column, offset, at.IndentNum())
}

// reachNode records how far node extends into the source.
// The walk does not enter the token under an alias or a block scalar, so reachNode calls reach for it.
func (t *jsonTokener) reachNode(node ast.Node) {
	t.reach(node.GetToken())
	switch n := node.(type) {
	case *ast.AliasNode:
		// The alias's own token is the "*", and its name is a token under it.
		if n.Value != nil {
			t.reach(n.Value.GetToken())
		}
	case *ast.LiteralNode:
		// The own token of a "|" or ">" scalar is its header, and its text is a token under it.
		if n.Value != nil {
			t.reach(n.Value.GetToken())
		}
	default:
	}
}

// pushMap opens the frame of a mapping.
// It reuses the brought slice of the last frame at that depth.
//
// Nothing reads a popped frame again:
// closeMapping copies it before popping it, and nothing closeMapping calls opens another mapping.
func (t *jsonTokener) pushMap(n *ast.MappingNode) {
	if len(t.maps) < cap(t.maps) {
		t.maps = t.maps[:len(t.maps)+1]
		frame := &t.maps[len(t.maps)-1]
		*frame = tokenMapFrame{brought: frame.brought[:0], mergeSeq: -1, node: n, keyBase: len(t.written)}

		return
	}
	t.maps = append(t.maps, tokenMapFrame{mergeSeq: -1, node: n, keyBase: len(t.written)})
}

// settleEntry emits the pending key when its value begins, or drops the entry and returns true.
//
// It drops an entry whose key is a repeat the parse allowed, and the walk skips the value.
// JSON names a member once, and the first entry with that name is kept,
// as the encoder keeps it under SkipDuplicateMapKey.
func (t *jsonTokener) settleEntry(frame *tokenMapFrame) bool {
	repeat := astutils.NewAllowedRepeat(frame.node, &frame.dups)
	if !frame.hasPending {
		return false
	}
	tok := frame.pending
	frame.hasPending = false
	if repeat {
		return true
	}
	t.emit(tok)

	return false
}

// frame returns the frame of the innermost open mapping, or nil outside a mapping.
func (t *jsonTokener) frame() *tokenMapFrame {
	if len(t.maps) == 0 {
		return nil
	}

	return &t.maps[len(t.maps)-1]
}

// emit moves the conversion's path and depth to tok, and yields it.
// It drops or holds tok instead under a tag or a key, for a later document, and while a merge source is collected.
func (t *jsonTokener) emit(tok JSONToken) {
	if t.stopped {
		return
	}
	if t.extraRoot != nil {
		// A JSON document holds one value.
		// "&!" is an anchor named "!" on no node: the walk passes its null, then a second null.
		// Writing both gives "nullnull".
		t.fail(yamlerrors.NewNotJSON(
			"a document with two root values has no single JSON root", t.extraRoot.GetToken()))

		return
	}
	if t.state.bounded && len(t.expanding) > 0 && !t.countBuilt(tok) {
		return
	}

	if t.peek >= 0 {
		switch tok.Kind {
		case JSONObjectStart, JSONArrayStart:
			// The open tags that name a kind wrap a collection, which writes itself, so stop holding tokens back.
			// A chain of them, such as "! !set" over a mapping, wraps the same collection.
			t.releasePeeked()
		default:
			if !t.tags[t.peek].heldSet {
				t.tags[t.peek].held, t.tags[t.peek].heldSet = tok, true
			}

			return
		}
	}
	if t.suppress > 0 {
		return
	}
	t.count++
	if t.state.budget > 0 && t.count > t.state.budget {
		t.fail(yamlerrors.NewNotJSON(
			fmt.Sprintf("the document hands over more than %d JSON tokens", t.state.budget),
			token.New(tok.Value, tok.Value, tok.At)))

		return
	}

	if t.buffer != nil {
		*t.buffer = append(*t.buffer, tok)

		return
	}
	if !t.checkOrderedMaps(tok) {
		return
	}

	if t.ended {
		// A later document is converted only for its errors.
		// None of its tokens is yielded.
		return
	}

	if !t.wellFormed(tok) {
		t.fail(yamlerrors.NewNotJSON(
			"a mapping entry holds one value, and this document reads as two", nil))

		return
	}

	t.handed++
	t.lastAt = tok.At
	t.step(tok)
	if !t.yield(tok) {
		t.stopped = true
	}
}

// countBuilt counts the value that tok opens or holds, when it is written for an alias.
// It reports whether the conversion goes on.
func (t *jsonTokener) countBuilt(tok JSONToken) bool {
	if !t.countText(len(tok.Value), t.outermost) {
		return false
	}
	switch tok.Kind {
	case JSONKey, JSONObjectEnd, JSONArrayEnd:
		return true
	default:
		t.built++
	}

	if budget := limits.Values(len(t.state.src)); t.built > budget {
		t.fail(yamlerrors.NewExcessiveAliasing(t.built, budget, t.outermost))

		return false
	}

	return true
}

// countText counts n bytes written for the alias at tk, and reports whether the conversion goes on.
func (t *jsonTokener) countText(n int, tk *token.Token) bool {
	if !t.state.bounded {
		return true
	}
	t.text.budget = limits.Text(len(t.state.src))
	t.text.follow(tk)
	if err := t.text.add(n); err != nil {
		t.fail(err)

		return false
	}

	return true
}

// countMerges counts the entries read by the "<<" keys under node, through its aliases.
// With merged, it also counts the entries read by the "<<" that names node.
// It reports whether the conversion goes on.
func (t *jsonTokener) countMerges(node ast.Node, merged bool) bool {
	cost := t.aliasMeter().MergeCost(node)
	read := cost.Held
	if merged {
		read = cost.Merged()
	}

	return t.countMerged(read)
}

func (t *jsonTokener) aliasMeter() *astutils.AliasMeter {
	if t.meter == nil {
		t.meter = astutils.NewAliasMeter(func(n *ast.AliasNode) ast.Node { return n.Target })
	}

	return t.meter
}

// countMerged adds read to the entries read by "<<" keys, and reports whether the conversion goes on.
func (t *jsonTokener) countMerged(read int) bool {
	t.merged = limits.Add(t.merged, read)
	if budget := limits.Merges(len(t.state.src)); t.merged > budget {
		t.fail(yamlerrors.NewExcessiveMerging(t.merged, budget, t.aliasMeter().LastAlias()))

		return false
	}

	return true
}

// omapMark tracks the tokens of one open "!!omap", to check that they form a sequence of one-entry mappings.
//
// JSON has no ordered map, and a JSON object gives its members no order.
// An "!!omap" is therefore emitted as it is written, a sequence of one-entry mappings.
// This follows yaml.org/type/omap.html,
// which loads an "!!omap" into an array of one-key hash tables where no ordered map type is available.
type omapMark struct {
	// node holds the tag, so closeTag can tell its own mark from an inner one.
	node ast.Node
	// depth counts the collections open inside the tagged node: 1 inside the sequence, 2 inside one of its
	// mappings. keys counts the members of the mapping being read at depth 2.
	depth, keys int
	// started records that the tagged node emitted its "[".
	started bool
}

// checkOrderedMaps checks tok against the shape of every "!!omap" open around it, and reports whether the
// conversion goes on. It stops the conversion at the first token that breaks the shape.
func (t *jsonTokener) checkOrderedMaps(tok JSONToken) bool {
	for i := range t.omaps {
		if !t.omaps[i].accepts(tok) {
			t.fail(yamlerrors.NewSyntax("!!omap names a sequence of one-entry mappings",
				token.New(tok.Value, tok.Value, tok.At)))

			return false
		}
	}

	return true
}

// accepts moves the mark past tok, and reports whether tok fits a sequence of one-entry mappings.
//
// closeMapping emits the members of a "<<" before the entry closes, so they count, as Decoder.orderedMapOf counts them:
// "{<<: *b}" is one entry when b holds one key.
func (m *omapMark) accepts(tok JSONToken) bool {
	opens := tok.Kind == JSONObjectStart || tok.Kind == JSONArrayStart
	closes := tok.Kind == JSONObjectEnd || tok.Kind == JSONArrayEnd

	switch m.depth {
	case 0:
		if m.started || tok.Kind != JSONArrayStart {
			return false
		}
		m.started, m.depth = true, 1
	case 1:
		switch tok.Kind {
		case JSONArrayEnd:
			m.depth = 0
		case JSONObjectStart:
			m.depth, m.keys = 2, 0
		default:
			return false
		}
	case 2:
		switch {
		case tok.Kind == JSONKey:
			m.keys++
		case tok.Kind == JSONObjectEnd:
			if m.keys != 1 {
				return false
			}
			m.depth = 1
		case opens:
			m.depth++
		}
	default:
		switch {
		case opens:
			m.depth++
		case closes:
			m.depth--
		}
	}

	return true
}

// releasePeeked stops the innermost tags that name a kind from holding back the node under them,
// once a collection token shows that the node is a collection.
func (t *jsonTokener) releasePeeked() {
	for i := len(t.tags) - 1; i >= 0; i-- {
		if !t.tags[i].peeking || !t.tags[i].suppressed {
			break
		}
		t.tags[i].suppressed, t.tags[i].peeking = false, false
		t.suppress--
	}
	t.peek = -1
}

// step moves the path and the depth to tok, just before emit yields it.
//
// A closing token gets the depth it returns to, as in a JSON lexer:
// step pops the collection before emit yields the closer.
func (t *jsonTokener) step(tok JSONToken) {
	s := t.state

	switch tok.Kind {
	case JSONObjectEnd, JSONArrayEnd:
		s.depth--
		if len(s.frames) > 0 {
			s.frames = s.frames[:len(s.frames)-1]
		}

		return
	case JSONKey:
		if n := len(s.frames); n > 0 {
			s.frames[n-1].key, s.frames[n-1].named = tok.Value, true
			s.frames[n-1].wantsKey = false
		}

		return
	default:
		// nothing to do
	}

	// Every other token, a scalar or a nested collection, fills a slot of the collection around it.
	// A collection fills its slot as it opens, so its content already has the right index.
	// An object's new frame then expects a key of its own.
	t.fillSlot()

	if tok.Kind == JSONObjectStart || tok.Kind == JSONArrayStart {
		s.depth++
		s.frames = append(s.frames, jsonPathFrame{array: tok.Kind == JSONArrayStart, wantsKey: tok.Kind == JSONObjectStart})
	}
}

// fillSlot records that the innermost collection has taken one more value. A
// sequence counts an element, and a mapping expects a key again.
func (t *jsonTokener) fillSlot() {
	s := t.state
	n := len(s.frames)
	if n == 0 {
		return
	}

	if !s.frames[n-1].array {
		s.frames[n-1].wantsKey = true

		return
	}
	if s.frames[n-1].named {
		s.frames[n-1].index++
	}
	s.frames[n-1].named = true
}

// wellFormed reports whether tok may come next in the conversion.
//
// A mapping alternates key and value, but the parse can read one value as two nodes.
// In ":  &!", the value is an anchor named "!" on no node: the walk passes the anchor's null, then a second null.
// Writing both gives {"null":null null}, which is not valid JSON.
func (t *jsonTokener) wellFormed(tok JSONToken) bool {
	n := len(t.state.frames)
	if n == 0 || t.state.frames[n-1].array {
		return true
	}
	if tok.Kind == JSONObjectEnd || tok.Kind == JSONArrayEnd {
		return true
	}

	return t.state.frames[n-1].wantsKey == (tok.Kind == JSONKey)
}

// open emits the opening token of a collection.
func (t *jsonTokener) open(kind JSONTokenKind, at token.Position) {
	t.emit(JSONToken{Kind: kind, At: at})
}

// close emits the closing token of a collection.
func (t *jsonTokener) close(kind JSONTokenKind, at token.Position) {
	t.emit(JSONToken{Kind: kind, At: at})
}

// closeAt returns the position of a collection's closing token.
//
// The closer of a flow collection takes the position of the "}" or the "]" in the source.
// A block collection has neither, so its closer takes the position just past the last byte it encloses:
// "}" closes "name: api" at 1:10.
// The tokens of a document then stay in non-decreasing order,
// which the node's own position, at the collection's first token, would break.
//
// A block closer never goes before the last token yielded.
// reach skips a token with no text.
// In "- :", the last byte it records is the "-",
// while the implicit key and the null are at the ":", so the closer takes the null's position.
func (t *jsonTokener) closeAt(end *token.Token) token.Position {
	if end != nil {
		t.reach(end)

		return end.Position
	}
	if t.lastEndOffset > t.lastAt.Offset() {
		return t.endPosition()
	}

	return t.lastAt
}

// reach records tk when it was cut from the source and its text ends past that of the token recorded so far.
// It runs on every node, so it records offsets only, and endPosition computes the line and the column.
//
// A token's extent includes the blanks and the line breaks after its text.
// reach leaves those out, so in "a:\n  b: 1\nc: 2\n" a block closer goes just past the "1", and not on the line below.
func (t *jsonTokener) reach(tk *token.Token) {
	if tk == nil || !tk.FromSource() {
		return
	}
	start, end := tk.Position.Offset(), tk.EndOffset()
	if end > len(t.state.src) {
		return
	}
	for end > start && isBlank(t.state.src[end-1]) {
		end--
	}
	if end <= t.lastEndOffset || end <= start {
		return
	}

	t.lastEndFrom, t.lastEndOffset = tk.Position, end
}

// endPosition returns the position just past the text of the token reach recorded.
//
// Column counts characters, so endPosition counts the bytes that start a character,
// from the token's start on its own line, or from the last line break inside it.
func (t *jsonTokener) endPosition() token.Position {
	text := t.state.src[t.lastEndFrom.Offset():t.lastEndOffset]
	line, column := int(t.lastEndFrom.Line), int(t.lastEndFrom.Column)
	if i := bytes.LastIndexByte(text, '\n'); i >= 0 {
		line += bytes.Count(text, lineBreak)
		column = 1
		text = text[i+1:]
	}
	for _, c := range text {
		if utf8.RuneStart(c) {
			column++
		}
	}

	return token.At(line, column, t.lastEndOffset, 0)
}

// isBlank reports whether c is a space, a tab or a line break.
func isBlank(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// lineBreak is the separator endPosition counts.
var lineBreak = []byte{'\n'}

// fail records the conversion's first error and stops the conversion.
func (t *jsonTokener) fail(err error) {
	if t.state.err == nil {
		t.state.err = err
	}
	t.stopped = true
}

// halted returns the error to give the walk.
// It returns the conversion's error when the conversion failed, parser.ErrStopWalk
// when the range body broke out of the loop, and nil while the conversion runs.
func (t *jsonTokener) halted() error {
	if t.state.err != nil {
		return t.state.err
	}
	if t.stopped {
		return parser.ErrStopWalk
	}

	return nil
}

// skipped returns parser.ErrSkipNode, so that the walk skips the node's content.
// It returns the error of halted when the conversion has stopped.
func (t *jsonTokener) skipped() error {
	if err := t.halted(); err != nil {
		return err
	}

	return parser.ErrSkipNode
}

// emitKey emits a mapping key as the string that names a JSON member.
//
// emitKey reads the key from the node the document wrote, not from its resolved value, so 4.0 and 4 name two members.
// A collection key, as in "? [a, b]", names none:
// under WithJSONCompatible, the parse rejects it before emitKey runs.
func (t *jsonTokener) emitKey(node ast.Node, at token.Position) {
	name, kind := t.keyName(node)
	t.emitKeyNamed(name, kind, at)
}

// emitKeyNamed emits a mapping key under the given name.
//
// For a mapping read from the walk, it holds the key in the mapping's frame until the entry's value begins.
// settleEntry then emits the key or drops the entry.
// mergeClash compares kind, the kind of the key, with that of a merged key of the same name.
func (t *jsonTokener) emitKeyNamed(name string, kind token.KeyKind, at token.Position) {
	tok := JSONToken{Kind: JSONKey, Value: name, At: at}
	frame := t.frame()
	if frame != nil {
		frame.entries++
		t.written = append(t.written, keyRecord{name: name, kind: kind, at: at})
	}
	if frame != nil && frame.node != nil {
		frame.pending, frame.hasPending = tok, true

		return
	}
	t.emit(tok)
}

// keyName returns the JSON member name of a mapping key, and its kind.
//
// It reads the name with [ast.KeyName], which goes through a "?", an anchor and a tag to the scalar under them.
// A wrapper on no node has no such scalar, and reading through it would dereference a nil pointer.
// keyName names an empty key "null", as JSON writes it, and the value converter uses the same name.
func (t *jsonTokener) keyName(node ast.Node) (string, token.KeyKind) {
	named := t.throughAlias(node)
	if named == nil {
		return keyText(node)
	}
	name, kind := keyText(named)
	if len(t.expanding) == 0 {
		// Inside an alias being written out, emit counts the key.
		t.countText(len(name), keyAlias(node).GetToken())
	}

	return name, kind
}

// keyAlias returns the node under any "?" and anchor of a key.
// For a key written as an alias, that is the alias.
func keyAlias(node ast.Node) ast.Node {
	for {
		switch n := node.(type) {
		case *ast.MappingKeyNode:
			node = n.Value
		case *ast.AnchorNode:
			node = n.Value
		default:
			return node
		}
	}
}

// keyText returns the name of a key and its kind, [token.KeyOther] for a key [ast.KeyName] does not name.
func keyText(node ast.Node) (string, token.KeyKind) {
	if astutils.StandsOnNothing(node) {
		return "null", token.KeyNull
	}
	if name, kind := ast.KeyName(node); kind != token.KeyOther {
		return name, kind
	}

	return astutils.KeyText(node), token.KeyOther
}

// throughAlias returns the node an alias key refers to, going through any "?" and anchor on the key.
// It returns nil when the key is not an alias.
//
// [ast.KeyName] also resolves an alias with [ast.AliasNode.Target],
// but it returns no name for a missing target, and never returns the node.
// keyName needs the node.
// It rejects a missing or cyclic target with aliasTarget, writes "null" for a target with no node,
// and passes the target to astutils.JSONScalarOf when KeyName gives no name.
func (t *jsonTokener) throughAlias(node ast.Node) ast.Node {
	switch n := node.(type) {
	case *ast.AliasNode:
		target, err := t.aliasTarget(n)
		if err != nil {
			t.fail(err)

			return nil
		}
		if named := t.throughAlias(target); named != nil {
			return named
		}

		return target
	case *ast.MappingKeyNode:
		return t.throughAlias(n.Value)
	case *ast.AnchorNode:
		return t.throughAlias(n.Value)
	default:
		return nil
	}
}

// emitScalarNode emits a scalar as one token.
//
// scalarToken reads the scalar's JSON value, and appendJSONToken writes it.
// Do not build the JSON text here to read the token's kind back from it:
// a string would go through json.Marshal to be quoted, then through json.Unmarshal to be unquoted.
func (t *jsonTokener) emitScalarNode(node ast.Node, at token.Position) {
	tok := scalarToken(node)
	tok.At = at
	t.emit(tok)
}

// closeTag emits the value a tag gives its node.
//
// A tag on a collection has nothing left to emit: the collection wrote itself.
// For a tag naming a scalar type, openTag held the node back, and closeTag emits the value read from the tag.
func (t *jsonTokener) closeTag(n *ast.TagNode, at parser.Cursor) {
	_ = at
	mark := t.tags[len(t.tags)-1]
	t.tags = t.tags[:len(t.tags)-1]
	if mark.suppressed {
		t.suppress--
	}
	if t.peek == len(t.tags) {
		t.peek = -1
	}

	resolved, ok := t.taggedValue(n, mark.key)
	if t.stopped {
		// taggedValue returns an error for a tag naming a kind its node is not.
		// The held tokens are dropped.
		if len(t.omaps) > 0 && t.omaps[len(t.omaps)-1].node == n {
			t.omaps = t.omaps[:len(t.omaps)-1]
		}

		return
	}

	if len(t.omaps) > 0 && t.omaps[len(t.omaps)-1].node == n {
		t.closeOrderedMap(n)

		return
	}

	if mark.key {
		// keyName reads ast.TaggedKeyName, as the parser's duplicate check does:
		// "!!float -0.0" is named "0.0", as "-0.0" is.
		// Use the value read from the tag only for a key that function does not name.
		name, kind := t.keyName(n)
		if _, _, named := ast.TaggedKeyName(n); !named && ok {
			name = resolved.name()
		}
		t.emitKeyNamed(name, kind, t.keyAt(n.Value, astutils.NodeAt(n)))

		return
	}

	switch {
	case ok:
		// The tag sets the value, so the held token is dropped.
		resolved.At = astutils.NodeAt(n)
		t.emit(resolved)
	case mark.heldSet:
		// The tag names a kind and its node is a scalar: emit the scalar as written.
		t.emit(mark.held)
	case mark.suppressed && t.count == mark.at:
		// The tag wraps a scalar the walk did not reach.
		tok := valueToken(astutils.JSONScalarOf(n.Value))
		tok.At = astutils.NodeAt(n)
		t.emit(tok)
	}
}

// taggedValue returns the JSON token of a tagged scalar, and reports whether the tag names a scalar type.
// It calls [tagReader.taggedValue], and stops the conversion on its error.
func (t *jsonTokener) taggedValue(n *ast.TagNode, key bool) (JSONToken, bool) {
	w := tagReader{}
	tok, ok := w.taggedValue(n, key)
	if w.err != nil {
		t.fail(w.err)
	}

	return tok, ok
}

// aliasTarget returns the node an alias refers to.
//
// It returns no error for an alias of the stream itself.
// The parse runs under parser.WithJSONCompatible,
// which sets every Target and rejects a cycle before the walk passes the alias.
// Both checks guard against parser.WithAnchors, whose nodes come from another parse:
// a nil entry leaves Target nil, and a node holding a cycle reaches the same alias again while it is being written out.
func (t *jsonTokener) aliasTarget(n *ast.AliasNode) (ast.Node, error) {
	name := astutils.AnchorName(n.Value)
	if n.Target == nil {
		return nil, yamlerrors.NewSyntax(fmt.Sprintf("could not find alias %q", name), n.GetToken())
	}
	if slices.Contains(t.expanding, name) {
		return nil, yamlerrors.NewNotJSON("a cycle cannot be written as JSON", n.GetToken())
	}

	return n.Target, nil
}

// expand records that the conversion writes out the node n refers to.
// The caller removes the last name of expanding afterwards.
func (t *jsonTokener) expand(n *ast.AliasNode) {
	if len(t.expanding) == 0 {
		t.outermost = n.GetToken()
	}
	t.expanding = append(t.expanding, astutils.AnchorName(n.Value))
}

// emitAlias emits the tokens of the aliased node again.
//
// It reads the node from [ast.AliasNode.Target], which the parser sets and its arena keeps for the whole document.
// The converter therefore keeps no record of the anchors it wrote.
func (t *jsonTokener) emitAlias(n *ast.AliasNode, at parser.Cursor) {
	_ = at
	target, err := t.aliasTarget(n)
	if err != nil {
		t.fail(err)

		return
	}

	if !t.countMerges(n, false) {
		return
	}
	t.expand(n)
	t.emitTree(target, astutils.NodeAt(n))
	t.expanding = t.expanding[:len(t.expanding)-1]
}

// emitTree emits a node from the tree, where the walk does not pass it, such as the node an alias refers to.
//
// Every token gets the position at, which is that of the alias and not of the anchor.
// A reader locating a token in the source needs the place where the document uses it,
// and the tokens of the anchored node itself already carry the anchor's position.
func (t *jsonTokener) emitTree(node ast.Node, at token.Position) {
	if t.stopped || node == nil {
		return
	}

	switch n := node.(type) {
	case *ast.AnchorNode:
		t.emitTree(n.Value, at)
	case *ast.AliasNode:
		target, err := t.aliasTarget(n)
		if err != nil {
			t.fail(err)

			return
		}
		t.expand(n)
		t.emitTree(target, at)
		t.expanding = t.expanding[:len(t.expanding)-1]
	case *ast.TagNode:
		if resolved, ok := t.taggedValue(n, false); ok {
			resolved.At = at
			t.emit(resolved)

			return
		}
		if codecutils.NamesOrderedMap(n.URI) {
			// The walk checks the shape of an "!!omap" in checkOrderedMaps.
			// A node emitted from the tree never opens the tag, so emitOrderedMapTree checks the shape here.
			t.emitOrderedMapTree(n, at)

			return
		}
		t.emitTree(n.Value, at)
	case *ast.SequenceNode:
		t.open(JSONArrayStart, at)
		for _, v := range n.Values {
			t.emitTree(v, at)
		}
		t.close(JSONArrayEnd, at)
	case *ast.MappingNode:
		t.emitTreeMapping(n, at)
	case *ast.MappingValueNode:
		t.emitTreeMapping(ast.Mapping(n.GetToken(), false, n), at)
	default:
		t.emitScalarNode(node, at)
	}
}

// emitTreeMapping emits a mapping from the tree: its own entries first, then those its "<<" entries bring in.
// See treeEntries.
// It returns the entries it wrote.
func (t *jsonTokener) emitTreeMapping(n *ast.MappingNode, at token.Position) []treeEntry {
	entries, ok := t.treeEntries(n)
	if !ok {
		return nil
	}

	t.open(JSONObjectStart, at)
	for _, e := range entries {
		t.emit(JSONToken{Kind: JSONKey, Value: e.name, At: at})
		t.emitTree(e.value, at)
	}
	t.close(JSONObjectEnd, at)

	return entries
}

// treeEntry holds one member of an object written from the tree: its name, and the node of its value.
type treeEntry struct {
	name  string
	value ast.Node
	// kind holds the kind of the entry's key, and at its token.
	// mergeClash reads both.
	kind token.KeyKind
	at   *token.Token
}

// entryAt returns the position of e's key, or the zero position for a key with no token.
func entryAt(e treeEntry) token.Position {
	if e.at == nil {
		return token.Position{}
	}

	return e.at.Position
}

// keyRecord records a key written to an object: its JSON name, its kind as [ast.KeyName] gives it, and its position.
type keyRecord struct {
	name string
	kind token.KeyKind
	at   token.Position
}

// mergeClash returns an error when a key brought in by a "<<" has the JSON name of a key the mapping already holds,
// and the two are different YAML keys, such as 1 and "1".
//
// YAML keeps both keys, and the decoders hold both in an any.
// JSON can name the member once, so the conversion would drop the merged value without an error.
// [errors.NewDuplicateKeyOf] rejects the same pair written as two keys of one mapping.
//
// Under [parser.WithAllowDuplicateMapKey] the held key stays and the merged key is dropped, with no error.
func (t *jsonTokener) mergeClash(held, merged keyRecord) error {
	if held.kind == merged.kind || t.allowRepeats {
		return nil
	}

	// The error points at the key written later in the source, as for two keys of one mapping.
	first, second := held, merged
	if second.at.Offset() < first.at.Offset() {
		first, second = second, first
	}

	return yamlerrors.NewNotJSON(
		fmt.Sprintf("two keys write the JSON member %q, first defined at [%d:%d]", first.name, first.at.Line, first.at.Column),
		token.New(second.name, second.name, second.at),
	)
}

// treeEntries returns the members of a mapping read from the tree:
// its own entries first, then the entries its "<<" entries bring in.
// It records an error and returns false when a "<<" names something that is not a mapping.
//
// [ast.MergeOf] decides which keys merge, and which mappings a merge names.
// An own key takes precedence over a merged one, and an earlier merge over a later one.
// treeEntries therefore reads the own entries first, and adds a merged key only when no entry holds that name yet.
func (t *jsonTokener) treeEntries(n *ast.MappingNode) ([]treeEntry, bool) {
	f := treeFold{tokener: t}
	sources, err := f.read(n, false)
	if err == nil {
		err = merges.Fold(sources, func(src ast.MapNode) ([]ast.MapNode, error) { return f.read(src, true) })
	}
	if err != nil {
		t.fail(err)

		return nil, false
	}

	return f.entries, true
}

// treeFold holds the members collected for one object, and the index of their names.
type treeFold struct {
	tokener *jsonTokener
	entries []treeEntry
	index   codecutils.NameIndex
}

func (f *treeFold) at(name string) int {
	return f.index.Index(len(f.entries), func(i int) string { return f.entries[i].name }, name)
}

// read adds to f the entries written in n under a name that f does not hold, and returns the sources n merges.
// merged is false for the mapping being written, and true for a source.
func (f *treeFold) read(n ast.MapNode, merged bool) ([]ast.MapNode, error) {
	// Leave checks the mappings the walk enters for repeated keys.
	// The walk never enters a mapping that collectMerge keeps whole, so check every mapping written from the tree here.
	// Without this, ToJSON writes {"x":1} for "<<: &a {x: 1, x: 2}", which the decoders reject.
	if node, isNode := n.(ast.Node); isNode {
		if err := astutils.RefuseDuplicateKeys(node); err != nil {
			return nil, err
		}
	}

	var sources []ast.MapNode
	for _, entry := range astutils.EntriesOf(n) {
		merge := ast.MergeOf(entry)
		if merge.Verdict != ast.NotAMerge {
			// Check the tags, as mergeFromTree does for a "<<" read from the walk.
			if err := mergeTagError(entry.Value, func(a *ast.AliasNode) ast.Node { return a.Target }); err != nil {
				return nil, err
			}
		}
		switch merge.Verdict {
		case ast.Folds:
			sources = append(sources, merge.Sources...)
		case ast.Refused:
			// Point at the node under the anchors, tags and aliases, as the tree decoder does:
			// "<<: *a" where a is "1" fails at the 1.
			offender := ast.Unwrap(merge.Offender)
			if offender == nil {
				offender = merge.Offender
			}

			return nil, yamlerrors.NewUnexpectedNodeType(offender.Type(), ast.MappingType, offender.GetToken())
		default:
			name, kind := f.tokener.keyName(entry.Key)
			one := treeEntry{name: name, value: entry.Value, kind: kind, at: entry.Key.GetToken()}
			at := f.at(name)
			if at < 0 {
				f.entries = append(f.entries, one)

				continue
			}
			if !merged {
				// The parse allowed this repeat: keep the first entry with the name.
				// RefuseDuplicateKeys rejected any other repeat above.
				// The tokens parse under WithJSONCompatible, which records every pair of keys that write one member,
				// so the names here match the parse's record.
				continue
			}
			first := keyRecord{name: f.entries[at].name, kind: f.entries[at].kind, at: entryAt(f.entries[at])}
			if err := f.tokener.mergeClash(first, keyRecord{name: name, kind: kind, at: entryAt(one)}); err != nil {
				return nil, err
			}
		}
	}

	return sources, nil
}

// standsForAKey reports whether the node at the cursor is a mapping key, or is inside the anchor or the "?" of one.
// For the second case, it looks for a wrapper mark that enterKey opened and closeKey has not closed:
// the walk sets IsKey only on the outermost node of a key, and enters the tag of "&a !!merge <<" with IsKey false.
func (t *jsonTokener) standsForAKey(at parser.Cursor) bool {
	if at.IsKey() {
		return true
	}

	n := len(t.keys)

	return n > 0 && t.keys[n-1].depth < at.Depth()
}

// enterKey emits a mapping key, or opens the wrapper around one.
//
// The walk passes a "?", an anchor and a tag before it parses the node under them, so enterKey cannot name the key yet.
// It holds back the tokens under the wrapper, and closeKey or closeTag names the key when the wrapper closes.
// A key is one token whatever it holds.
func (t *jsonTokener) enterKey(node ast.Node, at parser.Cursor) error {
	switch n := node.(type) {
	case *ast.MappingKeyNode, *ast.AnchorNode:
		t.keys = append(t.keys, tokenKeyMark{node: node, depth: at.Depth()})
		t.suppress++

		return nil
	case *ast.TagNode:
		t.openTag(n, true)

		return nil
	}

	if _, aliased := node.(*ast.AliasNode); aliased {
		// An alias names the entry as its anchored node would, written as a bare key.
		name, kind := t.wrappedKeyName(node)
		if t.countText(len(name), node.GetToken()) {
			t.emitKeyNamed(name, kind, astutils.NodeAt(node))
		}

		return t.skipped()
	}

	t.emitKey(node, astutils.NodeAt(node))

	return t.skipped()
}

// closeKey emits the key whose wrapper is node, and reports whether node was a key's wrapper.
func (t *jsonTokener) closeKey(node ast.Node, at parser.Cursor) bool {
	n := len(t.keys)
	if n == 0 || t.keys[n-1].depth != at.Depth() {
		return false
	}
	mark := t.keys[n-1]
	t.keys = t.keys[:n-1]
	t.suppress--
	if mark.merge {
		return true
	}

	name, kind := t.keyName(mark.node)
	if _, anchored := mark.node.(*ast.AnchorNode); anchored {
		// A tag under the anchor sets the name.
		// See wrappedKeyName.
		name, kind = t.wrappedKeyName(mark.node)
	}
	t.emitKeyNamed(name, kind, t.keyAt(mark.node, astutils.NodeAt(node)))

	return true
}

// keyAt returns the position of a key written inside a "?" or an anchor.
//
// It returns the position of the scalar that names the key, and not of the property in front of it:
// "&a k: v" names the entry "k", and points at the k.
// It returns the wrapper's own position when the wrapper has no node.
func (t *jsonTokener) keyAt(node ast.Node, wrapper token.Position) token.Position {
	inner := t.throughWrappers(node)
	if inner == nil {
		return wrapper
	}
	tk := inner.GetToken()
	if tk == nil {
		return wrapper
	}

	return tk.Position
}

// wrappedKeyName returns the name of a key written inside a "?", an anchor or an alias, and its kind.
//
// A property in front of a key does not change its name,
// so the scalar under it takes the canonical name [astutils.KeyText] gives a bare key:
//
//	1e3: x                  names the entry 1000.0
//	? 1e3                   names it 1000.0
//	!!float 1e3: x          names it 1000.0
//	&a 1e3: x               names it 1000.0
//	a: &a1 1e3 / *a1 : v    names it 1000.0
//
// Do not read the name from the value, which keeps the digits of the source:
// the last two rows would name the entry 1e3, and one float would have two names in one document.
// Only a float shows the difference, because an integer, a null and a boolean never keep the source text.
// [TestJSONTokensSpellAKeyAsToJSONDoes] pins every row above.
//
// A tag under the anchor sets the value, and [jsonTokener.taggedValue] reads it:
// "&a !!float 1e3: x" names the entry 1000.0, and "&a !!timestamp 2001-12-14: x" names it 2001-12-14T00:00:00Z.
// scalarToken would ignore the tag, and name the keys 1000 and 2001-12-14.
func (t *jsonTokener) wrappedKeyName(node ast.Node) (string, token.KeyKind) {
	inner := t.throughWrappers(node)
	if inner == nil {
		return "null", token.KeyNull
	}
	if tag, isTag := inner.(*ast.TagNode); isTag {
		// The parser's duplicate check also calls ast.TaggedKeyName, so the JSON name and the key's identity agree:
		// "!!float -0.0" is "0.0", as "-0.0" is.
		// Formatting the value gives "-0.0",
		// and "!!float -0.0" beside "0.0" is then rejected as a repeat under a name the JSON does not hold.
		if name, kind, named := ast.TaggedKeyName(tag); named {
			return name, kind
		}
		if resolved, ok := t.taggedValue(tag, true); ok {
			return resolved.name(), token.KeyOther
		}
	}

	return keyText(inner)
}

// throughWrappers returns the node under a key's "?", anchors and aliases.
func (t *jsonTokener) throughWrappers(node ast.Node) ast.Node {
	switch n := node.(type) {
	case *ast.MappingKeyNode:
		return t.throughWrappers(n.Value)
	case *ast.AnchorNode:
		return t.throughWrappers(n.Value)
	case *ast.AliasNode:
		target, err := t.aliasTarget(n)
		if err != nil {
			t.fail(err)

			return nil
		}

		return t.throughWrappers(target)
	default:
		return node
	}
}

// openTag records an open tag, and holds back the node under it when the tag sets the value.
//
// A tag naming a scalar type is read from the text of its scalar:
// "!!str 1" gives the string "1", and "!!int \"3\"" the number 3.
// The node under it emits no token of its own.
// Every other tag, such as !!seq, !!map, !!set, !!omap, !!merge or one the document defines,
// holds its node back only until the first token: see tokenTagMark.peeking.
// A collection then writes itself.
// On a mapping key, every tag holds its node back, because closeTag names the key.
func (t *jsonTokener) openTag(n *ast.TagNode, key bool) {
	scalarType := codecutils.NamesScalarType(n.URI)
	mark := tokenTagMark{at: t.count, key: key, suppressed: true, peeking: !key && !scalarType}
	t.tags = append(t.tags, mark)
	if codecutils.NamesOrderedMap(n.URI) && !key {
		// checkOrderedMaps checks the tokens of the tagged node as they are emitted,
		// and closeOrderedMap ends the check.
		t.omaps = append(t.omaps, omapMark{node: n})
	}
	t.suppress++
	if mark.peeking {
		t.peek = len(t.tags) - 1
	}
}

// isEmptyNode reports whether n, under its anchors and tags,
// is nil or a null with no text of its own, such as the value of "a: !!omap".
func isEmptyNode(n ast.Node) bool {
	switch nn := ast.Unwrap(n).(type) {
	case nil:
		return true
	case *ast.NullNode:
		return nn.GetToken() == nil || nn.GetToken().Type == token.ImplicitNullType
	default:
		return false
	}
}

// closeOrderedMap ends an "!!omap", whose sequence has been emitted as written.
// It writes a null for a tag on the empty node,
// and records an error for a node that is not a sequence or that repeats a key.
func (t *jsonTokener) closeOrderedMap(n *ast.TagNode) {
	mark := t.omaps[len(t.omaps)-1]
	t.omaps = t.omaps[:len(t.omaps)-1]

	if !mark.started {
		if isEmptyNode(n.Value) {
			// "a: !!omap" tags the empty node, which every decoder reads as null, like "a: !!seq" and "a: !!map".
			// The walk passed nothing under the tag, so write the null here.
			t.emit(JSONToken{Kind: JSONNull, At: n.GetToken().Position})

			return
		}
		at := n.GetToken()
		if n.Value != nil {
			at = n.Value.GetToken()
		}
		t.fail(yamlerrors.NewSyntax("!!omap names a sequence of one-entry mappings", at))

		return
	}

	seq, _ := ast.Unwrap(n.Value).(*ast.SequenceNode)
	if err := astutils.RefuseOrderedMapDuplicates(seq); err != nil {
		t.fail(err)
	}
}

// emitOrderedMapTree emits an "!!omap" from the tree, as the sequence of one-entry mappings it is written as.
// See omapMark.
//
// It checks the nodes for the shape omapMark checks in the tokens.
// The nodes of the tree are retained, so it can read their children, unlike those of a walked node.
// It finds a repeated key in the parser's record on the sequence, as closeOrderedMap does.
func (t *jsonTokener) emitOrderedMapTree(n *ast.TagNode, at token.Position) {
	if isEmptyNode(t.throughWrappers(n.Value)) {
		// The empty node under "!!omap" is null, as in closeOrderedMap.
		t.emit(JSONToken{Kind: JSONNull, At: at})

		return
	}
	seq, isSeq := t.throughWrappers(n.Value).(*ast.SequenceNode)
	if !isSeq {
		t.fail(astutils.NotAnOrderedMap(n.Value))

		return
	}
	// Each element must hold one member, counting those its "<<" brings in, as in Decoder.orderedMapOf:
	// "{<<: *b}" is one entry when b holds one key.
	for _, entry := range seq.Values {
		one, isOne := t.throughWrappers(entry).(*ast.MappingNode)
		if !isOne {
			t.fail(astutils.NotAnOrderedMap(n.Value))

			return
		}
		entries, ok := t.treeEntries(one)
		if !ok {
			return
		}
		if len(entries) != 1 {
			t.fail(astutils.NotAnOrderedMap(n.Value))

			return
		}
	}
	if err := astutils.RefuseOrderedMapDuplicates(seq); err != nil {
		t.fail(err)

		return
	}

	t.open(JSONArrayStart, at)
	for _, entry := range seq.Values {
		t.emitTree(entry, at)
	}
	t.close(JSONArrayEnd, at)
}

// collectMerge reads the value of a "<<", and yields none of it.
//
// The value is a mapping, an alias to one, or a sequence of those, as for [ast.MergeOf].
// collectMerge reads it one node at a time, because the walk passes the entries of a mapping one by one.
//
// closeMapping emits the merged entries at the end of the mapping, once the mapping's own keys are known:
// an own key takes precedence over a merged one, whatever their order in the document.
func (t *jsonTokener) collectMerge(node ast.Node, at parser.Cursor) error {
	frame := t.frame()

	switch n := node.(type) {
	case *ast.SequenceNode:
		if frame.mergeSeq >= 0 {
			// A sequence inside the sequence of merge sources is an error:
			// "<<" takes only mappings, and the walk would pass the entries of both sequences as one.
			t.failMerge(frame, yamlerrors.NewUnexpectedNodeType(n.Type(), ast.MappingType, n.GetToken()))

			return t.halted()
		}
		// "<<: [*a, *b]" merges each in turn, earliest first, so mergeValue
		// stays set until the sequence closes.
		frame.mergeSeq = at.Depth()

		return nil
	case *ast.AliasNode:
		inSeq := frame.mergeSeq >= 0
		if !inSeq {
			frame.mergeValue = false
		}
		if t.countMerges(n, true) {
			t.mergeFromTree(n, inSeq, astutils.NodeAt(n))
		}

		return t.skipped()
	case *ast.AnchorNode, *ast.TagNode:
		// In "<<: &a {x: 1}" and "<<: !!map {x: 1}", the walk passes the property before the node under it.
		// Keep the value whole, and merge it from the tree at its Leave.
		t.keptMerge, t.keptMergeDepth = true, at.Depth()

		return parser.ErrKeepNode
	case *ast.MappingNode:
		// "<<: {a: 1}" merges a mapping written in place.
		// The walk passes its entries one at a time and the tree holds none of them, so collect its tokens.
		if frame.mergeSeq < 0 {
			frame.mergeValue = false
		}
		t.inPlace = append(t.inPlace, inPlaceSource{held: t.buffer, depth: at.Depth()})
		t.buffer = new([]JSONToken)
		t.open(JSONObjectStart, astutils.NodeAt(n))
		t.pushMap(nil)

		return nil
	default:
		t.failMerge(frame, yamlerrors.NewUnexpectedNodeType(node.Type(), ast.MappingType, node.GetToken()))

		return t.halted()
	}
}

// mergeFromTree collects the mappings that a "<<" merges from node, and reads them from the tree.
// node is the value of the "<<", or an element of its sequence:
// an alias, or a node under a tag or an anchor that collectMerge kept whole.
// inSeq marks an element of a merge sequence, which must be a mapping.
//
// It validates the tags with mergeTagError, as the decoder does.
// For a node that is not a mapping, the error gives that node's own type and position:
// "<<: *a" where a is "1" fails at the 1.
func (t *jsonTokener) mergeFromTree(node ast.Node, inSeq bool, at token.Position) {
	frame := t.frame()
	if err := mergeTagError(node, func(n *ast.AliasNode) ast.Node { return n.Target }); err != nil {
		t.failMerge(frame, err)

		return
	}

	held := len(t.expanding)
	defer func() { t.expanding = t.expanding[:held] }()
	for {
		switch n := node.(type) {
		case *ast.AnchorNode:
			node = n.Value

			continue
		case *ast.TagNode:
			node = n.Value

			continue
		case *ast.AliasNode:
			target, err := t.aliasTarget(n)
			if err != nil {
				t.fail(err)

				return
			}
			t.expand(n)
			node = target

			continue
		}

		break
	}

	switch n := node.(type) {
	case *ast.MappingNode:
		t.collectRun(func() []treeEntry { return t.emitTreeMapping(n, at) })
	case *ast.SequenceNode:
		if inSeq {
			t.failMerge(frame, yamlerrors.NewUnexpectedNodeType(n.Type(), ast.MappingType, n.GetToken()))

			return
		}
		for _, one := range n.Values {
			t.mergeFromTree(one, true, at)
			if t.stopped {
				return
			}
		}
	case nil:
		t.failMerge(frame, yamlerrors.NewUnexpectedNodeType(ast.NullType, ast.MappingType, nil))
	default:
		t.failMerge(frame, yamlerrors.NewUnexpectedNodeType(n.Type(), ast.MappingType, n.GetToken()))
	}
}

// failMerge records err, the error of a "<<" value.
// When the mapping repeats a key, it records the error of the repeat instead.
func (t *jsonTokener) failMerge(frame *tokenMapFrame, err error) {
	if frame.node != nil {
		if repeat := astutils.RefuseDuplicateKeys(frame.node); repeat != nil {
			err = repeat
		}
	}
	t.fail(err)
}

// collectRun calls write, collects the tokens it emits, and adds them as one source to the mapping that holds the "<<".
//
// write returns the entries of the object it wrote, and collectRun records the kinds of their keys.
func (t *jsonTokener) collectRun(write func() []treeEntry) {
	owner := len(t.maps) - 1
	held := t.buffer
	t.buffer = new([]JSONToken)

	entries := write()

	run := *t.buffer
	t.buffer = held
	if owner >= 0 && !t.stopped {
		keys := make([]keyRecord, len(entries))
		for i, e := range entries {
			keys[i] = keyRecord{name: e.name, kind: e.kind, at: entryAt(e)}
		}
		t.maps[owner].sources = append(t.maps[owner].sources, mergeRun{tokens: run, keys: keys})
	}
}

// closeMapping emits the entries brought in by the mapping's "<<" entries, and closes the mapping.
//
// It leaves out a merged key that the mapping writes itself, or that an earlier merge wrote.
// It reads the runs in the order they were collected, so the first run to write a name keeps it.
//
// A merged key with the name of a held key of another kind,
// such as "1" against 1, stops the conversion with the error mergeClash returns.
func (t *jsonTokener) closeMapping(at parser.Closing, end *token.Token) {
	if f := &t.maps[len(t.maps)-1]; f.hasPending {
		// This key's value never began.
		// Every entry has a value, a null at least, so this only keeps the tokens in order if that changes.
		f.hasPending = false
		t.emit(f.pending)
	}
	frame := t.maps[len(t.maps)-1]
	// The slot keeps only the brought slice, which pushMap reuses: a run left here would live as long as the walk.
	t.maps[len(t.maps)-1] = tokenMapFrame{brought: frame.brought}
	t.maps = t.maps[:len(t.maps)-1]

	if n := len(t.inPlace); n > 0 && at.Depth() == t.inPlace[n-1].depth {
		t.closeInPlace(frame, end)

		return
	}

	var (
		index codecutils.NameIndex
		held  codecutils.NameIndex
	)
	brought := func(name string) bool {
		return index.Holds(len(frame.brought), func(i int) string { return frame.brought[i] }, name)
	}
	heldAt := func(i int) string { return t.written[frame.keyBase+i].name }
	err := merges.Fold(frame.sources, func(one mergeRun) ([]mergeRun, error) {
		var (
			run     = one.tokens
			keys    = one.keys
			ofRun   codecutils.NameIndex
			keyAtOf = func(i int) string { return keys[i].name }
		)
		for _, member := range mergedMembers(run) {
			merged := keyRecord{name: member.key, kind: token.KeyString, at: run[member.from].At}
			if i := ofRun.Index(len(keys), keyAtOf, member.key); i >= 0 {
				// In a run written from the tree, every key has the position of the alias.
				// The record holds the key's own position.
				merged = keys[i]
			}
			// An own key takes precedence over a merged one whatever their order in the document,
			// and an earlier merge over a later one.
			// at.HoldsKey checks the first rule in the keys the parse recorded.
			// brought checks the second, because the parse records no merged key.
			if at.HoldsKey(member.key) || brought(member.key) {
				if i := held.Index(len(t.written)-frame.keyBase, heldAt, member.key); i >= 0 {
					if err := t.mergeClash(t.written[frame.keyBase+i], merged); err != nil {
						return nil, err
					}
				}

				continue
			}
			frame.brought = append(frame.brought, member.key)
			t.written = append(t.written, merged)
			for _, tok := range run[member.from:member.to] {
				t.emit(tok)
			}
		}

		return one.sources, nil
	})
	if err != nil {
		t.fail(err)
		t.written = t.written[:frame.keyBase]

		return
	}
	t.written = t.written[:frame.keyBase]

	t.close(JSONObjectEnd, t.closeAt(end))
}

// closeInPlace ends a "<<" source written in place.
// It stores the tokens of its own entries, and its sources beside them, for the mapping it merges into.
// Writing the sources here would copy them again at each closing brace.
func (t *jsonTokener) closeInPlace(frame tokenMapFrame, end *token.Token) {
	keys := slices.Clone(t.written[frame.keyBase:])
	t.written = t.written[:frame.keyBase]
	t.close(JSONObjectEnd, t.closeAt(end))

	source := t.inPlace[len(t.inPlace)-1]
	t.inPlace = t.inPlace[:len(t.inPlace)-1]
	t.countMerged(1 + frame.entries)
	run := mergeRun{tokens: *t.buffer, keys: keys, sources: frame.sources}
	t.buffer = source.held
	if owner := t.frame(); owner != nil && !t.stopped {
		owner.sources = append(owner.sources, run)
	}
}

// mergeRun holds the tokens of the entries a merge source writes itself, and the records of their keys.
// For a source written in place, sources holds the sources it merges in turn.
type mergeRun struct {
	tokens  []JSONToken
	keys    []keyRecord
	sources []mergeRun
}

// inPlaceSource records a "<<" source written in place while its tokens are collected.
// held is the buffer it replaced, and depth its depth in the document.
type inPlaceSource struct {
	held  *[]JSONToken
	depth int
}

// jsonTokenMember locates one member of a collected run.
// key is the member's name, and from:to the range of its key and value tokens in the run.
type jsonTokenMember struct {
	key      string
	from, to int
}

// mergedMembers returns the members of the object held by run.
//
// The run opens with a [JSONObjectStart] and closes with the matching [JSONObjectEnd].
// mergedMembers returns only the members at that level, and not those of a nested object.
func mergedMembers(run []JSONToken) []jsonTokenMember {
	if len(run) < 2 || run[0].Kind != JSONObjectStart {
		return nil
	}

	var (
		members []jsonTokenMember
		open    int
	)
	for i := 1; i < len(run)-1; i++ {
		if open == 0 && run[i].Kind == JSONKey {
			member := jsonTokenMember{key: run[i].Value, from: i}
			i++
			member.to = valueEnd(run, i)
			i = member.to - 1
			members = append(members, member)

			continue
		}
		switch run[i].Kind {
		case JSONObjectStart, JSONArrayStart:
			open++
		case JSONObjectEnd, JSONArrayEnd:
			open--
		default:
			// nothing to do
		}
	}

	return members
}

// valueEnd returns the index just past the value that begins at from.
func valueEnd(run []JSONToken, from int) int {
	var open int
	for i := from; i < len(run); i++ {
		switch run[i].Kind {
		case JSONObjectStart, JSONArrayStart:
			open++
		case JSONObjectEnd, JSONArrayEnd:
			open--
			if open == 0 {
				return i + 1
			}
		default:
			if open == 0 {
				return i + 1
			}
		}
	}

	return len(run)
}
