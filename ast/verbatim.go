// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

// Written is one stretch of a rendering, passed to the [WithTransform] function before it is written.
//
// The stretches make up the whole rendering, so a function that writes every Text unchanged changes nothing.
type Written struct {
	// Text is the stretch about to be written.
	Text []byte
	// Node is the node the renderer is writing,
	// or nil for the source between two nodes, such as the indentation or a "---".
	Node Node
	// Token is the token that holds Text.
	// It is nil for the space before a token, and for text the renderer laid out for a node that is not in the source.
	Token *token.Token
	// FromSource is true when Text is the document's own bytes. It is false for
	// a node a caller inserted, which the renderer lays out.
	FromSource bool
	// Key is true when the stretch is part of a mapping's key.
	// The node does not record whether it is a key or a value, so the renderer sets Key.
	Key bool
}

// Trimmed returns Text without the run of spaces and line breaks at its end.
//
// A token's text includes the blanks up to the next token.
// A transform that wraps text, such as a colorizer, must leave those blanks out,
// or the wrapping runs past the end of the line.
//
// Do not rebuild the document from trimmed text: Trimmed also cuts the line break that ends a block scalar's body.
func (s Written) Trimmed() []byte {
	end := len(s.Text)
	for end > 0 {
		switch s.Text[end-1] {
		case ' ', '\t', '\n', '\r':
			end--
		default:
			return s.Text[:end]
		}
	}

	return s.Text[:0]
}

// Filler returns what Trimmed cut: the spaces and line breaks between this
// stretch's text and the next.
func (s Written) Filler() []byte {
	return s.Text[len(s.Trimmed()):]
}

// TransformFunc writes one stretch of a rendering.
//
// A function that writes s.Text unchanged gives the plain rendering. Writing
// anything else transforms it: [github.com/go-openapi/go-yaml/transform/colorize]
// wraps the text of a node in escapes and passes everything else through.
type TransformFunc func(w io.Writer, s Written) error

// WithTransform passes each stretch of a rendering to fn instead of writing it.
//
// It applies only to [Renderer.Verbatim] and [Renderer.VerbatimFile].
// [Renderer.Render] builds its text before it places any of it, so it has no stretch to pass.
func WithTransform(fn TransformFunc) RenderOption {
	return func(r *Renderer) { r.transform = fn }
}

// WithSource gives a renderer the document a tree was parsed from.
// [Renderer.Verbatim] copies that document back out.
//
// Without a source, the renderer lays a tree out by its depth.
// With one, Verbatim writes the document back as it was written.
//
// src must be the document the tree was parsed from.
// A token records its offsets but not its document, so the renderer cannot detect a node from another document.
// It returns [ErrNotInSource] when a token reaches past the end of src.
// Otherwise it reads the node as a part of src, and the edit is lost with no error.
//
// To use a node from another parse, put a [Clone] of it in the tree:
// a clone has no offsets, and the renderer lays it out.
func WithSource(src []byte) RenderOption {
	return func(r *Renderer) { r.src = src }
}

// extent is the stretch of source a node covers, from the start of its first token to the end of its last.
//
// A node does not record its extent, and [Node.GetToken] does not give it:
// the token of a block mapping is the ":" of its first entry, which comes after the first key.
// So sourceExtent computes the union of the extents of the tokens under the node.
type extent struct{ from, to int }

var noExtent = extent{from: -1, to: -1}

func (e extent) found() bool { return e.from >= 0 }

func (e extent) union(other extent) extent {
	if !other.found() {
		return e
	}
	if !e.found() {
		return other
	}
	if other.from < e.from {
		e.from = other.from
	}
	if other.to > e.to {
		e.to = other.to
	}

	return e
}

// fits reports whether e lies within the first size bytes of a source.
// The copy indexes the source at a token's offsets, so a token from another, longer document would make it panic.
func (e extent) fits(size int) bool { return e.to <= size }

// sourceExtent returns the extent of n in the document it was parsed from.
// It returns noExtent for a built node: the parser chooses the position of a synthetic token, which addresses no text.
func sourceExtent(n Node) extent {
	if n == nil {
		return noExtent
	}

	out := noExtent
	walkSourceTokens(n, func(tk *token.Token) {
		out = out.union(extent{from: tk.Position.Offset(), to: tk.EndOffset()})
	})

	return out
}

// walkSourceTokens calls fn with the tokens under n that were cut from a document, in document order.
//
// The parse builds nodes in the order the scanner cuts tokens, so a descent follows the document.
// The descent must not read the token of a block collection, which is a delimiter from inside it.
// It must not read a token the parser made up either, because its position is not in document order:
// the implicit null of an anchored empty node points back at the "&" that opened it.
//
// It does not reach every token.
// The comments are beside a node and not in the descent, and the copy writes them with the token that follows them:
// the extents tile the document, so nothing between two of them is lost.
func walkSourceTokens(n Node, fn func(*token.Token)) {
	if n == nil {
		return
	}

	hand := func(tk *token.Token) {
		if tk != nil && tk.FromSource() {
			fn(tk)
		}
	}

	switch v := n.(type) {
	case *DocumentNode:
		hand(v.Start)
		walkSourceTokens(v.Body, fn)
		hand(v.End)
	case *MappingNode:
		// Only a flow mapping has brackets of its own.
		// The Start of a block mapping is the ":" of its first entry, which the entry passes itself.
		if v.IsFlowStyle {
			hand(v.Start)
		}
		for _, entry := range v.Values {
			walkSourceTokens(entry, fn)
		}
		if v.IsFlowStyle {
			hand(v.TrailingComma)
			hand(v.End)
		}
	case *MappingValueNode:
		hand(v.CollectEntry)
		walkSourceTokens(v.Key, fn)
		if v.Start != nil && v.Start.Type == token.MappingValueType {
			// An entry written with no ':', as in "{&a1 x}" or "? []: x", holds its key's first token in Start.
			// The key has already passed that token, and passing it again would break the document order.
			hand(v.Start)
		}
		walkSourceTokens(v.Value, fn)
	case *MappingKeyNode:
		hand(v.Start)
		walkSourceTokens(v.Value, fn)
	case *SequenceNode:
		if v.IsFlowStyle {
			hand(v.Start)
		}
		// Without parser.WithComments the parse records no Entries, so the loop below passes no "-".
		// The values may have no token either: "-" over nothing is a sequence of one implicit null.
		// The sequence would then cover no text, and writeInPlaceOf would lay it out as an inserted node.
		// So pass its first "-" here.
		if !v.IsFlowStyle && len(v.Entries) == 0 && len(v.Values) > 0 {
			hand(v.Start)
		}
		for i, value := range v.Values {
			// A block entry's Start is its '-'. A flow value follows a ',', except the first.
			if v.IsFlowStyle {
				hand(commaBefore(v, i))
			} else if entry := entryFor(v, i); entry != nil {
				hand(entry.Start)
			}
			walkSourceTokens(value, fn)
		}
		if v.IsFlowStyle {
			hand(v.TrailingComma)
			hand(v.End)
		}
	case *AnchorNode:
		hand(v.Start)
		walkSourceTokens(v.Name, fn)
		walkSourceTokens(v.Value, fn)
	case *AliasNode:
		hand(v.Start)
		walkSourceTokens(v.Value, fn)
	case *TagNode:
		hand(v.Start)
		walkSourceTokens(v.Value, fn)
	case *LiteralNode:
		hand(v.Start)
		walkSourceTokens(v.Value, fn)
	case *DirectiveNode:
		hand(v.Start)
		walkSourceTokens(v.Name, fn)
		for _, value := range v.Values {
			walkSourceTokens(value, fn)
		}
	default:
		hand(n.GetToken())
	}
}

// verbatimWriter copies the source forward, never back.
type verbatimWriter struct {
	w   io.Writer
	fn  TransformFunc
	src []byte
	// cursor is the offset the copy of the source has reached.
	cursor int
	// atLineStart is true when the last byte written was a line break.
	// An inserted entry starts on its own line, and the entry before it may already have ended one.
	atLineStart bool
	// keys counts the mapping keys being written, since a key may hold a
	// collection whose entries have keys of their own.
	keys int
	// pending holds the tokens the descent writes after the node it is in, innermost last:
	// the ':' of an entry while it writes the key, and the '}' or ']' of a flow collection while it writes the entries.
	// A comment of the node may come after one of them, as in "hr: # c", or "{a: []}" over "# c".
	// Without pending, writing that comment would copy the token as filler, and a transform would not see the token.
	// See writePendingBefore.
	pending []pendingToken
	// flow counts the flow collections being written.
	// A mapping inside one without braces of its own is a pair of a flow sequence, as in "[a: b]".
	// It takes an inserted entry the way a flow mapping does.
	flow int
	// dropping is true when the writer has written a replacement node
	// and the copy has not passed the replaced text yet.
	// See take.
	dropping bool
	// edits holds the comment edits the copy has not reached yet, in source order.
	// applyEdits removes each one from the front as it applies it.
	edits []pendingComment
	// above holds the comments a caller added that the descent writes above their node,
	// because they do not go on the node's own line.
	// It is empty for a rendering that adds nothing, so writeComments can return at once when there is no transform.
	above map[*CommentNode]bool
	// hoisted holds the comments a caller added beside a block scalar in a group of more than one line.
	// Its key is the node that opens the header's line, and the descent writes the comments above that node.
	// See collectEdits.
	hoisted map[Node][]*CommentNode
	// roots holds the nodes being written, and held the offsets of their comments.
	// holdsComment builds held at most once, when settleGap reads a gap that holds the text of a removed node.
	// A rendering that removes nothing never builds it.
	roots []Node
	held  map[int]bool
	// dashes records whether the tree holds a block sequence with no entries recorded:
	// 1 if it does, -1 if it does not, and 0 until untrackedDashes first runs.
	// See verbatimWriter.holdsText.
	dashes int8
	err    error
}

// upTo writes the source from where the last write stopped to end.
//
// It writes everything between two tokens with the second one:
// the indentation, the comments, a flow collection's commas, a "---".
// The extents tile the document, so copying forward to each token's end copies all of it.
func (vw *verbatimWriter) upTo(end int) {
	if vw.err != nil {
		return
	}
	if end > len(vw.src) {
		end = len(vw.src)
	}
	if vw.cursor < 0 {
		vw.cursor = 0
	}
	vw.applyEdits(end)
	if vw.removalAt(end) && opensItsLine(vw.src, end) {
		// A comment to remove starts at end, alone on its line, and skipComment cuts that line from its start.
		// So stop the copy before the line's indentation.
		// Otherwise the indentation stays when the comment follows an empty block scalar, whose content holds no text:
		// "  - a: >4" over "  # c7" over "  - b: 1" gives "    - b: 1".
		if start := vw.startOfLine(end); start >= vw.cursor {
			end = start
		}
	}
	if end <= vw.cursor {
		return
	}

	written := vw.take(end)
	vw.hand(Written{Text: written, FromSource: true})
}

