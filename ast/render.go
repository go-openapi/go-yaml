// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/go-yaml/token"
)

// DefaultIndent is the number of spaces one level of nesting adds.
const DefaultIndent = 2

// RenderOption configures a Renderer.
type RenderOption func(*Renderer)

// WithIndent sets how many spaces one level of nesting adds. Values below one
// are ignored: YAML block structure needs at least one space to exist.
func WithIndent(spaces int) RenderOption {
	return func(r *Renderer) {
		if spaces >= 1 {
			r.indent = spaces
		}
	}
}

// WithIndentSequence controls whether a block sequence under a mapping key is indented beneath it.
// By default it is not, which is the customary YAML layout.
func WithIndentSequence(on bool) RenderOption {
	return func(r *Renderer) { r.indentSequence = on }
}

// WithComments controls whether comments are written. They are, by default.
func WithComments(on bool) RenderOption {
	return func(r *Renderer) { r.comments = on }
}

// WithAliasTargets renders each alias as the node its anchor names,
// taking the nodes from anchors keyed by anchor name and otherwise from [AliasNode.Target], which the parser fills.
// Without this option, or when neither holds the name, an alias renders as "*name".
//
// Pass an empty map to resolve from the tree alone.
// Fill the map for a tree built by hand, or for anchors from another document.
// The decoder passes the anchors it has collected,
// so that a custom UnmarshalYAML receives the value of an alias and not a reference it cannot look up.
func WithAliasTargets(anchors map[string]Node) RenderOption {
	return func(r *Renderer) {
		r.aliasTargets = anchors
		r.resolving = make(map[string]bool, len(anchors))
	}
}

// Renderer turns an AST back into YAML text.
//
// Build one with [NewRenderer] and its options.
// The encoder uses the same renderer.
//
// [Renderer.Render] indents a node by its depth in the tree.
// It does not use the positions recorded when the document was read, because an edit makes them stale.
// Parsing the rendered text and rendering it again gives the same text.
type Renderer struct {
	indent         int
	comments       bool
	indentSequence bool
	// aliasTargets holds the node each anchor names, and resolving holds the names of the anchors being rendered.
	// Both are nil unless [WithAliasTargets] was passed.
	// Build a Renderer that has them for each call, and do not share it.
	// bare() copies the struct and not the maps, so a nested call sees the names already being rendered.
	aliasTargets map[string]Node
	resolving    map[string]bool
	// src is the document a tree was parsed from, for [Renderer.Verbatim].
	// It is nil unless [WithSource] was passed.
	src []byte
	// transform receives each stretch of a verbatim rendering.
	// It is nil unless [WithTransform] was passed.
	transform TransformFunc
	// forceFlow writes every collection as "{a: 1}" or "[1, 2]", whatever the node's own style.
	// It is set for a node written into a flow collection, where a line break would end the collection.
	// See [Renderer.flowing].
	forceFlow bool
	// inFlow records that the node is an entry of a flow collection,
	// where a plain scalar ends at ',', ']' or '}', and '[' or '{' opens a collection.
	// forceFlow alone does not mean this:
	// it is also set to write a block key on one line, and a scalar in that key is in block context.
	// See [Renderer.entryOfFlow].
	inFlow bool
	// hoisted is a block scalar whose comment group is already written, above the line that holds its header.
	// See [Renderer.unhoisted].
	hoisted *LiteralNode
	// atMargin is true when the node being rendered starts in column 0:
	// a document's own scalar, or a key of the block mapping that is a document's own node.
	// A plain scalar there that reads "--- x" or "..." opens or closes a document.
	atMargin bool
	// layout is set by [WithLayout]; [LayoutDefault] keeps each node's own style.
	layout Layout
}

// defaultRenderer and bareRenderer back the String methods of the composite
// node types. They hold no state, so one of each serves the whole package.
var (
	defaultRenderer = NewRenderer()
	bareRenderer    = NewRenderer(WithComments(false))
)

// NewRenderer returns a Renderer with two-space indentation and comments on.
func NewRenderer(opts ...RenderOption) *Renderer {
	r := &Renderer{indent: DefaultIndent, comments: true}
	for _, opt := range opts {
		opt(r)
	}

	return r
}

// Render writes n to w.
func (r *Renderer) Render(w io.Writer, n Node) error {
	if r.layout.kyaml() {
		return r.renderKYAML(w, n)
	}
	lw := lineWriter{w: w}
	r.fromMargin(n).render(n).withoutLead().writeTo(&lw, 0)

	return lw.err
}

// String renders n and returns the text.
//
// The first line of n has no indentation, and the lines nested under it are indented from there.
// To place the result in an indented block, add the indentation yourself.
//
// The first line starts in column 0, so a plain scalar there opening with "---"
// or "..." comes out quoted, as it does at the top of a document: written plain,
// it reads back as a document marker.
//
// String does not write a blank line the author left above n.
func (r *Renderer) String(n Node) string {
	return r.fromMargin(n).render(n).withoutLead().string()
}

// File renders a whole file.
// A [File] is not a [Node], so String does not accept one.
func (r *Renderer) File(n *File) string {
	docs := make([]rendered, 0, len(n.Docs))
	for _, doc := range n.Docs {
		// An empty document adds nothing, not even a blank line.
		if piece := r.render(doc); !piece.empty() {
			docs = append(docs, piece)
		}
	}
	if len(docs) == 0 {
		return ""
	}
	// Drop a blank line above the first node, which may remain after a comment over it is dropped.
	// "# c" over a blank over "a: 1", rendered without comments, would give "\na: 1", and that text renders as "a: 1".
	docs[0] = docs[0].withoutLead()

	// Add the final line break here.
	// A node's rendering never ends in one, so that it can be placed anywhere.
	return join(sepNone, joinAll(sepBreak, docs), leaf("\n")).string()
}

// RenderFile writes every document of f to w. Under [LayoutKYAML] each document opens with "---" and ends with a
// line break.
func (r *Renderer) RenderFile(w io.Writer, f *File) error {
	if r.layout.kyaml() {
		return r.fileKYAML(w, f)
	}
	_, err := io.WriteString(w, r.File(f))

	return err
}

// text renders n with the receiver's margin, for the renderer's own use.
// Callers outside the renderer use String, which starts in column 0.
func (r *Renderer) text(n Node) string {
	return r.render(n).string()
}

// fromMargin returns a Renderer for n written in column 0:
// a document's own node, or the root that String and Render write.
// A scalar starts in that column, and so do the keys of a block mapping.
// See [Renderer.atMargin].
func (r *Renderer) fromMargin(n Node) *Renderer {
	switch node := n.(type) {
	case *StringNode:
		return r.withMargin(true)
	case *MappingNode:
		if !r.flowsInline(node.IsFlowStyle) {
			return r.withMargin(true)
		}
	}

	return r
}

// bare returns a Renderer that writes no comments.
// Use it inside a key, where a comment would read back as part of the key.
func (r *Renderer) bare() *Renderer {
	if !r.comments {
		return r
	}

	bare := *r
	bare.comments = false

	return &bare
}

// flowing returns a Renderer that writes every collection in flow style.
//
// A node inserted into "{...}" or "[...]" must be written on one line:
// in block layout, its first line break would close the collection.
// flowing copies the Renderer and does not set IsFlowStyle on the nodes, so the caller's tree does not change.
func (r *Renderer) flowing() *Renderer {
	if r.forceFlow {
		return r
	}

	flowing := *r
	flowing.forceFlow = true

	return &flowing
}

// entryOfFlow returns a Renderer for an entry of a flow collection.
// It writes collections in flow style, as [Renderer.flowing] does,
// and quotes a plain scalar that holds a flow indicator.
func (r *Renderer) entryOfFlow() *Renderer {
	if r.forceFlow && r.inFlow {
		return r
	}

	entry := *r
	entry.forceFlow = true
	entry.inFlow = true

	return &entry
}

// flowsInline reports whether a collection is written on one line.
func (r *Renderer) flowsInline(flowStyle bool) bool {
	return r.forceFlow || flowStyle && r.layout != LayoutBlock
}

// endsOnAComment reports whether n renders with a comment at the end of its last line.
// Text written after it would read back as part of the comment.
//
// It looks through the properties before a node, since an anchor and a tag render their value on their own line.
func endsOnAComment(n Node) bool {
	for range maxPropertyDepth {
		if n == nil {
			return false
		}
		if !n.GetComment().Blank() {
			return true
		}
		if _, isComment := n.(*CommentGroupNode); isComment {
			// The node is itself a comment: the parser makes one the value of a property with nothing after it.
			// "&a2" over "# x" gives an anchor whose value is the comment group.
			return true
		}
		switch node := n.(type) {
		case *AnchorNode:
			// Renderer.anchor writes the name's comment in the place of the anchor's own, so it also ends the line.
			// Without this, "- # c2" over "&a2" over "# " gives "- &a2 #  # c2".
			if node.Name != nil && !node.Name.GetComment().Blank() {
				return true
			}
			n = node.Value
		case *TagNode:
			n = node.Value
		case *LiteralNode:
			// A comment set on the content is written on the header's line too.
			return !blockComment(node).Blank()
		default:
			return false
		}
	}

	return false
}