// settleGap leaves out of the copy the lines between the cursor and end that hold the text of a removed node.
//
// The source between two tokens of the tree is usually layout: spacing, comments, a flow collection's commas.
// A node removed from the tree leaves its text there, and copying the whole stretch would write the node back.
// settleGap reads the stretch line by line:
//
//   - on the cursor's line, it drops the text after the last token written and keeps the line break;
//   - it drops a line that holds text, and a line that holds only a comment missing from the tree,
//     such as the comment above a removed entry;
//   - it drops a blank line after a dropped line, so the gap above the next entry stays
//     and the gap of the removed entry does not;
//   - it keeps the text before end on its line, which is the indentation of the token to write.
//
// A stretch with no line break holds a node removed from inside a line, such as an entry of a flow collection.
// No line can be left out for it, so settleGap sets [ErrRemove].
func (vw *verbatimWriter) settleGap(end int) {
	if vw.err != nil || vw.dropping || end <= vw.cursor || end > len(vw.src) ||
		!vw.holdsNodeText(vw.cursor, end) {
		return
	}

	from := vw.cursor
	if indexBreak(vw.src, from, end) < 0 {
		vw.err = fmt.Errorf("%w: %q shares a line with what the tree still holds",
			ErrRemove, strings.TrimSpace(string(vw.src[from:end])))

		return
	}

	var drops []extent
	var dropped bool
LOOP:
	for at := from; at < end; {
		brk := indexBreak(vw.src, at, end)
		next := end

		switch {
		case brk >= 0:
			next = brk + 1
			if vw.src[brk] == '\r' && next < end && vw.src[next] == '\n' {
				next++
			}
		case end < len(vw.src):
			// The line of the token about to be written.
			break LOOP
		default:
			brk = end
		}

		switch {
		case at == from && from > 0 && !isBreak(vw.src[from-1]):
			// The rest of the line that holds the last token written.
			if vw.holdsText(at, brk) {
				drops = append(drops, extent{from: at, to: brk})
			}
			dropped = false
		case isBlank(vw.src[at:brk]) || isDocumentEnd(vw.src[at:brk]):
			// A "..." with no node ends an empty stream, or the document before it.
			// It goes with a removed document the same way.
			if dropped {
				drops = append(drops, extent{from: at, to: next})
			}
		case vw.holdsText(at, brk) || !vw.holdsComment(at, brk):
			drops = append(drops, extent{from: at, to: next})
			dropped = true
		default:
			dropped = false
		}
		at = next
	}

	for _, drop := range drops {
		vw.upTo(drop.from)
		vw.cursor = max(vw.cursor, drop.to)
	}
}

// refuseMoved sets [ErrMove] when the copy has already passed the whole of n.
// n is an entry, a document, or the node in place of a key or a value.
// The tree either put it after something the document wrote below it, or holds it twice.
//
// The copy only runs forward.
// Without this check it would skip the node silently, and swapping two entries would write the document unchanged.
//
// A node that the copy has passed only in part is not a move.
// An inserted flow entry leaves the cursor on the next key, past the comma that the next entry starts with.
// An entry whose value the tree also holds elsewhere still has its key ahead,
// and refuseMoved rejects that value when writeInPlaceOf reaches it.
func (vw *verbatimWriter) refuseMoved(n Node, span extent) {
	if vw.err != nil || span.to > vw.cursor {
		return
	}

	var line int
	if tk := n.GetToken(); tk != nil {
		line = int(tk.Position.Line)
	}
	vw.err = fmt.Errorf("%w: the %T on line %d comes after text the document wrote below it; put an ast.Clone of it there instead",
		ErrMove, n, line)
}

// holdsComment reports whether the tree holds the comment on the line from..to.
func (vw *verbatimWriter) holdsComment(from, to int) bool {
	at := from
	for at < to && (vw.src[at] == ' ' || vw.src[at] == '\t') {
		at++
	}
	if at+byteOrderMarkLen <= to && afterByteOrderMark(vw.src, at+byteOrderMarkLen) {
		at += byteOrderMarkLen
	}

	if vw.held == nil {
		vw.held = make(map[int]bool)
		for _, root := range vw.roots {
			eachNode(root, func(n Node) {
				eachCommentGroup(n, func(group *CommentGroupNode, _ bool) {
					for _, comment := range group.Comments {
						if tk := comment.Token; tk != nil && tk.FromSource() {
							vw.held[tk.Position.Offset()] = true
						}
					}
				})
			})
		}
	}

	return vw.held[at]
}

// holdsText reports whether src[from:to] holds anything but spacing, commas, comments and byte order marks.
func holdsText(src []byte, from, to int) bool {
	return textIn(src, from, to, false)
}

// holdsText calls the function holdsText, and then ignores a "-" that the tree does not record.
//
// A parse without parser.WithComments builds no SequenceNode.Entries,
// so the descent passes no "-", and the copy writes each one as the layout before its value.
// In such a tree, a "-" followed by a blank, a break or the end is layout.
// Reading it as the text of a removed entry would fail with ErrRemove on "- a" at the start of a document,
// and would drop the dash of "-" over "  x", which then reads back as "x".
// The value of a removed entry is still text, and its line is still left out.
func (vw *verbatimWriter) holdsText(from, to int) bool {
	if !holdsText(vw.src, from, to) {
		return false
	}

	return textIn(vw.src, from, to, vw.untrackedDashes())
}

// holdsNodeText reports whether src[from:to] holds the text of a removed node.
// settleGap reads the stretch only when it does.
//
// A "..." at the start of a line closes a document and is not the text of a node.
// The tree has no node for one after a comment in a stream that holds nothing else, or after an empty document.
// Reading it as the text of a removed node would make settleGap process a stretch no caller changed.
// A parse without parser.WithComments keeps no comment in its tree,
// so the copy would then lose all of "# comment" over "...".
// A removed document still leaves text of its own.
func (vw *verbatimWriter) holdsNodeText(from, to int) bool {
	for at := from; at < to; {
		end := to
		if brk := indexBreak(vw.src, at, to); brk >= 0 {
			end = brk
		}
		marker := (at == 0 || isBreak(vw.src[at-1])) && isDocumentEnd(vw.src[at:end])
		if !marker && vw.holdsText(at, end) {
			return true
		}
		if end == to {
			break
		}
		at = afterBreak(vw.src, end)
	}

	return false
}

// untrackedDashes reports whether the tree holds a parsed block sequence that records no entries.
// It computes the answer once, the first time a stretch holds text.
func (vw *verbatimWriter) untrackedDashes() bool {
	if vw.dashes == 0 {
		vw.dashes = -1
		for _, root := range vw.roots {
			eachNode(root, func(n Node) {
				// Test the first "-" to tell whether the sequence was parsed, and not the values,
				// which may have no token: "&a" over "-" is a sequence of one null.
				s, ok := n.(*SequenceNode)
				if ok && !s.IsFlowStyle && len(s.Values) > 0 && len(s.Entries) == 0 &&
					s.Start != nil && s.Start.FromSource() {
					vw.dashes = 1
				}
			})
		}
	}

	return vw.dashes > 0
}

// textIn reports whether src[from:to] holds text.
// With dashes set, it reads a "-" followed by a blank, a break or the end as layout.
func textIn(src []byte, from, to int, dashes bool) bool {
	for i := from; i < to; i++ {
		switch c := src[i]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ',':
		case dashes && c == '-' && (i+1 == to || isSpacing(src[i+1])):
		case c == '#' && (i == 0 || isSpacing(src[i-1]) || afterByteOrderMark(src, i)):
			for i+1 < to && !isBreak(src[i+1]) {
				i++
			}
		case c == 0xEF && i+2 < to && src[i+1] == 0xBB && src[i+2] == 0xBF:
			i += 2
		default:
			return true
		}
	}

	return false
}

const (
	// byteOrderMark is the UTF-8 encoding of U+FEFF.
	byteOrderMark    = "\xEF\xBB\xBF"
	byteOrderMarkLen = len(byteOrderMark)

	documentEndMarker = "..."
)

// afterByteOrderMark reports whether a byte order mark ends at the offset at.
// A comment may follow one directly, at the start of a stream or of a document.
func afterByteOrderMark(src []byte, at int) bool {
	return at >= byteOrderMarkLen && string(src[at-byteOrderMarkLen:at]) == byteOrderMark
}

// isDocumentEnd reports whether line is a "..." marker, followed only by spacing and a comment.
func isDocumentEnd(line []byte) bool {
	if !bytes.HasPrefix(line, []byte(documentEndMarker)) {
		return false
	}

	return !holdsText(line, len(documentEndMarker), len(line))
}

// indexBreak returns the offset of the first line break in src[from:to], or -1.
func indexBreak(src []byte, from, to int) int {
	for i := from; i < to; i++ {
		if isBreak(src[i]) {
			return i
		}
	}

	return -1
}

// isBlank reports whether line holds only spaces and tabs.
func isBlank(line []byte) bool {
	for _, c := range line {
		if c != ' ' && c != '\t' {
			return false
		}
	}

	return true
}

// flushEdits applies the edits the copy did not reach, then calls refuseUnwritten.
//
// When a document does not end in a line break, a comment added to its last node is anchored at the end of the source.
// applyEdits only applies an edit before the offset the copy goes to, so it skips that one.
// Without flushEdits, "- false" would lose the comment and "- false\n" would keep it.
func (vw *verbatimWriter) flushEdits() {
	if len(vw.edits) > 0 {
		vw.applyEdits(len(vw.src) + 1)
	}
	vw.refuseUnwritten()
}

// wroteWhole records that the depth renderer wrote n as text, outside a flow collection.
// n is a node that is not in the source.
//
// collectEdits lists the comments of n as added by a caller, for the descent to write,
// because a [Clone] or a node built by hand has no token cut from the source.
// The descent never reaches n, so refuseUnwritten would return an error for a comment that is already written:
// a clone of "[1, 2] # far" set as a value would fail with "# far was added to a node this rendering does not reach".
// Inside a flow collection, a line comment would hide the rest of the collection,
// as in "[a, c # cc, b]", so wroteWhole does nothing there and the error stays.
//
// It removes only the comments that text holds, so a comment the depth renderer left out still fails the rendering.
func (vw *verbatimWriter) wroteWhole(n Node, text string) {
	if vw.flow > 0 {
		return
	}
	written := func(comment *CommentNode) bool {
		return strings.Contains(text, comment.String())
	}
	eachNode(n, func(current Node) {
		if comments, ok := vw.hoisted[current]; ok && !slices.ContainsFunc(comments, func(c *CommentNode) bool { return !written(c) }) {
			delete(vw.hoisted, current)
		}
		eachCommentGroup(current, func(group *CommentGroupNode, _ bool) {
			for _, comment := range group.Comments {
				if written(comment) {
					delete(vw.above, comment)
				}
			}
		})
	})
}

// takeAddedFoot returns the comments a caller added to doc's FootComment,
// and removes them from the comments to write above their node.
//
// A foot comment goes below the body.
// Written as a head comment, as a mapping's FootComment is, "x" with "# added" would give "# added" over "x".
func (vw *verbatimWriter) takeAddedFoot(doc *DocumentNode) []*CommentNode {
	if doc.FootComment == nil {
		return nil
	}

	var added []*CommentNode
	for _, comment := range doc.FootComment.Comments {
		if tk := comment.GetToken(); (tk != nil && tk.FromSource()) || !vw.above[comment] {
			continue
		}
		delete(vw.above, comment)
		added = append(added, comment)
	}

	return added
}

// writeAddedFoot writes the comments a caller added to doc's FootComment, each on its own line.
// They go after the body and the foot comments the document wrote, and before any "...".
func (vw *verbatimWriter) writeAddedFoot(doc *DocumentNode, added []*CommentNode) {
	if len(added) == 0 || vw.err != nil {
		return
	}
	for _, comment := range doc.FootComment.Comments {
		if tk := comment.GetToken(); tk != nil && tk.FromSource() && !comment.Removed() {
			vw.upTo(tk.EndOffset())
		}
	}

	brk := vw.breakNear(vw.cursor)
	vw.upTo(vw.restOfLine())
	if !vw.atLineStart {
		vw.raw(brk)
	}
	for _, comment := range added {
		vw.raw(comment.String() + brk)
	}
}