// maxPropertyDepth bounds the walk through the properties before a node.
const maxPropertyDepth = 64

// standsAbove returns the [BaseNode.HeadComment] of n, or nil.
// headCommentOf differs: it returns a mapping entry's own Comment.
func standsAbove(n Node) *CommentGroupNode {
	carrier, ok := n.(headCommented)
	if !ok {
		return nil
	}

	return present(carrier.GetHeadComment())
}

// headCommented is implemented by a node with a [BaseNode.HeadComment].
// Every node type in this package embeds BaseNode and so implements it.
// GetHeadComment is not a method of [Node], so that the interface does not grow.
type headCommented interface {
	GetHeadComment() *CommentGroupNode
}

// render builds the pieces of n's text, without writing them.
//
// It returns pieces and not text,
// so that a parent can indent a child and check whether it spans lines without building it twice.
// A node type that still builds a string returns it as a single leaf, which is correct and costs no more than before.
func (r *Renderer) render(n Node) rendered {
	if n == nil {
		return rendered{}
	}
	if lit, group := r.unhoisted(n); lit != nil {
		// The comment group is not written yet, so write it above n.
		return join(sepBreak, leaf(r.commentGroup(group)), r.hoisting(lit).render(n))
	}

	return r.withHeadComment(n, r.renderNode(n))
}

// withHeadComment writes the head comment of n above body, the rendering of n.
//
// The parser sets [BaseNode.HeadComment] only when the node's other comment field is already taken.
// Such a node has two comments, and without withHeadComment only one would render.
// Do not move the comments of the other field above their node:
// they are already in the right place, and a dozen Test Suite documents would stop round-tripping.
func (r *Renderer) withHeadComment(n Node, body rendered) rendered {
	if !r.comments {
		return body
	}
	carrier, ok := n.(headCommented)
	if !ok {
		return body
	}
	cm := carrier.GetHeadComment()
	if cm.Blank() {
		return body
	}

	return join(sepBreak, leaf(r.commentGroup(cm)), body)
}

func (r *Renderer) renderNode(n Node) rendered {
	if alias, ok := n.(*AliasNode); ok && r.aliasTargets != nil {
		return leaf(r.alias(alias))
	}

	switch node := n.(type) {
	case *DocumentNode:
		return r.document(node)
	case *MappingNode:
		return r.mapping(node)
	case *MappingValueNode:
		return r.mappingValue(node)
	case *MappingKeyNode:
		return r.mappingKey(node)
	case *SequenceNode:
		return r.sequence(node)
	case *AnchorNode:
		return leaf(r.anchor(node))
	case *TagNode:
		return leaf(r.tag(node))
	case *LiteralNode:
		if r.forceFlow {
			// A flow collection cannot hold a block scalar.
			return leaf(strconv.Quote(node.Value.Value))
		}

		return leaf(r.literal(node))
	case *StringNode:
		return leaf(r.stringNode(node))
	case *DirectiveNode:
		return leaf(r.directive(node))
	case *CommentGroupNode:
		return leaf(r.commentGroup(node))
	default:
		// Scalars, aliases and the other nodes that take one line and hold no nested node.
		// Their own String needs no indentation.
		if key, ok := n.(MapKeyNode); ok && !r.comments {
			return leaf(key.stringWithoutComment())
		}

		return leaf(n.String())
	}
}

// documentParts is the number of parts of a document: its "---", its body and its "...".
const documentParts = 3

func (r *Renderer) document(n *DocumentNode) rendered {
	parts := make([]rendered, 0, documentParts)
	if n.Start != nil {
		parts = append(parts, r.withComment(leaf(n.Start.Value), n.StartComment))
	}
	if n.Body != nil {
		parts = append(parts, join(sepNone, r.documentBody(n.Body), r.footComment(n.FootComment)))
	}
	if n.End != nil {
		parts = append(parts, r.withComment(leaf(n.End.Value), n.EndComment))
	}

	return joinAll(sepBreak, parts)
}

func (r *Renderer) mapping(n *MappingNode) rendered {
	if len(n.Values) == 0 {
		return r.withComment(leaf("{}"), n.Comment)
	}
	if r.flowsInline(n.IsFlowStyle) {
		values := make([]Node, 0, len(n.Values))
		for _, value := range n.Values {
			values = append(values, value)
		}
		comments := flowComments{start: n.StartComment, foot: n.FootComment}
		if r.flowCarriesComments(values, comments) {
			return r.withComment(leaf(r.flowBlock("{", "}", values, comments)), n.Comment)
		}

		entries := make([]string, 0, len(n.Values))
		for _, value := range n.Values {
			entries = append(entries, r.flowEntry(value, false))
		}

		return r.withComment(leaf("{"+strings.Join(entries, ", ")+"}"), n.Comment)
	}

	lines := make([]rendered, 0, len(n.Values)+2)
	if r.comments {
		lines = append(lines, r.commentsAbove(n.IsFlowStyle, n.Comment, n.StartComment)...)
	}
	for _, value := range n.Values {
		lines = append(lines, r.render(value))
	}
	if r.comments && !n.FootComment.Blank() {
		lines = append(lines, join(sepNone, leaf(blankLineBefore(n.FootComment)), r.render(n.FootComment)))
	}

	return joinAll(sepBreak, lines)
}

func (r *Renderer) mappingValue(n *MappingValueNode) rendered {
	var key rendered
	_, explicit := n.Key.(*MappingKeyNode)
	if !explicit {
		// An explicit key is rendered below.
		// Rendering it here too would double the cost for each key nested in a key.
		key = leaf(r.implicitKey(n.Key))
	}
	// Only the key can be in column 0, and nothing after it.
	r = r.withMargin(false)

	// Keep a blank line before an entry: the author wrote it to group entries.
	// Unlike a column, it does not grow when a document is read and written repeatedly.
	var head rendered
	if r.comments && !n.Comment.Blank() {
		// The gap above the entry goes above the comment, because the comment now comes first.
		// A gap between the comment and the key stays below the comment.
		head = join(sepNone, leaf(blankLineBefore(n.Comment)), r.render(n.Comment), leaf("\n"+blankLineBefore(n.Key)))
	} else {
		head = leaf(blankLineBefore(n.Key))
	}
	if lit, group := r.unhoisted(n.Value); lit != nil {
		head = join(sepNone, head, leaf(r.commentGroup(group)+"\n"))
		r = r.hoisting(lit)
	}

	if explicit {
		// The ':' goes on its own line.
		// In "? a: b", YAML reads the whole of "a: b" as the key.
		//
		// A comment written on that ':' line goes back on it, because no other place works.
		// On the value it would become a head comment, and take the slot of a comment written under the ':'.
		// Above the entry it would collide with a comment written above the '?'.
		// The comment takes the rest of the line, so a value of any shape goes below it.
		var lineComment string
		if r.comments && !n.LineComment.Blank() {
			lineComment = " " + r.text(n.LineComment)
		}

		piece := r.render(n.Value)
		value := r.value(n.Value, piece, lineComment != "")
		if r.comments && standsAbove(n.Value) != nil && !value.empty() {
			// As for an implicit key below, a value with a comment above it starts on its own line.
			value = r.below(n.Value, piece)
		} else if lineComment != "" && !value.empty() && !value.leads {
			// The comment takes the rest of the ':' line, so the value starts on its own line.
			// Renderer.value lets a plain scalar share the line of a commented key,
			// which is right when the comment follows the value.
			// Here the comment comes first, and the value would read back as part of it.
			value = r.below(n.Value, piece)
		}

		body := join(sepNone, r.render(n.Key), leaf("\n:"), leaf(lineComment), value)

		return join(sepNone, head, body, r.footComment(n.FootComment))
	}

	// A comment on the key goes after the ':'.
	// Before the ':', it would read back as part of the key.
	comment := r.keyComment(n.Key)
	piece := r.render(n.Value)
	value := r.value(n.Value, piece, comment != "")
	if r.comments && !value.empty() &&
		(standsAbove(n.Value) != nil || (comment != "" && endsOnAComment(n.Value))) {
		// The value starts on its own line in two cases.
		//
		// First, when it has a comment above it, which cannot go after the ':'.
		// The value would then be below the comment in column 0, outside the mapping,
		// and the document would not read back: "k:" over "  # c1" over "  v # c2" would give "k: # c1" over "v # c2".
		//
		// Second, when the key has a comment and the value already ends its line with one.
		// Two comments on one line read back as a single comment:
		// "key: # Comment" over "        # lines" over "  value" would give "key: value # lines # Comment".
		value = r.below(n.Value, piece)
	}
	if comment == "" {
		// The parser records a comment on the key's line, above a block, on the block and not on the key.
		// Put it back on the key's line.
		comment, value = r.hoistBlockComment(n.Key, n.Value, value)
	}

	var inline, trailing rendered
	switch {
	case comment == "":
	case value.leads:
		inline = leaf(" " + comment)
	default:
		trailing = leaf(" " + comment)
	}

	colon := r.colonAfter(n.Key)
	if implicitKeyTooLong(key.text, colon) {
		// Write an explicit key, "? k" over ": v", which has no length limit.
		// In a flow collection the line break becomes a space: "{? k : v}".
		return join(sepNone, head, leaf("? "), key, leaf("\n:"), inline, value, trailing,
			r.footComment(n.FootComment))
	}

	return join(sepNone, head, key, leaf(colon), inline, value, trailing,
		r.footComment(n.FootComment))
}