// refuseUnwritten sets an error when the output is missing a comment a caller added.
//
// The descent writes a comment above its node when it reaches the node, and it does not reach every node:
// it skips a flow sequence's entries and a document's own body wrapper.
// Keep the error: dropping such a comment silently once hid four misplaced comments.
func (vw *verbatimWriter) refuseUnwritten() {
	if vw.err != nil {
		return
	}
	for comment := range vw.above {
		vw.err = fmt.Errorf("%s was added to a node this rendering does not reach", comment.String())

		return
	}
	for _, comments := range vw.hoisted {
		vw.err = fmt.Errorf("%s was added to a node this rendering does not reach", comments[0].String())

		return
	}
}

// applyEdits applies every comment edit between the cursor and end.
//
// A comment may be anywhere inside a node:
// between an explicit key and its ":", inside a flow collection, beside an anchor's name.
// So the descent has no single point at which to check a node for comments.
// The copy passes over every byte of the document in order, and applies each edit when it reaches its offset.
func (vw *verbatimWriter) applyEdits(end int) {
	for len(vw.edits) > 0 && vw.err == nil {
		pending := vw.edits[0]
		at := pending.at
		if at >= end {
			return
		}
		vw.edits = vw.edits[1:]
		if at < vw.cursor {
			continue
		}
		if pending.add {
			// A comment a caller put beside a node goes at the end of the line the node opens on.
			vw.upTo(at)
			vw.raw(" " + pending.comment.String())

			continue
		}
		switch pending.comment.edit {
		case commentRemoved:
			vw.skipComment(pending.comment.Token, true)
		case commentReplaced:
			vw.skipComment(pending.comment.Token, false)
			vw.raw("#" + pending.comment.text)
		default:
			// nothing to do
		}
	}
}

// take returns the source from the cursor to end, without the text of a node the caller replaced.
// It moves the cursor to end.
//
// The text of a replaced node is still in the source, after the cursor, and the tree does not record where it ends.
// It ends before the spacing that precedes the next token of the descent:
// the line break before the next entry, or the spaces before a comment beside it.
// So take drops everything up to that spacing.
func (vw *verbatimWriter) take(end int) []byte {
	text := vw.src[vw.cursor:end]
	vw.cursor = end
	if !vw.dropping {
		return text
	}
	vw.dropping = false

	return text[endOfReplaced(text):]
}

// endOfReplaced returns the offset where the text of a replaced node ends,
// in the stretch between the cursor and the next token of the descent.
//
// take drops the node's text, including the lines under it when it was a block.
// It keeps the break before the next entry, or the spaces before a comment beside the node.
// That comment is itself a token of the descent, so the stretch stops before it.
func endOfReplaced(text []byte) int {
	end := len(text)
	for end > 0 && isSpacing(text[end-1]) {
		end--
	}

	return end
}

// isBreak reports whether c ends a line.
//
// YAML 1.1 counts a lone "\r" as a line break and the scanner reads one,
// so code that walks the source by lines must too.
// Reading only "\n" would run to the end of a document written with "\r",
// and would put a comment anchored there inside a block scalar.
func isBreak(c byte) bool {
	return c == '\n' || c == '\r'
}

// isSpacing reports whether c is a space, a tab or a line break character.
func isSpacing(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// upToToken writes the source up to the end of tk, and passes the space before tk separately from the token's text.
//
// A transform that colors a document can then leave the indentation unwrapped.
// Wrapping it with the token would paint the start of the line.
func (vw *verbatimWriter) upToToken(tk *token.Token, n Node) {
	if vw.err != nil || tk == nil {
		return
	}

	at := min(max(tk.Position.Offset(), vw.cursor), len(vw.src))
	end := max(vw.tokenEnd(tk), at)
	if at > vw.cursor {
		vw.hand(Written{Text: vw.take(at), FromSource: true})
	}
	if end > vw.cursor {
		text := vw.src[vw.cursor:end]
		vw.cursor = end
		vw.hand(Written{Text: text, Node: n, Token: tk, FromSource: true})
	}
}

// skipComment leaves a comment out of the copy, after writing the source before it.
// A comment token runs from its "#" through the line break that ends it,
// so the cases below differ in where the cut starts and whether it includes the break.
//
// whole is true when the comment is removed, and false when it is replaced.
// Removing a comment that is alone on its line cuts the whole line.
// Keeping the indentation and the break would leave a blank line in its place.
// Removing a comment at the end of a line of content also cuts the spacing before it.
// The break belongs to the content's line and stays.
//
// For a replaced comment, skipComment cuts only the "#" and its words,
// so the replacement goes on the same line at the same column.
func (vw *verbatimWriter) skipComment(tk *token.Token, whole bool) {
	if vw.err != nil || tk == nil {
		return
	}

	at := min(max(tk.Position.Offset(), 0), len(vw.src))
	end := min(max(tk.EndOffset(), at), len(vw.src))
	lineStart := vw.startOfLine(at)
	alone := onlySpacing(vw.src[lineStart:at])

	switch {
	case whole && alone:
		at = lineStart
	case whole:
		for at > lineStart && (vw.src[at-1] == ' ' || vw.src[at-1] == '\t') {
			at--
		}
		end = withoutBreak(vw.src[:end])
	default:
		end = withoutBreak(vw.src[:end])
	}

	if at > vw.cursor {
		vw.hand(Written{Text: vw.take(at), FromSource: true})
	}
	if end > vw.cursor {
		vw.cursor = end
	}
}

// startOfLine returns the offset where the line that holds at starts.
func (vw *verbatimWriter) startOfLine(at int) int {
	for i := at - 1; i >= 0; i-- {
		if isBreak(vw.src[i]) {
			return i + 1
		}
	}

	return 0
}

// withoutBreak returns the length of text without the line break at its end.
func withoutBreak(text []byte) int {
	end := len(text)
	if end > 0 && text[end-1] == '\n' {
		end--
	}
	if end > 0 && text[end-1] == '\r' {
		end--
	}

	return end
}

// onlySpacing reports whether text holds only spaces and tabs.
func onlySpacing(text []byte) bool {
	for _, c := range text {
		if c != ' ' && c != '\t' {
			return false
		}
	}

	return true
}

// lineOf returns the number of line breaks before at, to compare the lines of two offsets.
func lineOf(src []byte, at int) int {
	at = min(max(at, 0), len(src))
	var lines int
	for i := range at {
		if src[i] == '\n' || (src[i] == '\r' && (i+1 >= len(src) || src[i+1] != '\n')) {
			lines++
		}
	}

	return lines
}

// lastByteOf returns the offset of the last character before to that is not spacing.
// A node's final token carries the spacing after it.
func lastByteOf(src []byte, to int) int {
	to = min(max(to, 0), len(src))
	for to > 0 && isSpacing(src[to-1]) {
		to--
	}

	return max(to-1, 0)
}

// writeAddedComment writes a comment that a caller put above a node of the document.
//
// It writes the comment on its own line above the node,
// and repeats the node's indentation below it, so that the node keeps its column.
func (vw *verbatimWriter) writeAddedComment(comment *CommentNode, span extent, n Node) {
	if vw.err != nil {
		return
	}
	if !span.found() || !opensItsLine(vw.src, span.from) {
		// The node has no place in the source, or starts partway along a line.
		// In the second case, a comment above it would change the document:
		// "a: one" over "  two" with a comment on the scalar would give "a: # c" over "one".
		// Return an error, since the layout renderer places the comment correctly.
		vw.err = fmt.Errorf(
			"%s cannot be written beside or above %T here: it is neither at the end of a line nor at the start of one",
			comment.String(), n,
		)

		return
	}

	// Write the gap before the node: its line break and its indentation.
	vw.settleGap(span.from)
	vw.upTo(span.from)
	vw.raw(comment.String() + vw.breakBefore(span.from) + vw.lineIndent())
}

// breakBefore returns the line break that starts the line holding at, or "\n" if there is none.
// In a document written with "\r", a "\n" would leave the comment and the node on one line.
func (vw *verbatimWriter) breakBefore(at int) string {
	at = min(max(at, 0), len(vw.src))
	for i := at - 1; i >= 0; i-- {
		switch vw.src[i] {
		case '\n':
			if i > 0 && vw.src[i-1] == '\r' {
				return "\r\n"
			}

			return "\n"
		case '\r':
			return "\r"
		case ' ', '\t':
		default:
			return "\n"
		}
	}

	return "\n"
}

// opensItsLine reports whether only spaces and tabs come before at on its line.
func opensItsLine(src []byte, at int) bool {
	at = min(max(at, 0), len(src))
	for i := at - 1; i >= 0; i-- {
		if isBreak(src[i]) {
			return true
		}
		if src[i] != ' ' && src[i] != '\t' {
			return false
		}
	}

	return true
}

// removalAt reports whether a comment to remove starts at end.
// The spacing that the previous token carries must then wait, because skipComment cannot remove it once it is written.
func (vw *verbatimWriter) removalAt(end int) bool {
	if len(vw.edits) == 0 {
		return false
	}
	next := vw.edits[0]

	return !next.add && next.comment.edit == commentRemoved && next.at == end
}

// tokenEnd returns the offset where tk's text ends.
// It leaves out the spacing after the text when a comment to remove or to add comes next.
//
// A token's text runs to the start of the next token, so the spacing between two tokens belongs to the first.
// If upTo copied it with the token, it would be written before a comment edit applies:
// removing the comment of "a: 1 # old" would leave "a: 1 " with its trailing space,
// and adding one to "a: 1" over "b: 2" would put it after the line break.
// The next stretch copies the spacing left out here.
//
// Do this only while an edit is pending.
// Renderer.writeEntry places an inserted entry at the cursor,
// so leaving out the spacing in every document would move insertions that involve no comment.
//
// tokenEnd also leaves out spacing that runs onto the next line, because it ends with that line's indentation.
// If a caller removed the node on that line, the indentation would be written before settleGap leaves the line out:
// "r:" over "  a: 1" over "  b: 2" with b removed would give "r:" over "  a: 1" over "  ".
func (vw *verbatimWriter) tokenEnd(tk *token.Token) int {
	end := min(tk.EndOffset(), len(vw.src))
	start := min(max(tk.Position.Offset(), 0), end)
	text := end
	for text > start && isSpacing(vw.src[text-1]) {
		text--
	}
	switch {
	case vw.removalAt(end):
		return text
	case vw.flow > 0 && text > start && end < len(vw.src) && vw.src[end] == '#':
		// Inside a flow collection, write the spacing before a comment with the comment.
		// An entry inserted after this token then goes directly after it, as in "{a: b, c: d # x".
		// Inserted against the "#", it would give "d# x", a scalar that swallows the comment.
		return text
	case text == start:
		// The whole token is spacing, as for a block scalar that holds a line of blanks.
		// Leaving it all out would leave nothing to write.
		return end
	case indexBreak(vw.src, text, end) >= 0:
		return text
	default:
		return end
	}
}

// hand passes one stretch to the transform, or writes it when there is none.
func (vw *verbatimWriter) hand(s Written) {
	if vw.err != nil || len(s.Text) == 0 {
		return
	}
	vw.note(string(s.Text))
	s.Key = s.Key || vw.keys > 0

	if vw.fn == nil {
		_, vw.err = vw.w.Write(s.Text)

		return
	}
	vw.err = vw.fn(vw.w, s)
}

// note records whether the last byte written was a line break.
func (vw *verbatimWriter) note(text string) {
	if text == "" {
		return
	}
	last := text[len(text)-1]
	vw.atLineStart = last == '\n' || last == '\r'
}

// raw writes text that is not in the source, without moving the cursor.
func (vw *verbatimWriter) raw(text string) {
	if vw.err != nil || text == "" {
		return
	}
	vw.hand(Written{Text: []byte(text)})
}

// asIndent replaces the text before an entry with indentation of the same width.
//
// In "- a: 1", the text before the entry is "- ".
// Copying it would make the new entry an element of the sequence, and not a key beside "a".
// asIndent keeps spaces and tabs, and turns every other character into a space.
func asIndent(lead string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' {
			return r
		}

		return ' '
	}, lead)
}

// lineIndent returns the spaces and tabs at the start of the line that holds the cursor.
func (vw *verbatimWriter) lineIndent() string {
	start := 0
	for i := min(vw.cursor, len(vw.src)) - 1; i >= 0; i-- {
		if isBreak(vw.src[i]) {
			start = i + 1

			break
		}
	}

	end := start
	for end < len(vw.src) && (vw.src[end] == ' ' || vw.src[end] == '\t') {
		end++
	}

	return string(vw.src[start:end])
}

// spacingAfter returns the offset where the run of spaces and tabs at from ends.
func (vw *verbatimWriter) spacingAfter(from int) int {
	i := from
	for i < len(vw.src) && (vw.src[i] == ' ' || vw.src[i] == '\t') {
		i++
	}

	return i
}

// restOfLine returns the offset just past the end of the cursor's line, line break included.
// It returns the cursor itself when anything but spacing and a comment comes before the break.
//
// An entry appended to a collection goes on its own line, after the line of the previous entry.
// The rest of that line belongs to the previous entry and is written first:
// the spaces after it, a comment beside it, and the break.
// Any other text belongs to another entry, so the copy does not move.
func (vw *verbatimWriter) restOfLine() int {
	for i := vw.cursor; i < len(vw.src); i++ {
		switch c := vw.src[i]; c {
		case '\n', '\r':
			return afterBreak(vw.src, i)
		case ' ', '\t':
		case '#':
			for ; i < len(vw.src); i++ {
				if isBreak(vw.src[i]) {
					return afterBreak(vw.src, i)
				}
			}

			return len(vw.src)
		default:
			return vw.cursor
		}
	}

	return len(vw.src)
}

// afterBreak returns the offset just past the line break at i, and counts "\r\n" as one break.
//
// A lone "\r" ends a line as "\n" does.
// Reading it as spacing would extend the line over the ones after it:
// in a document written with "\r", an entry inserted after the last one would go after the next document.
func afterBreak(src []byte, i int) int {
	if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
		return i + 2
	}

	return i + 1
}

// indentAt returns the text of the document between the start of from's line and from.
//
// It copies the document's characters, so a document written with tabs gets tabs,
// and one indented by three spaces gets three.
// The depth renderer counts spaces from the tree's depth instead.
func (vw *verbatimWriter) indentAt(from int) string {
	end := min(from, len(vw.src))
	if end < 0 {
		return ""
	}

	start := 0
	for i := end - 1; i >= 0; i-- {
		if vw.src[i] == '\n' || vw.src[i] == '\r' {
			start = i + 1

			break
		}
	}
	if start > end {
		return ""
	}

	return string(vw.src[start:end])
}

// write writes n: it copies the nodes that come from the source, and lays out the others.
func (r *Renderer) write(vw *verbatimWriter, n Node) {
	if n == nil || vw.err != nil {
		return
	}

	span := sourceExtent(n)
	var foot []*CommentNode
	if doc, isDoc := n.(*DocumentNode); isDoc {
		// Call takeAddedFoot before writeComments, which writes an added comment above its node.
		foot = vw.takeAddedFoot(doc)
	}
	r.writeComments(vw, n, span, true)
	defer r.writeComments(vw, n, span, false)

	switch v := n.(type) {
	case *DocumentNode:
		r.writeTokenOf(vw, v.Start, v)
		r.writeInPlaceOf(vw, v.Body, false)
		vw.writeAddedFoot(v, foot)
		r.writeTokenOf(vw, v.End, v)
	case *MappingNode:
		r.writeMapping(vw, v)
	case *MappingValueNode:
		r.writeTokenOf(vw, v.CollectEntry, v)
		release := vw.hold(v.Start, v)
		vw.keys++
		r.writeInPlaceOf(vw, v.Key, false)
		vw.keys--
		release()
		r.writeTokenOf(vw, v.Start, v)
		r.writeInPlaceOf(vw, v.Value, true)
	case *MappingKeyNode:
		r.writeTokenOf(vw, v.Start, v)
		r.write(vw, v.Value)
	case *SequenceNode:
		release := func() {}
		if v.IsFlowStyle {
			r.writeTokenOf(vw, v.Start, v)
			vw.flow++
			release = vw.hold(v.End, v)
		}
		for i, value := range v.Values {
			// A comment after a flow entry's ',' belongs to the value before it.
			// Hold the ',' while writing that value, so that it is written as a token before the comment.
			releaseComma := vw.hold(commaAfter(v, i), v)
			r.writeSequenceEntry(vw, v, value, i)
			releaseComma()
		}
		release()
		if v.IsFlowStyle {
			r.writeComma(vw, v.TrailingComma, v)
			vw.flow--
			r.writeTokenOf(vw, v.End, v)
		}
	case *AnchorNode:
		if v.Name != nil {
			r.writeComments(vw, v.Name, sourceExtent(v.Name), true)
		}
		r.writeTokenOf(vw, v.Start, v)
		r.writeNameOf(vw, v.Name, v)
		if v.Name != nil {
			// The name carries the comment written beside the anchor, and a caller may set one there too.
			// writeNameOf writes the token and not the node, so write the name's comments here.
			// Both passes are needed, since a comment that does not fit on the anchor's line goes above it.
			r.writeComments(vw, v.Name, sourceExtent(v.Name), false)
		}
		r.write(vw, v.Value)
	case *AliasNode:
		if v.Value != nil {
			r.writeComments(vw, v.Value, sourceExtent(v.Value), true)
		}
		r.writeTokenOf(vw, v.Start, v)
		r.writeNameOf(vw, v.Value, v)
		if v.Value != nil {
			// As for an anchor, the comment beside an alias is on its name,
			// and writeNameOf writes only the name's token.
			r.writeComments(vw, v.Value, sourceExtent(v.Value), false)
		}
	case *TagNode:
		r.writeTokenOf(vw, v.Start, v)
		r.write(vw, v.Value)
	case *LiteralNode:
		r.writeTokenOf(vw, v.Start, v)
		r.write(vw, v.Value)
	case *DirectiveNode:
		r.writeTokenOf(vw, v.Start, v)
		r.write(vw, v.Name)
		for _, value := range v.Values {
			r.write(vw, value)
		}
	default:
		r.writeTokenOf(vw, n.GetToken(), n)
	}
}

// writeMapping writes a mapping's entries, inside its brackets where it has them.
//
// A pair of a flow sequence, as in "[a: b]", is a mapping of one entry written without braces.
// It cannot take a second entry as it is:
// "[a: b, c: d]" is two pairs, and a block line inside the brackets is not YAML.
// So writeMapping writes a pair that holds more than one entry as a flow mapping, "[{a: b, c: d}]",
// and writes each inserted entry as a flow entry.
func (r *Renderer) writeMapping(vw *verbatimWriter, v *MappingNode) {
	pair := !v.IsFlowStyle && vw.flow > 0
	braced := pair && len(v.Values) > 1
	siblings := mappingSiblings(v.Values)

	if v.IsFlowStyle {
		r.writeTokenOf(vw, v.Start, v)
	}
	if braced {
		// Write the brace before the first entry from the document, after the comma or the '[' that precedes it.
		if first, found := nextFlowFromSource(siblings, -1); found {
			vw.settleGap(first.from)
			vw.upTo(first.from)
		}
		vw.raw("{")
	}
	if v.IsFlowStyle || pair {
		vw.flow++
	}
	release := func() {}
	if v.IsFlowStyle {
		release = vw.hold(v.End, v)
	}
	for i, entry := range v.Values {
		// As in a flow sequence, a comment after the ',' that follows an entry belongs to that entry.
		releaseComma := func() {}
		if v.IsFlowStyle {
			releaseComma = vw.hold(mappingCommaAfter(v, i), v)
		}
		r.writeEntry(vw, entry, collection{
			siblings: siblings,
			flow:     v.IsFlowStyle || pair,
		}, i)
		releaseComma()
	}
	release()
	if v.IsFlowStyle {
		r.writeComma(vw, v.TrailingComma, v)
	}
	if v.IsFlowStyle || pair {
		vw.flow--
	}
	if braced {
		vw.raw("}")
	}
	if v.IsFlowStyle {
		r.writeTokenOf(vw, v.End, v)
	}
}

// mappingCommaAfter returns the ',' that the document wrote after Values[i] of a flow mapping:
// the next entry's CollectEntry, or the trailing comma after the last entry.
func mappingCommaAfter(v *MappingNode, i int) *token.Token {
	if i == len(v.Values)-1 {
		return v.TrailingComma
	}
	if next := v.Values[i+1]; next != nil {
		return next.CollectEntry
	}

	return nil
}

// writeSequenceEntry writes the '-' of a block entry and then the entry's value.
//
// The sequence owns the '-', so write never receives the entry node itself.
// writeSequenceEntry therefore writes the entry's comments, which would be lost otherwise.
func (r *Renderer) writeSequenceEntry(vw *verbatimWriter, n *SequenceNode, value Node, i int) {
	entry := entryAt(n, i)
	if entry != nil {
		span := extent{from: entry.Start.Position.Offset(), to: entry.Start.EndOffset()}
		r.writeComments(vw, entry, span, true)
		defer r.writeComments(vw, entry, span, false)
	}
	// A block entry starts on its '-', and a flow one on the ',' before it.
	// A transform gets both as tokens, like a flow mapping's ','.
	switch {
	case n.IsFlowStyle:
		r.writeComma(vw, commaBefore(n, i), n)
	case entry != nil:
		r.writeTokenOf(vw, entry.Start, n)
	}

	coll := collection{
		siblings: sliceSiblings(n.Values),
		flow:     n.IsFlowStyle,
		seq:      !n.IsFlowStyle,
	}
	if coll.seq {
		coll.dash = func(j int) (int, bool) { return vw.dashOf(n, j) }
	}
	r.writeEntry(vw, value, coll, i)
}

// dashOf returns the offset of the "-" before Values[j] of n.
// It returns false when the document has none, as for an element a caller inserted.
//
// With parser.WithComments, the entry holds the "-".
// Without it the parse keeps no entries,
// and dashOf searches back from the value for the first character that is not a space or a line break.
// It cannot find the "-" when a comment comes between the two,
// or when the element is empty and has no value to start from.
func (vw *verbatimWriter) dashOf(n *SequenceNode, j int) (int, bool) {
	if j < 0 || j >= len(n.Values) {
		return 0, false
	}
	if len(n.Entries) != 0 {
		entry := entryAt(n, j)
		if entry == nil || !entry.Start.FromSource() {
			return 0, false
		}

		return entry.Start.Position.Offset(), true
	}

	span := sourceExtent(n.Values[j])
	if !span.found() {
		return 0, false
	}
	for k := min(span.from, len(vw.src)) - 1; k >= 0; k-- {
		switch vw.src[k] {
		case ' ', '\t', '\n', '\r':
		case '-':
			return k, true
		default:
			return 0, false
		}
	}

	return 0, false
}