// implicitKey renders a key written before its ':' on one line.
//
// An implicit key cannot span lines, so implicitKey double-quotes a string that would render as a "|" block,
// and writes its line breaks as escapes.
// Flattening the block onto the key's line would give "|-   a   b: 1" for "a\nb", which does not parse.
// An explicit "?" key may still be a block, and takes the MappingKeyNode path.
func (r *Renderer) implicitKey(key Node) string {
	if s, ok := key.(*StringNode); ok && blockScalarHeader(s) != "" {
		return strconv.Quote(s.Value)
	}

	// A collection key stays in flow style under every layout.
	// On one line, a block collection reads as something else ("- a - b:").
	return r.bare().flowing().inline(key)
}

// maxImplicitKey is the maximum length of an implicit key in YAML 1.2, in characters (productions 154 and 155).
// It counts the key as written and the space before its ':'.
// libyaml and the readers built on it, go.yaml.in/yaml/v3 among them,
// reject a longer key in a block mapping and in a flow mapping.
const maxImplicitKey = 1024

// implicitKeyTooLong reports whether a key written as key, followed by colon, takes more than maxImplicitKey
// characters before its ':'.
func implicitKeyTooLong(key, colon string) bool {
	if len(key)+len(colon)-1 <= maxImplicitKey {
		// A character takes at least one byte, so this many bytes cannot hold too many characters.
		return false
	}

	return utf8.RuneCountInString(key)+len(colon)-1 > maxImplicitKey
}

// colonAfter returns the ':' that ends a key, with a space before it when the key needs one.
//
// An anchor name, an alias name and a tag shorthand may all contain ':',
// so a key that ends with one absorbs a ':' written directly after it.
// "&a: v" puts the anchor "a:" on the scalar v, and "&a : v" puts the anchor "a" on the empty key of a mapping.
func (r *Renderer) colonAfter(key Node) string {
	if r.absorbsColon(key) {
		return " :"
	}
	return ":"
}

func (r *Renderer) absorbsColon(n Node) bool {
	switch nn := n.(type) {
	case *AliasNode:
		// An alias always ends with its name.
		return true
	case *AnchorNode:
		return r.endsOnProperty(nn.Value)
	case *TagNode:
		return r.endsOnProperty(nn.Value)
	}
	return false
}

// endsOnProperty reports whether a property with the value n ends its line.
// It does when n is the empty scalar, or another property that ends its line.
func (r *Renderer) endsOnProperty(n Node) bool {
	if n == nil {
		return true
	}
	if r.absorbsColon(n) {
		return true
	}

	switch n.(type) {
	case *MappingNode, *MappingValueNode, *MappingKeyNode, *SequenceNode, *AnchorNode, *TagNode:
		// A collection always writes its brackets or its entries, and an anchor or a tag its name.
		// Rendering n to check would double the cost for each key nested in a key.
		return false
	}

	return r.bare().text(n) == ""
}

// hoistBlockComment removes a block collection's leading comment from the start of its rendered value,
// so that the caller can put it back on the key's line.
// It returns the comment and the rest of the value.
func (r *Renderer) hoistBlockComment(key, n Node, value rendered) (string, rendered) {
	if !r.comments || !value.leads {
		return "", value
	}

	var (
		comment   *CommentGroupNode
		wasInFlow bool
	)
	switch node := n.(type) {
	case *MappingNode:
		if r.flowsInline(node.IsFlowStyle) || len(node.Values) == 0 {
			return "", value
		}
		comment, wasInFlow = firstAbove(node.IsFlowStyle, node.Comment, node.StartComment), node.IsFlowStyle
	case *SequenceNode:
		if r.flowsInline(node.IsFlowStyle) || len(node.Values) == 0 {
			return "", value
		}
		comment, wasInFlow = firstAbove(node.IsFlowStyle, node.Comment, node.StartComment), node.IsFlowStyle
	}
	// LayoutBlock writes a flow collection in block style.
	// Its first comment then goes on the key's line, wherever the source had it:
	// "a: [" over "x" over "] # c" gives "a: # c".
	// A group of several comments stays above the entries.
	toKeyLine := wasInFlow && !comment.Blank() && len(comment.Comments) == 1
	if !toKeyLine && (comment.Blank() || !sameLine(comment, key)) {
		// The comment is on its own line above the block, so it stays there.
		return "", value
	}

	// The comment is the block's first line, with the indentation that value() gave it.
	// Removing a line needs the text, so this is the one place that flattens the pieces early.
	// It costs the subtree, and only for a block whose own comment was written on the key's line.
	_, rest, found := strings.Cut(value.string()[1:], "\n")
	if !found {
		return "", value
	}

	return r.text(comment), leaf("\n" + rest)
}

// sameLine reports whether two nodes were written on the same source line.
//
// A node built in code has no line, and sameLine returns true for it:
// a caller who attaches a comment attaches it to that entry, and not to a line of its own.
func sameLine(a, b Node) bool {
	ta, tb := a.GetToken(), b.GetToken()
	// Line counts from 1, so line 0 means that the encoder built the token.
	// Its position is unknown, so assume it is on the other node's line.
	if ta == nil || tb == nil || ta.Position.Line == 0 || tb.Position.Line == 0 {
		return true
	}

	return ta.Position.Line == tb.Position.Line
}

// keyComment returns the comment carried by a mapping key, rendered, or "".
func (r *Renderer) keyComment(key Node) string {
	if !r.comments {
		return ""
	}
	comment := key.GetComment()
	if comment == nil {
		return ""
	}

	return r.text(comment)
}

// alias renders n as the node its anchor names.
//
// It writes the alias as a reference when its name is already being rendered.
// Otherwise an anchor whose node holds the alias would render forever:
// in "&a1 [*a1]", the inner alias renders as "*a1".
func (r *Renderer) alias(n *AliasNode) string {
	name := n.Value.GetToken().Value
	target := r.aliasTarget(n, name)
	if target == nil || r.resolving[name] {
		return n.String()
	}

	r.resolving[name] = true
	defer delete(r.resolving, name)

	return r.text(target)
}

// deref returns the node an alias names, or n itself when it is not an alias or has no target.
// An alias renders as its target, so the layout checks below must examine the target:
// whether a value fits on the key's line, whether it is a block sequence, whether it carries its own indentation.
//
// It resolves one step, which is enough to find the shape, and does not guard against a cycle.
// [Renderer.alias] does the rendering and has that guard.
func (r *Renderer) deref(n Node) Node {
	alias, ok := n.(*AliasNode)
	if !ok || r.aliasTargets == nil {
		return n
	}

	if target := r.aliasTarget(alias, alias.Value.GetToken().Value); target != nil {
		return target
	}

	return n
}

// aliasTarget returns the node an alias names, from the anchors the caller
// passed or from the alias itself.
//
// The parser sets [AliasNode.Target],
// so a node rendered on its own can resolve its aliases even when the caller's anchors came from somewhere else.
// The decoder passes a custom UnmarshalYAML one node and the anchors of the whole file,
// and without Target an alias whose anchor is outside that node may be in neither.
func (r *Renderer) aliasTarget(n *AliasNode, name string) Node {
	if target := r.aliasTargets[name]; target != nil {
		return target
	}

	return n.Target
}

// value places text, the rendering of n, after the ':' of its key or on the lines below.
// The result includes the space or the line break that separates it from the ':', and is empty for an absent value.
//
// keyCommented reports whether the key has a comment, which takes the rest of the key's line.
// A collection that would fit beside its key then goes below it, so that the comment stays next to its key.
func (r *Renderer) value(n Node, text rendered, keyCommented bool) rendered {
	if n == nil || text.empty() {
		return rendered{}
	}

	shape := r.deref(n)
	spansLines := text.spans
	collection := isCollection(shape)

	// A flow collection fits on the key's line only if it takes one line.
	// A comment inside it forces it onto several, and the lines after the first have no indentation of their own.
	// Its closing bracket would then be in column 0, outside its mapping, and the document would not read back.
	//
	// When the key has a comment, a value of several lines also goes below it, whatever its first node.
	// fitsOnKeyLine returns true for an anchor and a tag, but the comment takes the rest of the key's line.
	// Without this, the comment would go after the last line of the value:
	// "k: # c1" over "&a2" over "- 1" would give "k: &a2" over "- 1 # c1".
	// When the last entry is a block scalar, the comment would go inside its content and change the value.
	if r.fitsOnKeyLine(shape) && (!collection || !spansLines) &&
		(!keyCommented || (!collection && !spansLines)) {
		return text.afterSpace()
	}
	if sequence, ok := shape.(*SequenceNode); ok && !r.flowsInline(sequence.IsFlowStyle) && !r.indentSequence {
		// Without indentSequence, a block sequence under a mapping key takes the key's own indentation:
		// "- item" goes in the column of "key:".
		// Both layouts are legal, and this one is the more common.
		// A flow sequence is a value like any other, and is indented under its key.
		return join(sepNone, leaf("\n"), text)
	}
	// The value starts on its own line, one level in from the key, so a header that states a width counts from there.
	text = r.liftedFrom(n, text, r.indent)

	return join(sepNone, leaf("\n"), text.indentedBy(r.indent))
}

// below places text, the rendering of n, on a line of its own, indented under the marker or the key before it.
//
// Without indentSequence, a block sequence takes its key's own indentation and no extra level.
func (r *Renderer) below(n Node, text rendered) rendered {
	text = r.liftedFrom(n, text, r.indent)
	if sequence, ok := r.deref(n).(*SequenceNode); ok && !r.flowsInline(sequence.IsFlowStyle) && !r.indentSequence {
		return join(sepNone, leaf("\n"), text)
	}

	return join(sepNone, leaf("\n"), text.indentedBy(r.indent))
}

// fitsOnKeyLine reports whether a value goes after its key on the same line.
// It returns false for a value that renders as a block, which goes below the key.
func (r *Renderer) fitsOnKeyLine(n Node) bool {
	switch node := n.(type) {
	case *MappingNode:
		return r.flowsInline(node.IsFlowStyle) || len(node.Values) == 0
	case *SequenceNode:
		return r.flowsInline(node.IsFlowStyle) || len(node.Values) == 0
	case *AnchorNode, *TagNode, *LiteralNode:
		// An anchor or a tag may have a block as its value, but all three start on the key's line.
		return true
	default:
		return true
	}
}

// quotedIfColonEnds returns n with a single-quoted scalar when n is a plain scalar that ends in ':'.
// It looks through the anchors and tags on the scalar, and returns n itself in every other case.
//
// The ':' of a "?" key comes on the next line in a block, and after a space in a flow collection.
// A plain "a:" followed by a space ends at its own ':'.
// Written plain, "{? a:: 1}" would give "{? a: : 1}", which reads as the key "a" and a stray ':'.
// A plain scalar ending in ':' resolves to a string, so "'a:'" holds the same value.
func quotedIfColonEnds(n Node) Node {
	switch nn := n.(type) {
	case *StringNode:
		if nn.Token == nil || nn.Token.Type == token.SingleQuoteType || nn.Token.Type == token.DoubleQuoteType ||
			!strings.HasSuffix(nn.Value, ":") || strings.Contains(nn.Value, "\n") {
			return n
		}
		tk := *nn.Token
		tk.Type = token.SingleQuoteType
		quoted := *nn
		quoted.Token = &tk

		return &quoted
	case *AnchorNode:
		if inner := quotedIfColonEnds(nn.Value); inner != nn.Value {
			wrapped := *nn
			wrapped.Value = inner

			return &wrapped
		}
	case *TagNode:
		if inner := quotedIfColonEnds(nn.Value); inner != nn.Value {
			wrapped := *nn
			wrapped.Value = inner

			return &wrapped
		}
	}

	return n
}

func (r *Renderer) mappingKey(n *MappingKeyNode) rendered {
	r = r.withMargin(false)

	var above string
	if lit, group := r.unhoisted(n.Value); lit != nil {
		above = r.commentGroup(group) + "\n"
		r = r.hoisting(lit)
	}

	keyed := quotedIfColonEnds(n.Value)
	piece := r.render(keyed)
	value := r.entryOf(keyed, piece)
	if value.empty() {
		return leaf(above + n.Start.Value)
	}
	if own := n.GetComment(); r.comments && !own.Blank() && !carriesOwnIndent(r.deref(n.Value)) {
		// The parser leaves the comment of the "?" line on the "?" when the key's node has a comment of its own,
		// as in "? # c8" over "  # c9" over "  - a".
		// Write it back on that line, with the key below it, or the rendering would lose it.
		gap := ""
		if piece.leads {
			gap, piece = "\n", piece.withoutLead()
		}

		return join(sepNone, leaf(above+n.Start.Value+" "+r.text(own)+"\n"+gap), piece.indentedBy(r.indent))
	}
	if value.leads {
		// The key starts below its "?", after a blank line.
		// That takes two breaks: one ends the line of the "?" and the other is the blank line.
		// With only the one the entry carries, the blank line would be lost,
		// and the next rendering would move the key up to the "?" line, so the text would change on every pass.
		return join(sepNone, leaf(above+n.Start.Value+" "), leaf("\n"), value)
	}

	return join(sepNone, leaf(above+n.Start.Value+" "), value)
}

// entry renders a node after a marker that starts its line, "- " or "? ", and indents the later lines to sit under it.
func (r *Renderer) entry(n Node) rendered { return r.entryOf(n, r.render(n)) }

// entryOf is entry for a caller that holds piece, the rendering of n.
func (r *Renderer) entryOf(n Node, piece rendered) rendered {
	if carriesOwnIndent(r.deref(n)) {
		return piece
	}

	if piece.leads {
		// A blank line ends the marker's line, so the node starts on its own line,
		// and takes the same indentation as every other line under the marker.
		// With a hanging indent, its first line would be in column 0, outside the key it belongs to:
		// "?" over a blank line over a mapping would read back as two entries of the document, and not as one key.
		return join(sepNone, leaf("\n"), piece.withoutLead().indentedBy(r.indent))
	}

	// The first line goes after the marker, so only the later lines take the indentation.
	// The writer adds the padding at each line break.
	//
	// The later lines hang by the marker's width and not by the indent.
	// The first line starts after "- ", and the later lines of a mapping or a sequence must be in that same column.
	// With an indent of 4, "- a: 1" over "    b: 2" would put b deeper than a, and would not read back.
	return piece.hangingBy(markerWidth)
}

// sequenceEntry places piece, the rendering of n, after a "- ".
// It reports whether piece started with a blank line, which the caller writes above the "- ".
//
// [Renderer.entry] keeps that blank line after the marker and indents the text by the indent, as a "?" key needs.
// Here the blank line moves above the "- ", so the text follows the dash and hangs by the marker's width.
// With an indent of 4, a blank line over "- ? a" over "  : 1" would put the ':' two columns past the '?',
// and would not parse.
func (r *Renderer) sequenceEntry(n Node, piece rendered) (rendered, bool) {
	if carriesOwnIndent(r.deref(n)) {
		if piece.leads {
			return piece.withoutLead(), true
		}

		return piece, false
	}
	if piece.leads {
		return piece.withoutLead().hangingBy(markerWidth), true
	}

	return piece.hangingBy(markerWidth), false
}

// commentsAbove returns the comments a block collection writes above its entries.
// A collection parsed in flow style and written in block style by [LayoutBlock] has two:
// start, from the line of its opening bracket, and comment, from after its closing one.
// They keep that order.
func (r *Renderer) commentsAbove(flowStyle bool, comment, start *CommentGroupNode) []rendered {
	groups := []*CommentGroupNode{comment, start}
	if flowStyle {
		groups[0], groups[1] = start, comment
	}

	var lines []rendered
	for _, group := range groups {
		if !group.Blank() {
			lines = append(lines, r.render(group))
		}
	}

	return lines
}

// firstAbove returns the first comment group [Renderer.commentsAbove] writes for a collection.
func firstAbove(flowStyle bool, comment, start *CommentGroupNode) *CommentGroupNode {
	if flowStyle && !start.Blank() {
		return start
	}

	return comment
}

// markerWidth is the width of the "- " and "? " markers, after which an entry
// starts on the marker's line.
const markerWidth = 2