// entryAt returns the entry that holds Values[i], or nil when there is none or it has no Start token.
func entryAt(n *SequenceNode, i int) *SequenceEntryNode {
	entry := entryFor(n, i)
	if entry == nil || entry.Start == nil {
		return nil
	}

	return entry
}

// entryFor returns the entry of n that holds Values[i], or nil when there is none.
//
// The parse fills Entries and Values together, so the entry at i holds the value at i until a caller changes Values.
// An insertion or a removal shifts the later values and leaves the entries in place.
// Looking up the entry by index would then write the "-" of a removed entry for the value after it.
// So entryFor matches the entry by its value, searching outward from i:
// one insertion or removal moves the match by one.
// No entry holds a value that a caller inserted.
func entryFor(n *SequenceNode, i int) *SequenceEntryNode {
	if i >= len(n.Values) {
		return nil
	}

	value := n.Values[i]
	for d := range len(n.Entries) + 1 {
		if j := i - d; j >= 0 && j < len(n.Entries) && n.Entries[j] != nil && n.Entries[j].Value == value {
			return n.Entries[j]
		}
		if j := i + d; d > 0 && j < len(n.Entries) && n.Entries[j] != nil && n.Entries[j].Value == value {
			return n.Entries[j]
		}
	}

	return nil
}

// commaBefore returns the ',' that the document wrote before Values[i] of a flow sequence, or nil.
//
// With parser.WithComments, the entry that holds the value starts on the ',', and entryFor finds that entry.
// Without it there are no entries, and [SequenceNode.Commas] holds the ',' by index.
func commaBefore(n *SequenceNode, i int) *token.Token {
	switch {
	case !n.IsFlowStyle:
		return nil
	case len(n.Entries) != 0:
		if entry := entryAt(n, i); entry != nil {
			return entry.Start
		}

		return nil
	case i < len(n.Commas):
		return n.Commas[i]
	default:
		return nil
	}
}

// commaAfter returns the ',' that the document wrote after Values[i] of a flow sequence:
// the one before the next value, or the trailing comma after the last value.
func commaAfter(n *SequenceNode, i int) *token.Token {
	if i == len(n.Values)-1 {
		return n.TrailingComma
	}

	return commaBefore(n, i+1)
}

// writeComments writes the comments of a node.
// It runs before the node's text for the comments above it, and after it for those beside it.
//
// The copy writes the document's comments in any case, with the token that follows them.
// writeComments passes each one separately, as its own Node, so that a transform can tell it from the text around it.
// Without this, a colorizer would leave every comment uncolored.
func (r *Renderer) writeComments(vw *verbatimWriter, n Node, span extent, above bool) {
	if vw.err != nil {
		return
	}
	if vw.fn == nil && len(vw.above) == 0 && len(vw.hoisted) == 0 {
		// There is no added comment and no transform.
		// verbatimWriter.upTo copies each comment as filler before the next token, or applies its edit.
		// Walking the slots here would cost an allocation on every node of a rendering that edits nothing.
		return
	}

	for _, placed := range commentsOn(n) {
		comment, tk := placed.comment, placed.comment.GetToken()
		if tk != nil && tk.FromSource() {
			// verbatimWriter.upTo handles every comment of the document:
			// it applies an edit at the comment's offset,
			// and copies an unedited comment as filler before the next token.
			//
			// Only a transform needs work here.
			// It gets the comment as a stretch of its own, and only the descent has the node the comment belongs to.
			if vw.fn != nil && comment.edit == commentAsWritten &&
				tk.Position.Offset() >= vw.cursor &&
				(!span.found() || (tk.Position.Offset() < span.from) == above) {
				if !above {
					r.writePendingBefore(vw, tk.Position.Offset())
				}
				vw.upToToken(tk, comment)
			}

			continue
		}
		// A caller added this comment.
		// collectEdits anchors a comment beside the node, and the copy writes it.
		// Write one above the node here, where the node's indentation is known.
		if comment.Removed() || !above || !vw.above[comment] {
			continue
		}
		delete(vw.above, comment)
		vw.writeAddedComment(comment, span, n)
	}

	if comments, ok := vw.hoisted[n]; ok && above {
		delete(vw.hoisted, n)
		for _, comment := range comments {
			vw.writeAddedComment(comment, span, n)
		}
	}
}

// pendingToken is a token the descent writes after the node it is in, with the node the token belongs to.
type pendingToken struct {
	tk *token.Token
	n  Node
}

// hold records tk, of n, as pending until the returned func runs.
func (vw *verbatimWriter) hold(tk *token.Token, n Node) func() {
	if tk == nil || !tk.FromSource() {
		return func() {}
	}
	depth := len(vw.pending)
	vw.pending = append(vw.pending, pendingToken{tk: tk, n: n})

	return func() { vw.pending = vw.pending[:depth] }
}

// writePendingBefore writes the pending tokens before the offset at, earliest first, each as its own token.
// The caller then writes the comment at that offset.
// Without this, the copy up to the comment would write those tokens as filler.
func (r *Renderer) writePendingBefore(vw *verbatimWriter, at int) {
	for {
		next := -1
		for i, p := range vw.pending {
			if p.tk == nil || p.tk.Position.Offset() >= at || p.tk.Position.Offset() < vw.cursor {
				continue
			}
			if next < 0 || p.tk.Position.Offset() < vw.pending[next].tk.Position.Offset() {
				next = i
			}
		}
		if next < 0 {
			return
		}
		p := vw.pending[next]
		vw.pending[next].tk = nil
		r.writeTokenOf(vw, p.tk, p.n)
	}
}

// collectEdits returns the comments to replace, remove or add, in the order of their offsets.
//
// The copy applies an edit at the comment's offset, so it needs all the edits before it starts.
// Registering them as the descent reaches each node does not work:
// a comment may belong to a node further on, and the copy has passed the comment by then.
// That version kept the comment in 957 corpus documents, and made 48 unparseable.
//
// A group of more than one line does not fit beside a block scalar:
// the header's line takes one comment, and the next line is content.
// hoisted holds such a group under the node that opens the header's line, and the descent writes it above that node.
//
// fits is false when a comment of the tree lies past the end of src.
// The other results are then nil, because settleAnchors would index src out of range.
func collectEdits(
	n Node, src []byte,
) (edits []pendingComment, above map[*CommentNode]bool, hoisted map[Node][]*CommentNode, fits bool) {
	var out []pendingComment
	outside := false
	above = make(map[*CommentNode]bool)
	hoisted = make(map[Node][]*CommentNode)
	beside := make(map[int]bool)
	var node Node
	onGroup := func(group *CommentGroupNode, head bool) {
		var opener Node
		if !head && commentLines(group) > 1 && headerToken(node) != nil {
			opener = lineOpener(n, node, src)
		}

		for _, comment := range group.Comments {
			tk := comment.Token
			if tk != nil && tk.FromSource() {
				if tk.EndOffset() > len(src) {
					outside = true

					continue
				}
				if comment.edit != commentAsWritten {
					out = append(out, pendingComment{comment: comment, at: tk.Position.Offset()})
				}

				continue
			}
			// A caller added this comment.
			// The descent writes a comment above the node, and repeats the node's indentation below it.
			// A comment beside the node is anchored here, at the end of the line the node opens on.
			if comment.Removed() {
				continue
			}
			if opener != nil {
				hoisted[opener] = append(hoisted[opener], comment)

				continue
			}
			if head {
				above[comment] = true

				continue
			}
			at, ok := besideAnchor(node, src)
			if !ok || beside[at] {
				// The node has no anchor in the source,
				// or its line already ends with a comment, and a line can hold only one.
				// The descent writes the comment above the node instead.
				//
				// The same applies to two comments added to nodes that end one line.
				// A property and its block scalar both end on the header,
				// and "| # one # two" reads back as one comment.
				above[comment] = true

				continue
			}
			beside[at] = true
			out = append(out, pendingComment{comment: comment, at: at, add: true})
		}
	}
	eachNode(n, func(current Node) {
		node = current
		eachCommentGroup(current, onGroup)
	})
	if outside {
		return nil, nil, nil, false
	}

	out = settleAnchors(n, src, out, above)
	if len(out) > 1 {
		sort.SliceStable(out, func(i, j int) bool { return out[i].at < out[j].at })
	}

	return out, above, hoisted, true
}

// lineOpener returns the innermost node under root that opens the line of lit's header.
// It returns lit itself when nothing comes before lit on that line.
//
// No node opens the line of an explicit key's value: "? k" over ": |" starts that line with the ":", a token.
// lineOpener then returns the innermost node that holds the header and opens a line of its own, here the entry.
// It returns nil when there is neither.
//
// It computes the extent of every node before lit, and each one costs a walk of its subtree.
// It runs only for a comment group set beside a block scalar.
func lineOpener(root Node, lit Node, src []byte) Node {
	header := headerToken(lit)
	if header == nil {
		return nil
	}
	at := header.Position.Offset()
	line := lineOf(src, at)

	var onLine, around Node
	var done bool
	eachNode(root, func(current Node) {
		if done {
			return
		}
		if span := sourceExtent(current); span.found() && opensItsLine(src, span.from) {
			switch {
			case lineOf(src, span.from) == line:
				onLine = current
			case span.from <= at && at < span.to:
				around = current
			}
		}
		done = current == lit
	})

	if onLine != nil {
		return onLine
	}

	return around
}

// settleAnchors moves an added comment above its node when the comment's anchor falls inside a token.
//
// The end of a line is not always a place for a comment.
// In "safe: a#!..." over "     ...more", the key is on the first line,
// and the value's plain scalar continues on the second.
// A comment at the end of the first line would cut the scalar in two.
// runsThrough detects this from the token extents: the token's text starts before the anchor and ends after it.
// settleAnchors computes the extents only when a caller added a comment, which is rare.
func settleAnchors(n Node, src []byte, out []pendingComment, above map[*CommentNode]bool) []pendingComment {
	var added bool
	for _, pending := range out {
		added = added || pending.add
	}
	if !added {
		return out
	}

	// Use token extents and not node extents.
	// A collection covers many lines, and every node above the anchor spans it.
	// Only a single token that continues past the line is a problem:
	// a plain scalar written across two lines, or a quoted one broken by a "\".
	var spans []extent
	walkSourceTokens(n, func(tk *token.Token) {
		spans = append(spans, extent{from: tk.Position.Offset(), to: lastByteOf(src, tk.EndOffset()) + 1})
	})

	kept := out[:0]
	for _, pending := range out {
		if pending.add && runsThrough(spans, pending.at) {
			// The descent writes it above the node instead.
			above[pending.comment] = true

			continue
		}
		kept = append(kept, pending)
	}

	return kept
}

// runsThrough reports whether one of spans starts before at and ends after it.
func runsThrough(spans []extent, at int) bool {
	for _, span := range spans {
		if span.from < at && span.to > at {
			return true
		}
	}

	return false
}