func (r *Renderer) sequence(n *SequenceNode) rendered {
	if len(n.Values) == 0 {
		return r.withComment(leaf("[]"), n.Comment)
	}
	if r.flowsInline(n.IsFlowStyle) {
		comments := flowComments{start: n.StartComment, heads: n.ValueHeadComments, foot: n.FootComment}
		if r.flowCarriesComments(n.Values, comments) {
			return r.withComment(leaf(r.flowBlock("[", "]", n.Values, comments)), n.Comment)
		}

		entries := make([]string, 0, len(n.Values))
		for _, value := range n.Values {
			entries = append(entries, r.flowEntry(value, true))
		}

		return r.withComment(leaf("["+strings.Join(entries, ", ")+"]"), n.Comment)
	}

	lines := make([]rendered, 0, len(n.Values)+2)
	if r.comments {
		lines = append(lines, r.commentsAbove(n.IsFlowStyle, n.Comment, n.StartComment)...)
	}
	for i, value := range n.Values {
		// A comment group on a block scalar does not fit on the "- " line.
		er, above := r, ""
		if lit, group := r.unhoisted(value); lit != nil {
			er, above = r.hoisting(lit), r.commentGroup(group)+"\n"
		}

		// A blank line above the value appears as a leading break in the entry's text.
		// It goes above the "- ", and not after it.
		piece := er.render(value)
		entry, lifted := er.sequenceEntry(value, piece)
		comment := r.entryLineComment(n, i)
		var blank string
		if lifted {
			blank = "\n"
		}
		if head := headOf(n, i); r.comments && !head.Blank() {
			if blank == "" {
				// The entry's own token follows the comment, so the author's blank line is recorded on the comment.
				blank = blankLineBefore(head)
			}
			lines = append(lines, join(sepNone, leaf(blank), r.render(head)))
			// A blank line between the comment and the '-' stays there.
			blank = entryBlankLine(n, i)
		} else if blank == "" {
			blank = r.entryGap(n, i, value, head, comment != "")
		}
		if comment != "" && (carriesOwnIndent(value) ||
			!r.fitsOnKeyLine(value) || entry.spans || endsOnAComment(value)) {
			// A comment takes the rest of the dash's line, so a value that does not fit before it goes below.
			//
			// A block scalar goes below it too.
			// On the dash's line, the comment would go after the last line of the scalar's content:
			// "- # c" over "  |2-" over "   x" would give "- |2-" over "   x # c", whose value is " x # c".
			// Below the dash, a width that the header states counts from the sequence: see Renderer.lifted.
			//
			// entry.spans catches an anchor or a tag on a block, since fitsOnKeyLine returns true for both.
			// On the dash's line, the comment would go after the last line of the block:
			// "- # c" over "&a2" over a mapping with a folded scalar would put the comment inside the scalar's content.
			// Renderer.value handles the same shape under a mapping key.
			//
			// endsOnAComment catches a value that ends its line with a comment of its own.
			// Two comments on one line read back as a single comment:
			// "- # c1" over "  &a q # c2" would give "- &a q # c2 # c1", and lose one.
			lines = append(lines,
				leaf(blank+above+"-"+comment),
				er.liftedFrom(value, piece, r.indent).indentedBy(r.indent))

			continue
		}
		lines = append(lines, join(sepNone, leaf(blank+above+"- "), entry, leaf(comment)))
	}
	if r.comments && !n.FootComment.Blank() {
		lines = append(lines, join(sepNone, leaf(blankLineBefore(n.FootComment)), r.render(n.FootComment)))
	}

	return joinAll(sepBreak, lines)
}

// entryGap returns the blank line the author left above entry i of n, when no head comment is rendered to carry it.
// value is the entry's value.
//
// commented reports whether the entry's '-' line has a comment.
// A blank line above the value is then inside the entry, below that comment,
// and entryGap drops it, as the renderer does after "a: # c" or a bare "-".
// Writing it above the '-' would change the text on the next render:
// "- # c" over a blank over "  e" would give a blank line over "- e # c",
// and the next parse would drop that leading break.
func (r *Renderer) entryGap(n *SequenceNode, i int, value Node, head *CommentGroupNode, commented bool) string {
	// A head comment that the caller removed still records the author's gap, and nothing else does:
	// the entry's own token is below the comment, and not below the blank line.
	if r.comments && head != nil {
		if blank := blankAboveComment(head); blank != "" {
			return blank
		}
	}
	// Read the gap from the entry's first token, and then from the '-'.
	// An empty entry has no token of its own, so its gap is only on the '-':
	// without that fallback, ": &1" over a blank over "-" over "? \"\"" would lose the blank line.
	if commented {
		return entryBlankLine(n, i)
	}
	if blank := blankLineBefore(value); blank != "" {
		return blank
	}

	return entryBlankLine(n, i)
}

// headOf returns the comment written above the entry at index i, or nil.
func headOf(n *SequenceNode, i int) *CommentGroupNode {
	if i >= len(n.ValueHeadComments) {
		return nil
	}

	return n.ValueHeadComments[i]
}

// blankAboveComment returns the blank line the author left above a comment group, or "".
// It reads the group's first comment, even when that comment is removed.
//
// CommentGroupNode.GetToken reads only the comments still written, which the rest of the renderer needs.
// Here [CommentNode.Remove] has emptied the group, and the gap above it still belongs to the document:
// "- a" over a blank over "# head" over "- b" keeps its blank line when the comment is removed.
func blankAboveComment(c *CommentGroupNode) string {
	if c == nil || len(c.Comments) == 0 {
		return ""
	}
	if tk := c.Comments[0].Token; tk != nil && tk.BlankLineAbove() {
		return "\n"
	}

	return ""
}

// entryBlankLine returns the blank line an author left above the '-' of the
// entry at index i, or "".
func entryBlankLine(n *SequenceNode, i int) string {
	if i >= len(n.Entries) || n.Entries[i] == nil || n.Entries[i].Start == nil {
		return ""
	}
	if n.Entries[i].Start.BlankLineAbove() {
		return "\n"
	}

	return ""
}

// entryLineComment returns the comment written on the entry's own line.
//
// The entry holds this comment because its value may be on a line below, or absent.
// No other node holds it, so a renderer that does not read the entries drops it.
func (r *Renderer) entryLineComment(n *SequenceNode, i int) string {
	if !r.comments || i >= len(n.Entries) || n.Entries[i] == nil {
		return ""
	}

	comment := n.Entries[i].LineComment
	if comment.Blank() {
		return ""
	}

	return " " + r.text(comment)
}

func (r *Renderer) anchor(n *AnchorNode) string {
	// Render the name without its comment, and put the comment at the end of the line with the anchor's own.
	//
	// The parser puts a comment written beside an anchor on the name.
	// Rendering the name with it would put the value inside the comment:
	// "&a # beside" over "  q" would give "&a # beside q", which reads back as null.
	// A tag does not need this, because its comment comes with the value.
	own := firstComment(n.Comment, n.Name.GetComment())

	return r.withOwnComment(own, r.prefixed("&"+r.bare().text(n.Name), n.Value, own))
}

// blockComment returns the comment a block scalar writes on its header's line:
// its own, then the one set on its content.
//
// The content of a block scalar is text, so a comment set on [LiteralNode.Value] is written as the scalar's own.
// The parser never sets one there, but a caller may.
// When both have a comment, blockComment returns both as one group, which is too long for the header's line.
func blockComment(n *LiteralNode) *CommentGroupNode {
	var content *CommentGroupNode
	if n.Value != nil {
		content = n.Value.GetComment()
	}

	switch {
	case content.Blank():
		return n.Comment
	case n.Comment.Blank():
		return content
	}

	return &CommentGroupNode{Comments: append(append([]*CommentNode{}, n.Comment.Comments...), content.Comments...)}
}

// firstComment returns own, or borrowed when own writes nothing.
//
// Two comments cannot share the end of one line: they read back as a single comment.
func firstComment(own, borrowed *CommentGroupNode) *CommentGroupNode {
	if !own.Blank() {
		return own
	}

	return present(borrowed)
}

func (r *Renderer) tag(n *TagNode) string {
	if n.Implicit {
		// The parser resolved this type and the document has no tag, so write none.
		// See TagNode.Implicit.
		return r.withOwnComment(n.Comment, r.text(n.Value))
	}

	return r.withOwnComment(n.Comment, r.prefixed(n.Start.Value, n.Value, n.Comment))
}

// withOwnComment writes a property's own comment at the end of the property's line, the first line of text.
//
// A comment beside an anchor is usually on its name, and one beside a tag on its value.
// The property node may also carry one itself, and rendering only the marker would drop it.
// "!!null # c1" and "- &a2 !!seq # c2" have such a comment, while in "!!null null # c1" it is on the scalar.
// newMappingValueNode also puts one on an anchor that is the value of an explicit key,
// as in "? a" over ": # c3" over "  &a2 v".
//
// The comment always fits on the first line.
// A property with a comment of its own has either no value or a block below it, and never a value beside it.
func (r *Renderer) withOwnComment(comment *CommentGroupNode, text string) string {
	if !r.comments || comment.Blank() {
		return text
	}

	head, rest, wrapped := strings.Cut(text, "\n")
	head = addCommentString(head, comment)
	if !wrapped {
		return head
	}

	return head + "\n" + rest
}

// prefixed renders a node after its marker, an anchor name or a tag.
// The marker is on its own line when the value is a block.
// own is the comment that withOwnComment writes at the end of the marker's line,
// and decides whether the value may share that line.
func (r *Renderer) prefixed(marker string, value Node, own *CommentGroupNode) string {
	return r.prefixedAt(marker, value, own, 0)
}

// prefixedAt does the work of [Renderer.prefixed] for a marker
// whose line starts lift columns in from the enclosing node.
// See [Renderer.lifted].
func (r *Renderer) prefixedAt(marker string, value Node, own *CommentGroupNode, lift int) string {
	if value == nil {
		return marker
	}
	r = r.withMargin(false)

	var text string
	if lift > 0 {
		// A marker does not enclose its value.
		// In "&a |2", the scalar is still a child of the enclosing node,
		// and the width in its header counts from that node.
		text = r.lifted(value, lift).string()
	} else {
		text = r.text(value)
	}
	if text == "" {
		return marker
	}
	if r.startsBlock(value) {
		if _, isSequence := value.(*SequenceNode); isSequence && !r.indentSequence {
			return marker + "\n" + text
		}

		return marker + "\n" + r.indented(text)
	}
	if r.comments && (standsAbove(value) != nil || (own != nil && endsOnAComment(value))) {
		// The value cannot share the marker's line in two cases.
		// First, when it has a comment above it,
		// which would go on the marker's line and absorb the marker's own comment:
		// "- !foo # c2" over "# c3" over "\"rqSb\"" would give "- !foo # c3 # c2".
		// Second, when the value ends with a comment and the marker has one too:
		// "- &a1 # c2" over "K # c3" would give "- &a1 K # c3 # c2".
		// A comment runs to the end of its line, so the two would read back as one.
		// A property may be on its own line, with its node below.
		if statesWidth(value) {
			text = r.lifted(value, lift+r.indent).string()
		}

		return marker + "\n" + r.indented(text)
	}

	return marker + " " + text
}

// isCollection reports whether n is a mapping or a sequence, in either style.
func isCollection(n Node) bool {
	switch n.(type) {
	case *MappingNode, *SequenceNode:
		return true
	default:
		return false
	}
}

func (r *Renderer) startsBlock(n Node) bool {
	switch node := n.(type) {
	case *MappingNode:
		return !r.flowsInline(node.IsFlowStyle) && len(node.Values) > 0
	case *SequenceNode:
		return !r.flowsInline(node.IsFlowStyle) && len(node.Values) > 0
	default:
		return false
	}
}

// documentBody renders the body of a document.
//
// The spec gives a document's node an indentation of -1,
// so a block scalar whose content is one column in states a width of two.
// See [Renderer.lifted].
func (r *Renderer) documentBody(n Node) rendered {
	return r.fromMargin(n).lifted(n, 1)
}

// withMargin returns a Renderer with atMargin set to on.
// See [Renderer.atMargin].
func (r *Renderer) withMargin(on bool) *Renderer {
	if r.atMargin == on {
		return r
	}

	margin := *r
	margin.atMargin = on

	return &margin
}

// isQuoted reports whether n was read from a quoted scalar.
func isQuoted(n *StringNode) bool {
	return n.Token != nil &&
		(n.Token.Type == token.SingleQuoteType || n.Token.Type == token.DoubleQuoteType)
}

// readsAsMarker reports whether n is a plain one-line scalar whose text starts with a "---" or "..." marker.
// Written plain in column 0, it would read back as a document marker.
func readsAsMarker(n *StringNode) bool {
	return blockScalarHeader(n) == "" && !isQuoted(n) && startsWithDocumentMarker(n.Value)
}

// quotedMarker returns n single-quoted, with its comment when comments is true.
// Single quotes keep the value and its type, because a scalar that starts with "---" or "..." is always a string.
func quotedMarker(n *StringNode, comments bool) string {
	quoted := "'" + strings.ReplaceAll(n.Value, "'", "''") + "'"
	if comments && !n.Comment.Blank() {
		return addCommentString(quoted, n.Comment)
	}

	return quoted
}