// besideAnchor returns the offset for a comment beside n: the end of the line n opens on, before its trailing spacing.
//
// The end of n is not the right offset, because a node does not always end its own line.
// "{a: 1}" ends with a bracket, "a: 1" continues with the value when the comment is on the key,
// and the content of a block scalar is below its "|" header.
// Writing the comment there would give "{a: 1 # c}", "a # c: 1", and "a: |" over "  text # c".
// The first two do not parse and the last one changes the value.
//
// It returns false when the line already ends with a comment, since two comments on one line read back as one.
// The caller then writes the comment above the node.
func besideAnchor(n Node, src []byte) (int, bool) {
	span := sourceExtent(n)
	if !span.found() {
		return 0, false
	}

	// Start from the end of the node, which may cover several lines.
	// On the first line of a plain scalar written across two, the comment would cut the scalar.
	//
	// A block scalar is an exception, and so is a property on one:
	// the "|" or "&a |" header has its content on the lines below.
	// The comment goes after the header, where the layout renderer also puts it.
	at := span.to
	if tk := headerToken(n); tk != nil {
		at = tk.EndOffset()
	} else if lineOf(src, span.from) != lineOf(src, lastByteOf(src, span.to)) {
		// The node covers more than one line, so it has no single line to end.
		// In a plain scalar written across two lines, the comment would go on the first and cut the scalar.
		// On a property of a block collection, the comment would go at the end of the block.
		return 0, false
	}
	at = min(max(at, 0), len(src))
	// A token's text runs to the start of the next token, so its end is past the spacing and may be on the next line.
	// Go back to the node's last character, and use its line.
	for at > 0 && isSpacing(src[at-1]) {
		at--
	}

	// Search the whole line and not only the part after the node.
	// A comment takes the rest of its line, so a second one does not fit on either side of the node.
	// "# Comment only." is a document whose body is the comment,
	// and appending to it would give one comment, "# Comment only. # c".
	start := at
	for i := lineStartIn(src, at); i < len(src) && !isBreak(src[i]); i++ {
		if src[i] == '#' && (i == 0 || isSpacing(src[i-1])) {
			return 0, false
		}
	}
	for at < len(src) && !isBreak(src[at]) {
		at++
	}
	for at > start && isSpacing(src[at-1]) {
		at--
	}

	return at, true
}

// lineStartIn returns the offset where the line that holds at starts.
func lineStartIn(src []byte, at int) int {
	for i := min(at, len(src)) - 1; i >= 0; i-- {
		if isBreak(src[i]) {
			return i + 1
		}
	}

	return 0
}

// headerToken returns the "|" or ">" that opens a block scalar, after any anchor and tag, and nil for every other node.
//
// A comment on a block scalar goes after its header, where the layout renderer also puts it.
// After the content, it would become part of the scalar: "a: |" over "  text" would read back as "text # c".
//
// A property of a block scalar has no line of its own either:
// "- &a |" over "  x" with a comment on the anchor gives "- &a | # c".
// If besideAnchor took the anchor for a node of two lines, it would find no place for the comment,
// and the rendering would fail where the layout renderer succeeds.
func headerToken(n Node) *token.Token {
	literal := literalUnder(n)
	if literal == nil || literal.Start == nil || !literal.Start.FromSource() {
		return nil
	}

	return literal.Start
}

// literalUnder returns n if it is a block scalar, or the block scalar under n's anchor and tag, and nil otherwise.
func literalUnder(n Node) *LiteralNode {
	for range maxPropertyDepth {
		switch v := n.(type) {
		case *LiteralNode:
			return v
		case *AnchorNode:
			n = v.Value
		case *TagNode:
			n = v.Value
		default:
			return nil
		}
	}

	return nil
}

// pendingComment is a comment the copy has not handled yet.
// It is a comment of the document that a caller edited, or one a caller added beside a node.
type pendingComment struct {
	comment *CommentNode
	at      int
	add     bool
}

// eachNode calls fn with n and with every node under it, except the content of a block scalar.
//
// It visits more nodes than walkSourceTokens, which only needs tokens.
// An anchor's name and a sequence's entry can also hold comments.
func eachNode(n Node, fn func(Node)) {
	if n == nil {
		return
	}
	fn(n)

	switch v := n.(type) {
	case *DocumentNode:
		eachNode(v.Body, fn)
	case *MappingNode:
		for _, entry := range v.Values {
			eachNode(entry, fn)
		}
	case *MappingValueNode:
		eachNode(v.Key, fn)
		eachNode(v.Value, fn)
	case *MappingKeyNode:
		eachNode(v.Value, fn)
	case *SequenceNode:
		for i, value := range v.Values {
			if entry := entryFor(v, i); entry != nil {
				fn(entry)
			}
			eachNode(value, fn)
		}
	case *AnchorNode:
		eachNode(v.Name, fn)
		eachNode(v.Value, fn)
	case *AliasNode:
		eachNode(v.Value, fn)
	case *TagNode:
		eachNode(v.Value, fn)
	case *LiteralNode:
		// Do not visit the content:
		// a block scalar's body is text, and a comment written among its lines becomes part of the value.
		// "text: |" over "  a" over "  b" with a comment on the content node would get "# added" inside the scalar.
	case *DirectiveNode:
		eachNode(v.Name, fn)
		for _, value := range v.Values {
			eachNode(value, fn)
		}
	}
}

// eachCommentGroup calls fn with each comment group of n.
// head is true when the group's slot is written above the node, and false when it is written at the end of its line.
//
// Node.GetComment reads one slot of seven.
// That is enough to copy comments as filler before the next token.
// An edit needs the comment's offset, so eachCommentGroup reads every slot:
// an edit on one of the other six would otherwise be lost silently.
func eachCommentGroup(n Node, fn func(group *CommentGroupNode, head bool)) {
	if group, ok := n.(*CommentGroupNode); ok {
		// A comment can be a node itself: "# c" over "..." gives a document whose body is the comment group.
		handGroup(fn, group, true)

		return
	}

	// BaseNode.Comment is above a block collection or a mapping entry, and beside every other node.
	// HeadComment is above every node.
	own := n.GetComment()
	if lit, ok := n.(*LiteralNode); ok {
		// eachNode does not visit the content of a block scalar.
		// blockComment returns a comment set there with the block scalar's own, to place on the header's line.
		own = blockComment(lit)
	}
	handGroup(fn, own, headSlot(n))
	if carrier, ok := n.(headCommented); ok {
		handGroup(fn, carrier.GetHeadComment(), true)
	}
	switch node := n.(type) {
	case *DocumentNode:
		handGroup(fn, node.StartComment, true)
		handGroup(fn, node.FootComment, true)
		handGroup(fn, node.EndComment, false)
	case *MappingNode:
		handGroup(fn, node.StartComment, false)
		handGroup(fn, node.FootComment, true)
	case *MappingValueNode:
		handGroup(fn, node.LineComment, false)
		handGroup(fn, node.FootComment, true)
	case *SequenceNode:
		handGroup(fn, node.StartComment, false)
		handGroup(fn, node.FootComment, true)
		for _, group := range node.ValueHeadComments {
			handGroup(fn, group, true)
		}
	case *SequenceEntryNode:
		handGroup(fn, node.HeadComment, true)
	}
}

// handGroup calls fn with group, unless the group is empty.
// It is a function and not a closure inside eachCommentGroup, so that walking a document costs no allocation per node.
func handGroup(fn func(*CommentGroupNode, bool), group *CommentGroupNode, head bool) {
	if group == nil || len(group.Comments) == 0 {
		return
	}
	fn(group, head)
}

// placedComment is one comment of a node.
// head is true when its slot is written above the node, and false when it is written at the end of its line.
// A comment of the document keeps its place in the source, and only an added comment is placed by its slot.
type placedComment struct {
	comment *CommentNode
	head    bool
}

// commentsOn returns every comment of n: first those of the document, in source order, then the added ones.
func commentsOn(n Node) []placedComment {
	if n == nil {
		return nil
	}

	var out []placedComment
	eachCommentGroup(n, func(group *CommentGroupNode, head bool) {
		for _, comment := range group.Comments {
			out = append(out, placedComment{comment: comment, head: head})
		}
	})

	sortByOffset(out)

	return out
}

// headSlot reports whether BaseNode.Comment goes above n.
// It is above a block collection or a mapping entry, and beside every other node.
func headSlot(n Node) bool {
	switch node := n.(type) {
	case *MappingValueNode:
		return true
	case *MappingNode:
		return !node.IsFlowStyle
	case *SequenceNode:
		return !node.IsFlowStyle
	default:
		return false
	}
}

// sortByOffset sorts the comments of the document in source order, which is the order the copy reaches them.
// An added comment has no offset and goes last, in the order of the slots.
func sortByOffset(out []placedComment) {
	if len(out) < 2 {
		return
	}
	sort.SliceStable(out, func(i, j int) bool {
		return offsetOf(out[i].comment) < offsetOf(out[j].comment)
	})
}

// unplacedOffset sorts an added comment after every comment of the document: no document reaches 1 TiB.
const unplacedOffset = int64(1) << 40

func offsetOf(c *CommentNode) int64 {
	tk := c.GetToken()
	if tk == nil || !tk.FromSource() {
		return unplacedOffset
	}

	return int64(tk.Position.Offset())
}

// writeInPlaceOf writes the node n of a key, a value or a body, which the caller may have assigned over another node.
// It then leaves the text of the replaced node out of the copy.
//
// The tree does not record the replaced node: assigning to MappingValueNode.Value removes it, and its extent is lost.
// So writeInPlaceOf sets verbatimWriter.dropping, and the copy drops the text it meets next.
// See [verbatimWriter.take].
//
// It writes the spacing before the old node first, because that spacing belongs to the document:
// "a:" keeps its space when its value changes.
//
// underKey is true when n is the value of a mapping key.
// A block collection then goes on the lines below the key, and not beside it.
func (r *Renderer) writeInPlaceOf(vw *verbatimWriter, n Node, underKey bool) {
	if n == nil || vw.err != nil {
		return
	}
	if span := sourceExtent(n); span.found() {
		// If the copy has passed the whole node, the tree moved it or holds it twice,
		// and its bytes are already written.
		vw.refuseMoved(n, span)
		r.write(vw, n)

		return
	}

	// Write nothing for a null that the document did not write.
	// "!!null : a" holds a tag, a ":" and no scalar, and the parser fills the value slot with a null that has no token.
	// Rendering it would add a "null" that the document never held.
	if _, isNull := n.(*NullNode); isNull {
		return
	}

	text := r.render(n).string()
	if text == "" {
		return
	}

	// A block collection does not fit beside its key, so write it on the lines below.
	// Indent it from the cursor's line and not from the tree's depth, so that it lines up with the document around it.
	if underKey && r.startsBlock(n) {
		brk := vw.breakNear(vw.cursor)
		vw.raw(brk + withBreak(indentBlockWith(text, vw.lineIndent()+r.blockStep(n)), brk))
		vw.dropping = true
		vw.wroteWhole(n, text)

		return
	}

	// Copy the document's spacing after the ":" if there is any.
	// There is none when the document wrote the value on the line below, and a scalar put there needs a space:
	// "a:x" is not the same entry as "a: x".
	if spacing := vw.spacingAfter(vw.cursor); spacing > vw.cursor {
		vw.upTo(spacing)
	} else if underKey {
		vw.raw(" ")
	}
	vw.raw(text)
	vw.dropping = true
	vw.wroteWhole(n, text)
}