// startsWithDocumentMarker reports whether value, written plain at the start of a line, reads as a document marker:
// "---" or "...", followed by a blank or by nothing.
//
// An indented "    ---" over "false" is the plain scalar "--- false",
// and written in column 0 it would read as a document holding false.
// A root key "  --- x" would give "--- x: 1", which does not parse.
func startsWithDocumentMarker(value string) bool {
	if !strings.HasPrefix(value, "---") && !strings.HasPrefix(value, "...") {
		return false
	}
	if len(value) == len("---") {
		return true
	}

	switch value[len("---")] {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

// lifted renders n on a line that starts lift columns in from the indentation of the enclosing node.
//
// It differs from render only for a block scalar whose header states its indentation.
// That width counts from the indentation of the enclosing node, and not from the line of the header.
// The two agree for "k: |2", where the header shares its key's line.
// They differ at the document root, which is lifted by one, and for a header on a line below its key:
// "k: # c" over "  |2-" counts from the mapping in column 0, so content written four columns in states four.
//
// lifted looks through a property between the enclosing node and the scalar, and does not pass it to render.
// In "&a |2", the width still counts from the enclosing node.
func (r *Renderer) lifted(n Node, lift int) rendered {
	if lit, group := r.unhoisted(n); lit != nil {
		return join(sepBreak, leaf(r.commentGroup(group)), r.hoisting(lit).lifted(n, lift))
	}

	switch node := n.(type) {
	case *LiteralNode:
		return r.withHeadComment(n, leaf(r.literalAt(node, lift)))
	case *AnchorNode:
		// Render the name without its comment, for the same reason as Renderer.anchor.
		own := firstComment(node.Comment, node.Name.GetComment())

		return r.withHeadComment(n,
			leaf(r.withOwnComment(own,
				r.prefixedAt("&"+r.bare().text(node.Name), node.Value, own, lift))))
	case *TagNode:
		if node.Implicit {
			// No tag to write back, as in Renderer.tag.
			return r.withHeadComment(n, leaf(r.withOwnComment(node.Comment, r.lifted(node.Value, lift).string())))
		}

		return r.withHeadComment(n,
			leaf(r.withOwnComment(node.Comment, r.prefixedAt(node.Start.Value, node.Value, node.Comment, lift))))
	default:
		// render already adds the head comment.
		return r.render(n)
	}
}

// liftedFrom returns what lifted returns, for a caller that holds piece, the rendering of n.
//
// It renders n again only for a block scalar that states its width, which holds no other node.
// Rendering a collection again would double the cost for each level of nesting.
func (r *Renderer) liftedFrom(n Node, piece rendered, lift int) rendered {
	if !statesWidth(n) {
		return piece
	}

	return r.lifted(n, lift)
}

// statesWidth reports whether n is a block scalar whose header states its indentation, after any anchors and tags.
func statesWidth(n Node) bool {
	for range maxPropertyDepth {
		switch node := n.(type) {
		case *LiteralNode:
			return statedIndent(node.Start.Value) > 0
		case *AnchorNode:
			n = node.Value
		case *TagNode:
			n = node.Value
		default:
			return false
		}
	}

	return false
}

// unhoisted returns the block scalar at n, after any anchors and tags, and its comment group.
// It returns nil unless the group has more than one line and is not written yet.
//
// The header of a block scalar has room for one comment.
// The content starts on the next line, and a second comment line there ends the scalar before its content:
// "k: |2- #c" over "#d" over "  x" does not parse.
// So the whole group goes above the line of the header.
// The node that starts that line writes it:
// the mapping entry, the "- " of a sequence entry, the "?" of an explicit key, or the scalar itself.
func (r *Renderer) unhoisted(n Node) (*LiteralNode, *CommentGroupNode) {
	if !r.comments {
		return nil, nil
	}

	for range maxPropertyDepth {
		switch node := n.(type) {
		case *LiteralNode:
			comment := blockComment(node)
			if node == r.hoisted || commentLines(comment) < 2 {
				return nil, nil
			}

			return node, comment
		case *AnchorNode:
			n = node.Value
		case *TagNode:
			n = node.Value
		default:
			return nil, nil
		}
	}

	return nil, nil
}

// hoisting returns a Renderer that does not write lit's comment, because the caller writes it above the line.
func (r *Renderer) hoisting(lit *LiteralNode) *Renderer {
	hoisting := *r
	hoisting.hoisted = lit

	return &hoisting
}

// commentLines counts the comments of a group that are still written.
func commentLines(c *CommentGroupNode) int {
	if c == nil {
		return 0
	}

	var lines int
	for _, comment := range c.Comments {
		if !comment.Removed() {
			lines++
		}
	}

	return lines
}

func (r *Renderer) literal(n *LiteralNode) string {
	return r.literalAt(n, 0)
}

func (r *Renderer) literalAt(n *LiteralNode, lift int) string {
	header := n.Start.Value

	// A header that states a width keeps it, and the content is written at that width and not at the renderer's:
	// "a: |1" over "  x" renders as written, and holds " x".
	// The width counts from the enclosing node, and the document root is lifted by one,
	// so "|2-" at the root writes its content one column in.
	// A header that states no width takes the renderer's.
	//
	// The content is indented from the line of the header, which is lift columns in from the enclosing node.
	// With a stated width below lift, the content would be to the left of that line:
	// in "k: # c" over "  !!str |1", the renderer writes the header two columns in.
	// The header then states the renderer's width instead.
	indent := r.indent
	if stated := statedIndent(header); stated >= lift && stated > 0 {
		indent = stated - lift
	} else if stated > 0 {
		header = restateIndent(header, r.indent+lift)
	}

	if comment := blockComment(n); r.comments && !comment.Blank() && n != r.hoisted {
		header += " " + r.text(comment)
	}

	value := n.Value.Value
	if value == "" {
		// Write only the header for an empty block scalar.
		// A line break after it would leave a blank line,
		// which the parser reads as content with another indentation than the header states.
		//
		// Remove the '+', which keeps every trailing break, including the one that ends the header's line.
		// In a document that ends with a line break, "|+" would read back as "\n" and not as "".
		// Clipping an empty value leaves it empty, so the value does not change.
		return withoutKeepChomping(header)
	}

	if isFolded(n.Start) {
		// Folding removes the line structure from the value, so write a folded scalar from its source text.
		return header + r.foldedFromSource(n, indent)
	}

	// The value of a literal scalar is its exact content.
	// Write each line indented and ended by a break, except the last break, which the caller writes after the node.
	// The value already holds the trailing breaks that the chomping indicator kept,
	// so writing them all keeps the blank lines of "|+".
	lbc := token.DetectLineBreakCharacter(value)
	body := blockScalarBody(value, indent, lbc)

	return header + lbc + strings.TrimSuffix(body, lbc)
}

// withoutKeepChomping returns header without its '+', and keeps any width indicator.
func withoutKeepChomping(header string) string {
	return strings.ReplaceAll(header, "+", "")
}

func isFolded(tk *token.Token) bool {
	return tk.Type == token.FoldedType
}

// foldedFromSource writes a folded scalar's content from the source text.
// It removes the indentation that the decoder removed, and not the indentation of the least indented line.
// The two differ when the header states a width and every content line starts with spaces of its own:
// those spaces are part of the value.
//
// It takes the trailing blank lines from the value and not from the source.
// The source ends the same way under ">", ">-" and ">+", and the value already reflects the chomping indicator.
// Copying the end of the source would keep blank lines that ">" and ">-" discard.
func (r *Renderer) foldedFromSource(n *LiteralNode, indent int) string {
	value := n.Value.Value

	// Turn every line break of the source into "\n", and write "\n", as the renderer does everywhere else.
	// Copying the source's breaks would render a CRLF document with a mix of both,
	// and the text would change on every render.
	// A source may also mix breaks, as in ">3-\r\n  1.5\r\n\n\r".
	// Splitting on only one of them would leave the others inside the lines, and the content would drift right.
	origin := strings.ReplaceAll(strings.ReplaceAll(n.Source, "\r\n", "\n"), "\r", "\n")
	const srcBreak = "\n"

	var content string
	if strings.Trim(value, "\r\n") != "" {
		// A value of line breaks only has no content line to write, and the trailing blanks below cover all of it.
		lead := introducedIndent(origin, value, srcBreak)
		content = trimTrailingBlankLines(origin, srcBreak, lead)
		content = dedentBy(content, lead)
	}

	blanks := trailingBreaks(value, token.DetectLineBreakCharacter(value))
	if content != "" {
		// The first trailing break of the value ends its last line of content, and is not a blank line.
		blanks--
	}

	var body strings.Builder
	if content != "" {
		body.WriteString(indentLinesWith(content, indent, "\n"))
		body.WriteString("\n")
	}
	for range max(blanks, 0) {
		body.WriteString("\n")
	}

	// The caller writes the last break after the node, as for a literal scalar.
	return "\n" + strings.TrimSuffix(body.String(), "\n")
}

// trimTrailingBlankLines removes the blank lines at the end of a block scalar's source,
// and the break that ends its last line of content.
//
// A line of spaces is blank only up to lead, the width of the block's indentation.
// Past that width the spaces are content and must be written back,
// because a folded scalar keeps a line indented further than its neighbors as it is.
func trimTrailingBlankLines(text, lbc string, lead int) string {
	lines := strings.Split(text, lbc)

	end := len(lines)
	for end > 0 && strings.TrimLeft(lines[end-1], " \t") == "" && len(lines[end-1]) <= lead {
		end--
	}

	return strings.Join(lines[:end], lbc)
}

// trailingBreaks counts the line breaks at the end of value.
func trailingBreaks(value, lbc string) int {
	count := 0
	for strings.HasSuffix(value, lbc) {
		value = strings.TrimSuffix(value, lbc)
		count++
	}

	return count
}

// blockScalarBody returns a block scalar's content, with every line indented and ended by a line break.
// It does not indent an empty line, which would leave trailing spaces on it.
func blockScalarBody(value string, indent int, lbc string) string {
	lines := strings.Split(value, lbc)
	if strings.HasSuffix(value, lbc) {
		// Split leaves an empty element after the final break, which is not a line of the content.
		lines = lines[:len(lines)-1]
	}

	pad := strings.Repeat(" ", indent)

	var body strings.Builder
	for _, line := range lines {
		if line != "" {
			body.WriteString(pad)
			body.WriteString(line)
		}
		body.WriteString(lbc)
	}

	return body.String()
}

// statedIndent returns the indentation a block scalar header states, or 0
// when it leaves the width to be inferred from the content.
func statedIndent(header string) int {
	for _, c := range header {
		if c >= '1' && c <= '9' {
			return int(c - '0')
		}
	}

	return 0
}

// restateIndent replaces the width in a block scalar header, and keeps the style and the chomping indicator.
// YAML allows one digit, so it returns the header unchanged for a width outside 1 to 9.
func restateIndent(header string, width int) string {
	if width < 1 || width > 9 {
		return header
	}

	var out strings.Builder
	for _, c := range header {
		if c >= '1' && c <= '9' {
			out.WriteByte(byte('0' + width))

			continue
		}
		out.WriteRune(c)
	}

	return out.String()
}

// stringNode renders a scalar string.
//
// A string with line breaks becomes a block scalar.
// It is the only string rendering that spans lines, so it needs the same relative indentation as a block.
// The node's own String would indent it from the column recorded in its token.
func (r *Renderer) stringNode(n *StringNode) string {
	header := blockScalarHeader(n)
	if header == "" {
		return r.oneLineString(n)
	}

	// The first trailing break ends the last line of the block, and is not content.
	// The header handles the others: "|" clips them, "|-" strips them, "|+" keeps them.
	lbc := token.DetectLineBreakCharacter(n.Value)
	content := strings.TrimSuffix(n.Value, lbc)

	return header + lbc + indentLinesWith(content, r.indent, lbc)
}

// oneLineString returns the text of a string that needs no block scalar.
func (r *Renderer) oneLineString(n *StringNode) string {
	if r.atMargin && readsAsMarker(n) {
		return quotedMarker(n, r.comments)
	}
	if r.inFlow && endsFlowScalar(n) {
		quoted := strconv.Quote(n.Value)
		if r.comments && n.Comment != nil {
			return addCommentString(quoted, n.Comment)
		}

		return quoted
	}
	if !r.comments {
		return n.stringWithoutComment()
	}

	return n.plainString()
}

// endsFlowScalar reports whether n is a plain scalar that holds a flow indicator.
// Inside a flow collection, the indicator ends the scalar or opens a collection:
// "a, b" written plain in "[...]" reads back as two values.
//
// A plain scalar read from a block may hold one, and so may one built by [Text]:
// Text quotes for a block context, and has no information about where the node goes.
//
// Text puts the quotes it adds in the token's text, and leaves the token's type plain.
// So a value that starts with '"' or "'" is already quoted, since no plain scalar starts with either.
func endsFlowScalar(n *StringNode) bool {
	if n.Token != nil && (n.Token.Type == token.SingleQuoteType || n.Token.Type == token.DoubleQuoteType) {
		return false
	}
	if strings.HasPrefix(n.Value, `"`) || strings.HasPrefix(n.Value, "'") {
		return false
	}

	return strings.ContainsAny(n.Value, ",[]{}")
}

// blockScalarHeader returns the block header a string needs.
// It returns "" when the string fits on one line, or is quoted and keeps its quotes.
func blockScalarHeader(n *StringNode) string {
	if n.Token == nil {
		return token.LiteralBlockHeader(n.Value)
	}

	switch n.Token.Type {
	case token.SingleQuoteType, token.DoubleQuoteType:
		return ""
	default:
		return token.LiteralBlockHeader(n.Value)
	}
}

// carriesOwnIndent reports whether a node already indents its later lines from the start of its first line.
//
// A block scalar does.
// Its header shares a line with the "key:" or "- " before it,
// and its content is indented from the start of that line, and not from the header's column.
// Indenting it again would put the content one level too deep for every level of nesting.
func carriesOwnIndent(n Node) bool {
	switch node := n.(type) {
	case *LiteralNode:
		return true
	case *StringNode:
		return blockScalarHeader(node) != ""
	case *AnchorNode:
		// A property is on the header's line, so its value is still indented from the start of that line.
		return carriesOwnIndent(node.Value)
	case *TagNode:
		return carriesOwnIndent(node.Value)
	default:
		return false
	}
}

// directive renders a directive and its comment lines, above or below it as in the document.
//
// A directive takes one line, so the comments after it go between it and the '---' below.
// Comments whose line number comes before the directive go above it.
func (r *Renderer) directive(n *DirectiveNode) string {
	if !r.comments || n.Comment.Blank() {
		return n.String()
	}

	comment := r.text(n.Comment)
	if commentTk := n.Comment.GetToken(); commentTk != nil && commentTk.Position.Line != 0 &&
		n.Start != nil && commentTk.Position.Line < n.Start.Position.Line {
		// The document wrote the comment above the directive.
		return comment + "\n" + n.String()
	}

	return n.String() + "\n" + comment
}

func (r *Renderer) commentGroup(n *CommentGroupNode) string {
	if !r.comments {
		return ""
	}

	visible := n.Visible()
	lines := make([]string, 0, len(visible))
	for i, comment := range visible {
		if i > 0 && comment.Token != nil && comment.Token.BlankLineAbove() {
			lines = append(lines, "")
		}
		lines = append(lines, comment.String())
	}

	return strings.Join(lines, "\n")
}

func (r *Renderer) footComment(c *CommentGroupNode) rendered {
	if !r.comments || c.Blank() {
		return rendered{}
	}

	return join(sepNone, leaf("\n"+blankLineBefore(c)), r.render(c))
}

// blankLineBefore returns the blank line an author left above n, or "".
func blankLineBefore(n Node) string {
	if n == nil {
		return ""
	}
	if tk := n.GetToken(); tk != nil && tk.BlankLineAbove() {
		return "\n"
	}

	return ""
}

/*
// splitLeadingBlank separates a leading blank line from the text it precedes.
func splitLeadingBlank(text string) (string, string) {
	if rest, found := strings.CutPrefix(text, "\n"); found {
		return "\n", rest
	}

	return "", text
}
*/

// flowComments holds the comments of a flow collection that are outside its entries:
// the one on the opening bracket's line, those above an element, and the one on the line before the closing bracket.
type flowComments struct {
	start *CommentGroupNode
	heads []*CommentGroupNode
	foot  *CommentGroupNode
}

// flowCarriesComments reports whether a flow collection holds a comment, which keeps it from fitting on one line.
func (r *Renderer) flowCarriesComments(values []Node, comments flowComments) bool {
	if !r.comments {
		return false
	}
	if !comments.start.Blank() || !comments.foot.Blank() {
		return true
	}
	for _, head := range comments.heads {
		if !head.Blank() {
			return true
		}
	}
	for _, value := range values {
		if headCommentOf(value) != nil || lineCommentOf(value) != nil {
			return true
		}
	}

	return false
}

// flowBlock writes a flow collection across lines, one entry to a line.
//
// A flow collection normally takes one line,
// but a comment there would comment out the rest of it, including the closing bracket.
// Written on several lines, it is still a flow collection.
func (r *Renderer) flowBlock(open, closing string, values []Node, comments flowComments) string {
	lines := make([]string, 0, len(values)+2)
	if !comments.start.Blank() {
		open += " " + r.text(comments.start)
	}
	lines = append(lines, open)

	heads := comments.heads
	bare := r.bare()
	for i, value := range values {
		if i < len(heads) && !heads[i].Blank() {
			lines = append(lines, r.indented(r.text(heads[i])))
		}
		if head := headCommentOf(value); head != nil {
			lines = append(lines, r.indented(r.text(head)))
		}

		// Write the ',' before the comment, which would comment it out otherwise.
		entry := bare.flowEntry(value, open == "[" || strings.HasPrefix(open, "[ "))
		if i < len(values)-1 {
			entry += ","
		}
		if comment := lineCommentOf(value); comment != nil {
			entry += " " + r.text(comment)
		}
		lines = append(lines, r.indented(entry))
	}
	if !comments.foot.Blank() {
		lines = append(lines, r.indented(r.text(comments.foot)))
	}

	return strings.Join(append(lines, closing), "\n")
}

// headCommentOf returns the comment written above an entry, or nil.
func headCommentOf(n Node) *CommentGroupNode {
	if entry, ok := n.(*MappingValueNode); ok {
		return present(entry.Comment)
	}

	return nil
}

// lineCommentOf returns the comment written at the end of an entry's line, or nil.
// For a mapping entry, it is the comment on its value, or else the one on its key.
func lineCommentOf(n Node) *CommentGroupNode {
	entry, ok := n.(*MappingValueNode)
	if !ok {
		return present(n.GetComment())
	}
	if entry.Value != nil {
		if comment := present(entry.Value.GetComment()); comment != nil {
			return comment
		}
	}

	return present(entry.Key.GetComment())
}

// present returns c, or nil when c writes nothing.
// A group emptied by [CommentNode.Remove] is not nil, so a plain nil test does not detect it.
func present(c *CommentGroupNode) *CommentGroupNode {
	if c.Blank() {
		return nil
	}

	return c
}

// flowEntry renders n as an entry of a flow collection, on one line.
//
// It writes an entry built in block style, such as a node an edit inserted, in flow style:
// inside "[...]" or "{...}" a line break would end the collection.
// It drops the entry's comments, since one would comment out the rest of the line.
// It writes a block scalar double-quoted, and an implicit null as "null".
// A mapping of one entry in a flow sequence keeps the form "[a: 1]" it was parsed from, with its value in flow style.
func (r *Renderer) flowEntry(n Node, inSequence bool) string {
	if null, ok := n.(*NullNode); ok && null.Token != nil && null.Token.Type == token.ImplicitNullType {
		// "[a, , b]" does not parse, so no parse leaves an implicit null here; an edit can.
		return "null"
	}
	flow := r.bare().entryOfFlow()
	if pair, ok := n.(*MappingNode); ok && inSequence && !pair.IsFlowStyle && len(pair.Values) == 1 &&
		pair.Comment.Blank() && pair.HeadComment.Blank() {
		return flow.inline(pair.Values[0])
	}

	return flow.inline(n)
}

// inline renders n for a context that cannot hold a line break: each break becomes a space.
func (r *Renderer) inline(n Node) string {
	return strings.TrimLeft(strings.ReplaceAll(r.text(n), "\n", " "), " ")
}

func (r *Renderer) withComment(text rendered, c *CommentGroupNode) rendered {
	if !r.comments || c.Blank() {
		return text
	}

	return join(sepSpace, text, leaf(c.String()))
}

// indented shifts every line of text one level deeper.
func (r *Renderer) indented(text string) string {
	return indentLines(text, r.indent)
}

func indentLines(text string, spaces int) string {
	return indentLinesWith(text, spaces, "\n")
}

// indentLinesWith indents text whose lines are separated by lbc.
// A block scalar keeps the line break of its content, which is not always the "\n" of the rest of the output.
func indentLinesWith(text string, spaces int, lbc string) string {
	if spaces <= 0 || text == "" {
		return text
	}

	pad := strings.Repeat(" ", spaces)
	lines := strings.Split(text, lbc)
	for i, line := range lines {
		if line == "" {
			continue
		}
		lines[i] = pad + line
	}

	return strings.Join(lines, lbc)
}

// introducedIndent returns the width of the indentation that the source text has and the value does not.
//
// It compares the first line of the source with the first line of the value.
// When the two do not match, it returns the indentation of the least indented line.
// That fallback is wrong only when every content line starts with spaces of its own.
func introducedIndent(origin, value, lbc string) int {
	first, _, _ := strings.Cut(origin, lbc)
	valueFirst, _, _ := strings.Cut(value, lbc)

	if trimmed := strings.TrimLeft(first, " "); trimmed != "" && strings.HasSuffix(trimmed, strings.TrimLeft(valueFirst, " ")) {
		if lead := len(first) - len(valueFirst); lead >= 0 {
			return lead
		}
	}

	return commonIndent(origin, lbc)
}

// commonIndent returns the indentation shared by every line that has content.
func commonIndent(text, lbc string) int {
	common := -1
	for line := range strings.SplitSeq(text, lbc) {
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" {
			continue
		}
		if lead := len(line) - len(trimmed); common < 0 || lead < common {
			common = lead
		}
	}
	if common < 0 {
		return 0
	}

	return common
}

// dedentBy removes n columns of indentation from every line, and keeps the rest, which is part of the scalar's value.
func dedentBy(text string, n int) string {
	if n <= 0 {
		return text
	}

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if len(line) >= n {
			lines[i] = line[n:]

			continue
		}
		lines[i] = strings.TrimLeft(line, " ")
	}

	return strings.Join(lines, "\n")
}