// blockStep returns the indentation that a block collection adds under a mapping key.
// A block sequence adds none unless indentSequence is set: "- item" goes in the column of "key:".
func (r *Renderer) blockStep(n Node) string {
	if sequence, isSequence := n.(*SequenceNode); isSequence && !sequence.IsFlowStyle && !r.indentSequence {
		return ""
	}

	return strings.Repeat(" ", r.indent)
}

// indentLinesAfterFirst indents every line of text except the first, to the width of lead.
// The copy has already written lead before the first line.
//
// The renderer writes an inserted entry at depth 0, so the second line of a collection starts at column 0.
// Inserting "- a: 1" over "b: 2" after "  - " without this would give "  - a: 1" over "b: 2",
// and b would read back as a key of the root.
//
// It indents with spaces only.
// In a sequence, lead holds a "-" and may hold a tab after it, which YAML does not accept as indentation.
func indentLinesAfterFirst(text, lead string) string {
	first, rest, multiLine := strings.Cut(text, "\n")
	if !multiLine || lead == "" {
		return text
	}

	return first + "\n" + indentBlockWith(rest, asSpaces(lead))
}

// indentBlockWith adds indent before every line of text that is not empty.
// indent is text and not a count, since the document may use tabs or its own width.
func indentBlockWith(text, indent string) string {
	if indent == "" {
		return text
	}

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = indent + line
		}
	}

	return strings.Join(lines, "\n")
}

// writeNameOf writes the name of an anchor or an alias.
// It passes the anchor or the alias as the node, and not the scalar node that holds the name.
//
// The tree holds "&name" as two nodes, the marker and a string.
// Passing the string node would make a colorizer draw the "&" as a property and the name as a value.
func (r *Renderer) writeNameOf(vw *verbatimWriter, name Node, owner Node) {
	if name == nil {
		return
	}
	if tk := name.GetToken(); tk != nil && tk.FromSource() {
		r.writeTokenOf(vw, tk, owner)

		return
	}
	r.write(vw, name)
}

// writeComma writes a flow collection's ',' as a token, unless the document holds text of a removed node before it.
//
// A ',' is on the line of the value before it.
// If a caller removed that value,
// the copy up to the ',' would take the removed value's line for the line of the token to write, and keep it:
// "[" over "a," over "b," over "c]" with "b" removed would write "b" back.
// So writeComma leaves the ',' to the copy up to the next token, which drops the whole line.
//
// This does not apply to the text of a replaced node.
// While the copy is dropping that text, writeComma writes the ',', and writeTokenOf drops the text before it.
// Leaving the ',' to the copy would drop it too:
// "[a: 1, b: 2]" with the 1 replaced would give "[a: X b: 2]", which does not parse.
func (r *Renderer) writeComma(vw *verbatimWriter, tk *token.Token, n Node) {
	if tk == nil || !tk.FromSource() {
		return
	}
	if !vw.dropping && vw.holdsNodeText(vw.cursor, tk.Position.Offset()) {
		return
	}
	r.writeTokenOf(vw, tk, n)
}

// writeTokenOf writes a token and passes n as its node.
func (r *Renderer) writeTokenOf(vw *verbatimWriter, tk *token.Token, n Node) {
	if tk == nil || !tk.FromSource() {
		return
	}
	vw.settleGap(tk.Position.Offset())
	// Without a transform, the space and the token go to the same writer, so one copy up to the token's end is enough.
	// When the text of a replaced node is being dropped, upToToken drops the text before the token and keeps the token.
	if vw.fn == nil && !vw.dropping {
		vw.upTo(vw.tokenEnd(tk))

		return
	}
	vw.upToToken(tk, n)
}

// writeEntry writes entry i of a collection, which comes from the document or from a caller.
//
// For an inserted entry, it copies the source up to the start of the next entry of the document.
// That writes the line break, the indentation and any comment above that next entry.
// It then writes the inserted entry there, followed by a break and the same indentation,
// so that the document's entry starts on a line of its own.
//
// After the last entry of the document there is no next entry, so the indentation comes from the entry before.
func (r *Renderer) writeEntry(vw *verbatimWriter, entry Node, coll collection, i int) {
	if span := sourceExtent(entry); span.found() {
		vw.refuseMoved(entry, span)
		r.write(vw, entry)

		return
	}

	text := r.render(entry).string()
	if text == "" {
		return
	}

	if coll.flow {
		r.writeFlowEntry(vw, r.entryOfFlow().render(entry).string(), coll, i)

		return
	}
	if coll.seq && r.writeSequenceElement(vw, entry, text, coll, i) {
		return
	}

	if next, found := nextFromSource(coll.siblings, i); found {
		indent := vw.indentAt(next.from)
		if !coll.seq {
			// Keep only the width, as after the last entry.
			// The next entry takes that indentation, and its "-" stays on the line of the new entry.
			// Repeating the "-" would turn "- a: 1" with an entry inserted before it into two sequence entries,
			// "- x: 9" over "- a: 1".
			indent = asIndent(indent)
		}

		// The copy stops at the next entry, after writing the break and the indentation before it.
		// The new entry goes there, and the next one moves to a line of its own.
		// Look for a removed node only on the lines before that entry:
		// the text before it on its own line is its indentation and a sequence entry's "-",
		// which the tree holds and writes later.
		brk := vw.breakNear(next.from)
		vw.settleGap(lineStartIn(vw.src, next.from))
		vw.upTo(next.from)
		vw.raw(withBreak(indentLinesAfterFirst(text, indent), brk))
		vw.raw(brk + indent)
		vw.wroteWhole(entry, text)

		return
	}

	// No later entry is in the document.
	// The copy has stopped at the last token of the previous entry, before the rest of its line:
	// a comment beside it, and the break.
	// Write those first, or they would come after the inserted entry.
	// Then start a new line.
	previous, found := lastFromSource(coll.siblings, i)
	if !found {
		return
	}
	brk := vw.breakNear(previous.from)
	vw.upTo(vw.restOfLine())
	if endsOnBlockScalar(lastNodeFromSource(coll.siblings, i)) {
		// The blank lines after a block scalar belong to it:
		// they are content under "|+", and so is a line of spaces deeper than the indentation under any header.
		// Inserting the entry before them would take them from the scalar:
		// "k: |+" over " a" over two empty lines would read "a\n" and not "a\n\n\n".
		vw.upTo(vw.blankLinesFrom(vw.cursor))
	}
	if !vw.atLineStart {
		vw.raw(brk)
	}
	// Repeat the text before the previous entry as the indentation.
	// Outside a sequence, repeat only its width:
	// a block sequence needs its "-" again, but a mapping written as "- a: 1" would gain a second element from it.
	lead := vw.indentAt(previous.from)
	if !coll.seq {
		lead = asIndent(lead)
	}
	vw.raw(lead)
	vw.raw(withBreak(indentLinesAfterFirst(text, lead), brk))
	vw.wroteWhole(entry, text)
	if vw.cursor < len(vw.src) || endsOnABreak(vw.src) {
		// A document that ends without a line break keeps ending without one.
		// The entry is then the last line, and the break goes before it if the previous line needs one.
		vw.raw(brk)
	}
}

// writeSequenceElement writes an element inserted into a block sequence, next to the "-" of an element of the document.
// It returns false when there is none.
//
// It does not use the position of a neighbor's value.
// That value may be on the line below its "-", as in "-" over "  name: x", or be empty, as in "-" alone or "- # c".
// The text before it holds the "-", and may also hold a tab, as in "-\t1", or another indicator, as in ": - b".
// So writeSequenceElement writes a new "- " at the column of the neighbor's "-",
// and indents the lines after the first by two more columns.
func (r *Renderer) writeSequenceElement(vw *verbatimWriter, entry Node, text string, coll collection, i int) bool {
	if dash, found := nextDash(coll, i); found {
		// The copy stops at the next "-", after writing the text before it on its line.
		// The element goes there, and the "-" moves to a line of its own at the same column.
		lead := vw.indentAt(dash)
		brk := vw.breakNear(dash)
		vw.settleGap(lineStartIn(vw.src, dash))
		vw.upTo(dash)
		vw.raw(withBreak("- "+indentLinesAfterFirst(text, lead+"- "), brk))
		vw.raw(brk + asSpaces(lead))
		vw.wroteWhole(entry, text)

		return true
	}

	previous, dash, found := lastDash(coll, i)
	if !found {
		return false
	}
	// As after the last entry of a mapping, first write the rest of the previous element's line,
	// and the blank lines a block scalar keeps.
	brk := vw.breakNear(dash)
	vw.upTo(vw.restOfLine())
	if endsOnBlockScalar(previous) {
		vw.upTo(vw.blankLinesFrom(vw.cursor))
	}
	if !vw.atLineStart {
		vw.raw(brk)
	}
	lead := asSpaces(vw.indentAt(dash))
	vw.raw(lead)
	vw.raw(withBreak("- "+indentLinesAfterFirst(text, lead+"- "), brk))
	vw.wroteWhole(entry, text)
	if vw.cursor < len(vw.src) || endsOnABreak(vw.src) {
		vw.raw(brk)
	}

	return true
}

// nextDash returns the offset of the "-" of the first element after i that the document holds.
func nextDash(coll collection, i int) (int, bool) {
	for j := i + 1; coll.siblings(j) != nil; j++ {
		if dash, found := coll.dash(j); found {
			return dash, true
		}
	}

	return 0, false
}

// lastDash returns the nearest element before i that the document holds, and the offset of its "-".
func lastDash(coll collection, i int) (Node, int, bool) {
	for j := i - 1; j >= 0; j-- {
		if dash, found := coll.dash(j); found {
			return coll.siblings(j), dash, true
		}
	}

	return nil, 0, false
}

// asSpaces returns a run of spaces as wide as lead.
// YAML indents with spaces only, and lead may hold a "-", a ":" or a tab after one.
func asSpaces(lead string) string {
	return strings.Repeat(" ", utf8.RuneCountInString(lead))
}

// breakNear returns the line break the document uses near at:
// the one that ends the line before at, or else the first one after it, or "\n" in a document of one line.
// An inserted node in a document written with "\r\n" or "\r" then gets the document's own breaks.
func (vw *verbatimWriter) breakNear(at int) string {
	at = min(max(at, 0), len(vw.src))
	for i := at - 1; i >= 0; i-- {
		if isBreak(vw.src[i]) {
			return breakAt(vw.src, i)
		}
	}
	for i := at; i < len(vw.src); i++ {
		if isBreak(vw.src[i]) {
			return breakAt(vw.src, i)
		}
	}

	return "\n"
}

// breakAt returns the line break that holds src[i], a break character: "\r\n", "\r" or "\n".
func breakAt(src []byte, i int) string {
	switch {
	case src[i] == '\n' && i > 0 && src[i-1] == '\r':
		return "\r\n"
	case src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n':
		return "\r\n"
	case src[i] == '\r':
		return "\r"
	default:
		return "\n"
	}
}

// endsOnABreak reports whether src ends with a line break.
func endsOnABreak(src []byte) bool {
	return len(src) > 0 && isBreak(src[len(src)-1])
}

// withBreak replaces the "\n" breaks of text, which the renderer laid out, with brk.
func withBreak(text, brk string) string {
	if brk == "\n" {
		return text
	}

	return strings.ReplaceAll(text, "\n", brk)
}

// ErrInsert is returned by [Renderer.Verbatim] and [Renderer.VerbatimFile] when
// a node a caller put into a parsed tree cannot be written where it was put.
var ErrInsert = errors.New("cannot write an inserted node")

// ErrMove is returned by [Renderer.Verbatim] and [Renderer.VerbatimFile] when
// the tree holds nodes of the document in a different order from the one the
// document wrote them in: two entries or two documents swapped, an entry moved
// into a later collection, or one node put in a second place.
//
// Use [Clone] to put a copy of the node in its new place. A copy has no place in
// the source, so the renderer lays it out from the tree, as it does an inserted
// node: its comments come along, but its spacing and quoting are the renderer's,
// not the document's.
var ErrMove = errors.New("cannot write a node moved from where the document holds it")

// ErrRemove is returned by [Renderer.Verbatim] and [Renderer.VerbatimFile] when
// a node taken out of the tree shared a line with one the tree still holds --
// an entry of a flow collection -- so that no line can be left out for it.
var ErrRemove = errors.New("cannot leave out a removed node")

// ErrVerbatimLayout is returned by [Renderer.Verbatim] and
// [Renderer.VerbatimFile], before anything is written, when the renderer has a
// layout other than [LayoutDefault]. A verbatim copy keeps the source's own
// layout; use [Renderer.Render] to write a tree in another one.
var ErrVerbatimLayout = errors.New("a verbatim copy cannot apply a layout")

// ErrNotInSource is returned by [Renderer.Verbatim] and [Renderer.VerbatimFile],
// before anything is written, when the tree holds a token whose offsets reach
// past the end of the source given to [WithSource]: the wrong source, or a node
// taken from another parse. Put a [Clone] of such a node in the tree.
var ErrNotInSource = errors.New("the tree holds a token past the end of the source it is rendered from")

// collection describes the collection that holds an inserted entry:
// how to reach its siblings, and whether a comma or a line break separates them.
type collection struct {
	siblings func(int) Node
	flow     bool
	// seq is true for a block sequence, where an inserted element needs a "-" of its own.
	seq bool
	// dash returns the offset of the "-" of element j, and false for an element the document does not hold.
	// It is nil outside a block sequence.
	dash func(j int) (int, bool)
}

// writeFlowEntry writes an inserted entry inside "{...}" or "[...]", and separates it from the others with ", ".
//
// Before an entry of the document, it writes the text and then the separator.
// After the last one, or in a collection that was empty, it writes at the cursor,
// which is before the closing bracket that the collection writes after its entries.
func (r *Renderer) writeFlowEntry(vw *verbatimWriter, text string, coll collection, i int) {
	// Return ErrInsert for a node that cannot be written on one line, because a break would corrupt the collection.
	// One such node is a scalar that the document wrote over several lines, which keeps its block header.
	if strings.ContainsAny(text, "\n\r") {
		vw.err = fmt.Errorf("%w: %q cannot go inside a flow collection, it spans lines",
			ErrInsert, strings.SplitN(text, "\n", 2)[0])

		return
	}

	if next, found := nextFlowFromSource(coll.siblings, i); found {
		vw.settleGap(next.from)
		vw.upTo(next.from)
		vw.raw(text + ", ")

		return
	}

	if _, found := lastFromSource(coll.siblings, i); found {
		vw.raw(", " + text)

		return
	}

	vw.raw(text)
}

// nextFlowFromSource returns the extent of the first entry after i that the document holds,
// without the comma before it.
//
// A flow mapping entry holds the comma before it in MappingValueNode.CollectEntry, so its extent starts at that comma.
// An entry inserted there would go before a comma that already separates two other entries.
// So the extent returned starts at the key.
func nextFlowFromSource(siblings func(int) Node, i int) (extent, bool) {
	for j := i + 1; ; j++ {
		sibling := siblings(j)
		if sibling == nil {
			return noExtent, false
		}
		span := sourceExtent(sibling)
		if !span.found() {
			continue
		}

		entry, isEntry := sibling.(*MappingValueNode)
		if !isEntry || entry.CollectEntry == nil || !entry.CollectEntry.FromSource() {
			return span, true
		}
		if key := sourceExtent(entry.Key); key.found() {
			return key, true
		}

		return span, true
	}
}

// nextFromSource returns the extent of the first sibling after i that the document holds.
func nextFromSource(siblings func(int) Node, i int) (extent, bool) {
	for j := i + 1; ; j++ {
		next := siblings(j)
		if next == nil {
			return noExtent, false
		}
		if span := sourceExtent(next); span.found() {
			return span, true
		}
	}
}

// lastFromSource returns the extent of the nearest sibling before i that the document holds.
func lastFromSource(siblings func(int) Node, i int) (extent, bool) {
	for j := i - 1; j >= 0; j-- {
		if span := sourceExtent(siblings(j)); span.found() {
			return span, true
		}
	}

	return noExtent, false
}

// lastNodeFromSource returns the nearest sibling before i that the document holds, or nil.
func lastNodeFromSource(siblings func(int) Node, i int) Node {
	for j := i - 1; j >= 0; j-- {
		if n := siblings(j); sourceExtent(n).found() {
			return n
		}
	}

	return nil
}

// endsOnBlockScalar reports whether the last node that n writes is a "|" or ">" scalar.
// It looks through block collections, anchors and tags.
func endsOnBlockScalar(n Node) bool {
	for range maxUnwrapDepth {
		switch v := n.(type) {
		case *LiteralNode:
			return true
		case *MappingValueNode:
			n = v.Value
		case *MappingNode:
			if len(v.Values) == 0 || v.IsFlowStyle {
				return false
			}
			n = v.Values[len(v.Values)-1]
		case *SequenceNode:
			if len(v.Values) == 0 || v.IsFlowStyle {
				return false
			}
			n = v.Values[len(v.Values)-1]
		case *AnchorNode:
			n = v.Value
		case *TagNode:
			n = v.Value
		default:
			return false
		}
	}

	return false
}

// blankLinesFrom returns the offset past the blank lines at the offset at, which hold only spaces and tabs.
func (vw *verbatimWriter) blankLinesFrom(at int) int {
	end := at
	for i := at; i < len(vw.src); i++ {
		switch vw.src[i] {
		case ' ', '\t':
		case '\n', '\r':
			i = afterBreak(vw.src, i) - 1
			end = i + 1
		default:
			return end
		}
	}

	return len(vw.src)
}

func mappingSiblings(values []*MappingValueNode) func(int) Node {
	return func(i int) Node {
		if i < 0 || i >= len(values) {
			return nil
		}

		return values[i]
	}
}

func sliceSiblings(values []Node) func(int) Node {
	return func(i int) Node {
		if i < 0 || i >= len(values) {
			return nil
		}

		return values[i]
	}
}

// Verbatim writes n back as its document wrote it, and lays out the nodes that are not in the source.
//
// It needs [WithSource].
// It writes an inserted node by [Renderer.Render]'s rules, indented like its neighbours,
// and the rest of the document keeps its own layout.
//
// You may also assign over a node.
// Verbatim writes the new MappingValueNode.Key, MappingValueNode.Value or DocumentNode.Body in place of the old one.
// Assigning to MappingNode.Values[i] or SequenceNode.Values[i] removes the old entry with its lines,
// and inserts the new one in its place.
//
// A comment the parser attached to a replaced node goes with it.
// In "a: 1 # note" the value holds the note, so set the note on the new value to keep it.
//
// Change a comment of the document with [CommentNode.Replace], and remove it with [CommentNode.Remove].
// Both keep the token that locates the comment in the source.
// Assigning another group to the field loses that token, and [Node.SetComment] returns an error instead.
// Setting a comment where the document has none adds one,
// above the node or at the end of its line, depending on the slot.
//
// Verbatim never drops an added comment silently.
// [Node.SetComment] returns an error on a node that can hold none:
// a null the document does not write, and a [CommentGroupNode].
//
// A comment goes above the node when the node's line has no room for it,
// because the line already ends on a comment or a scalar runs across it onto the next.
// "a: 1 # old" with a comment set on the key comes back as "# c" over "a: 1 # old".
// A group of several lines set beside a block scalar goes above the line of its header:
// "k: |" with "# c" and "# d" comes back as "# c" over "# d" over "k: |".
//
// When a comment fits in neither place,
// because the node starts partway along a line, Verbatim returns an error naming the comment.
// A tree that parsed cleanly can therefore fail to render after you add a comment to it.
// [Renderer.Render] lays the same tree out by depth and places the comment.
//
// Removing a mapping entry, a sequence entry or a document drops its lines, with the comments above it.
// Verbatim copies the source in one forward pass, so it returns [ErrMove] for a tree that holds nodes in another order,
// and [ErrRemove] for a node removed from inside a line, such as an entry of a flow collection.
//
// Verbatim writes to w as it copies, so on [ErrMove], [ErrRemove] or [ErrInsert] w may hold a part of the document.
// Render into a buffer to write all or nothing.
//
// Use [Renderer.Render] to lay a whole tree out by its depth, or to write a tree that has no source.
func (r *Renderer) Verbatim(w io.Writer, n Node) error {
	if r.layout != LayoutDefault {
		return ErrVerbatimLayout
	}
	if r.src == nil || n == nil {
		return nil
	}
	span := sourceExtent(n)
	if !span.found() {
		return nil
	}
	if !span.fits(len(r.src)) {
		return ErrNotInSource
	}

	edits, above, hoisted, fits := collectEdits(n, r.src)
	if !fits {
		return ErrNotInSource
	}
	vw := &verbatimWriter{
		w: w, fn: r.transform, src: r.src, cursor: span.from,
		edits: edits, above: above, hoisted: hoisted, roots: []Node{n},
	}
	r.write(vw, n)
	vw.upTo(span.to)
	vw.flushEdits()

	return vw.err
}

// VerbatimFile writes a whole file back as it was read, the text around its
// documents included.
//
// On an error, w may hold a part of the file, as in [Renderer.Verbatim].
func (r *Renderer) VerbatimFile(w io.Writer, f *File) error {
	if r.layout != LayoutDefault {
		return ErrVerbatimLayout
	}
	if r.src == nil || f == nil {
		return nil
	}
	spans := make([]extent, len(f.Docs))
	for i, doc := range f.Docs {
		spans[i] = sourceExtent(doc)
		if spans[i].found() && !spans[i].fits(len(r.src)) {
			return ErrNotInSource
		}
	}

	vw := &verbatimWriter{
		w: w, fn: r.transform, src: r.src,
		above: map[*CommentNode]bool{}, hoisted: map[Node][]*CommentNode{},
	}
	for _, doc := range f.Docs {
		vw.roots = append(vw.roots, doc)
		edits, above, hoisted, fits := collectEdits(doc, r.src)
		if !fits {
			return ErrNotInSource
		}
		vw.edits = append(vw.edits, edits...)
		for comment := range above {
			vw.above[comment] = true
		}
		maps.Copy(vw.hoisted, hoisted)
	}
	if len(vw.edits) > 1 {
		sort.SliceStable(vw.edits, func(i, j int) bool { return vw.edits[i].at < vw.edits[j].at })
	}

	for i, doc := range f.Docs {
		if spans[i].found() {
			vw.refuseMoved(doc, spans[i])
		}
		r.write(vw, doc)
	}
	// The scanner opens no token on the line break that ends a document, so no token writes this last stretch.
	vw.settleGap(len(r.src))
	vw.upTo(len(r.src))
	vw.flushEdits()

	return vw.err
}
