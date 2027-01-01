// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"slices"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser/internal/group"
	"github.com/go-openapi/go-yaml/token"
)

// The parser records the anchors of the document it reads,
// and sets ast.AliasNode.Target on every alias to the anchored node.
// A consumer reads Target and collects no anchors of its own.
// The alias stays an alias in the tree, and the consumer expands it if it needs to.
//
// An alias resolves under three rules, which one front-to-back read of the document applies:
//
//   - An alias names the anchor declared before it. Section 3.2.2.2 reads:
//     "an alias event refers to the most recent event in the serialization having the specified anchor".
//     A name declared later, or never, is yamlerrors.ErrUnknownAnchor,
//     and a name declared twice resolves to the declaration the alias follows.
//   - An anchor belongs to the document it was written in.
//     take empties the table at each document boundary, so an alias naming an earlier document's anchor names nothing,
//     and the table lets go of the nodes it pins there.
//   - An anchor names its node from where the node starts, so "&x [ *x ]" resolves and its tree holds a cycle.
//     YAML's representation is a graph, so the parser accepts the document.
//     The decoder rejects a cycle, because a Go value built by walking has no place for one.

// openAnchor holds the name of an anchor whose node is being read, and the node that will hold the anchored value.
type openAnchor struct {
	name string
	node *ast.AnchorNode
}

// cyclicAlias is an alias that names an anchor still being read.
// take sets its target once the document is done, the first moment the anchored node exists.
type cyclicAlias struct {
	alias  *ast.AliasNode
	anchor *ast.AnchorNode
	// tagged is the tag written before the anchor, if any.
	// The anchored node carries both properties, so the alias targets the tag node and not the anchor's value.
	// See anchorTable.retag.
	tagged *ast.TagNode
}

// anchorTable holds the anchors of the document being read, and the aliases that named one before its node existed.
//
// take empties it at each document boundary, so an alias naming an earlier document's anchor names nothing.
// Only declared outlives a document: [WithAnchors] publishes it for every document of the stream.
type anchorTable struct {
	// nodes maps each anchor name of the current document to its node.
	// take returns the map when the document closes, and the next document starts with none.
	nodes map[string]ast.Node
	// identities maps each anchor name to the identity of its node.
	// The parser names an alias used as a mapping key from this map and not through AliasNode.Target,
	// because a walk clears the anchored node once the entry holding it closes.
	// See keepAnchorIdentity.
	identities map[string]anchorIdentity
	// open holds the anchors whose node is being read at this point in the descent, innermost last.
	// An alias to one of them is inside the anchored node, and cyclic holds the alias until that node exists.
	open   []openAnchor
	cyclic []cyclicAlias
	// declared holds the anchors [WithAnchors] published, which an alias of any document of this stream may name.
	// They are not the document's own and do not reach [ast.DocumentNode.Anchors].
	declared map[string]ast.Node
}

// reset empties the table, drops the published anchors, and keeps the capacity of its two stacks.
//
// nodes and identities are dropped, not cleared: a document of the previous parse may hold the nodes map.
func (t *anchorTable) reset() {
	clear(t.open[:cap(t.open)])
	clear(t.cyclic[:cap(t.cyclic)])
	*t = anchorTable{open: t.open[:0], cyclic: t.cyclic[:0]}
}

// openName records that the parser is reading the node anchored as name.
//
// open is a stack because anchors nest, as in "&x [&y 1]", and the last name opened closes first.
// A lookup walks it, so its cost follows the document's nesting depth and not its length.
func (t *anchorTable) openName(name string, node *ast.AnchorNode) {
	t.open = append(t.open, openAnchor{name: name, node: node})
}

// reading reports whether an anchor's node is being read.
func (t *anchorTable) reading() bool { return len(t.open) > 0 }

// keep records value as the node anchored as name.
func (t *anchorTable) keep(name string, value ast.Node) {
	if t.nodes == nil {
		t.nodes = make(map[string]ast.Node, 4)
	}
	t.nodes[name] = value
}

// keepIdentity records the identity of the node anchored as name.
func (t *anchorTable) keepIdentity(name string, at anchorIdentity) {
	if t.identities == nil {
		t.identities = make(map[string]anchorIdentity, 4)
	}
	t.identities[name] = at
}

// identityOf returns the identity of the node anchored as name.
// [ast.KeyIdentityWithAnchors] calls it to resolve an alias.
//
// keepAnchorIdentity computes the identity when the anchor closes, so identityOf does not walk the anchored subtree.
// An anchor still being read is not in the table, so "&x [ *x ]" does not name itself.
func (t *anchorTable) identityOf(name string) (string, bool) {
	at, known := t.identities[name]
	if !known || at.identity == "" {
		return "", false
	}

	return at.identity, true
}

// identity returns the recorded identity of an anchor's node, and the zero value for a name the table does not hold.
func (t *anchorTable) identity(name string) anchorIdentity { return t.identities[name] }

// target returns the node anchored as name:
// the current document's anchor if it declared one, else the node [WithAnchors] published under that name.
func (t *anchorTable) target(name string) (ast.Node, bool) {
	if node, declared := t.nodes[name]; declared {
		return node, true
	}

	node, declared := t.declared[name]

	return node, declared
}

// holdCyclic keeps an alias that named an anchor still being read, until take fills its target in.
func (t *anchorTable) holdCyclic(alias *ast.AliasNode, anchor *ast.AnchorNode) {
	t.cyclic = append(t.cyclic, cyclicAlias{alias: alias, anchor: anchor})
}

// keepAnchor records value as the node anchored as name, and closes the name.
func (p *Parser) keepAnchor(name string, value ast.Node) {
	p.anchors.dropName()

	if name == "" || value == nil {
		// The scanner rejects a '&' with no name after it, so this branch is a guard.
		return
	}
	p.anchors.keep(name, value)
	p.keepAnchorIdentity(name, value)
	p.pinAnchoredNodes()
}

// anchorIdentity holds the identity of an anchor's node, in the two forms the parser compares keys in.
//
// text and kind hold the name [Parser.mapKeyIdentity] gives a scalar, and are empty for a collection.
// identity holds the name [ast.KeyIdentity] gives the node, scalar or collection.
// The parser checks an alias key in the same store as its anchor:
// "&a x: 1" and a later "*a" among the scalar keys, "&a [1]: 1" and its alias among the collection keys.
type anchorIdentity struct {
	text     string
	kind     token.KeyKind
	identity string
	// entryText and entryKind name the key of a mapping that holds one entry, as text and kind name a scalar.
	// They serve an alias used as an entry of an "!!omap".
	// See recordAliasEntry.
	entryText string
	entryKind token.KeyKind
}

// keepAnchorIdentity records the identity of the anchored node, for an alias used later as a mapping key.
//
// On a walk this is the last moment the node is whole.
// Parser.keepsNothing holds the cells while the anchor is being read, so the node still has its children here.
// Once its entry closes, the mapping around it rewinds past them,
// and [ast.AliasNode.Target] then points at a cleared cell: "&a [a, b]" reads back as "seq()".
//
// It keeps two strings per anchor and does not retain the node.
func (p *Parser) keepAnchorIdentity(name string, value ast.Node) {
	text, kind := p.mapKeyIdentity(value)
	identity := ast.KeyIdentityWithAnchors(value, p.anchors.identityOf)
	entryText, entryKind := p.oneEntryKeyIdentity(value)
	if unnamedKey(text, kind) && ast.Unnamed(identity) && unnamedKey(entryText, entryKind) {
		return
	}
	p.anchors.keepIdentity(name, anchorIdentity{
		text: text, kind: kind, identity: identity, entryText: entryText, entryKind: entryKind,
	})
}

// dropName closes the innermost open name.
func (t *anchorTable) dropName() {
	if n := len(t.open); n > 0 {
		t.open = t.open[:n-1]
	}
}

// openNode returns the innermost open anchor of this name.
// An alias to it is inside the anchored node.
func (t *anchorTable) openNode(name string) (*ast.AnchorNode, bool) {
	// Innermost first: "&x [&x 1, *x]" names the inner anchor, the most recent declaration, as section 3.2.2.2 requires.
	for _, open := range slices.Backward(t.open) {
		if open.name == name {
			return open.node, true
		}
	}

	return nil, false
}

// resolveAlias sets the alias's Target to the node anchored as name.
func (p *Parser) resolveAlias(alias *ast.AliasNode, name string, tk *token.Token) error {
	if anchor, open := p.anchors.openNode(name); open {
		if p.opts.jsonCompatible {
			// JSON writes a tree in full, so it cannot write a node that contains itself.
			// The cycle is rejected here because the converter, reaching the alias, would report its anchor as missing.
			return yamlerrors.NewNotJSON("a cycle cannot be written as JSON", tk)
		}

		// The alias is inside the anchored node,
		// which is not built yet (a sequence is built once its entries are read).
		// take fills the target at the document's end.
		p.anchors.holdCyclic(alias, anchor)

		return nil
	}
	if node, named := p.anchors.target(name); named {
		alias.Target = node

		return nil
	}

	return yamlerrors.NewUnknownAnchor(name, tk)
}

// retag points an anchor written after a tag at the tagged node.
//
// Section 6.9 allows a node's tag and anchor in either order, with the same meaning.
// Written anchor first, the tree is Anchor over Tag over the value, and the anchor names the tagged node.
// Written tag first, the tree is Tag over Anchor over the value, so without retag the anchor names the untagged value:
// "a: !!int &a1 \"5\"" reads 5 at a, and "b: *a1" reads the string "5".
//
// The tree keeps the order the document wrote, so it renders as written.
// retag changes only the node recorded under the name.
func (t *anchorTable) retag(tagged *ast.TagNode) {
	anchor, anchored := tagged.Value.(*ast.AnchorNode)
	if !anchored {
		return
	}

	name := anchorNameOf(anchor.Name)
	if name == "" {
		return
	}
	if t.nodes[name] == anchor.Value {
		// The entry is still this anchor's.
		// A later "&a1" on another node replaces it, and the name then refers to that node.
		t.nodes[name] = tagged
	}

	// An alias inside the anchored node resolved before this tag was built,
	// so it holds the anchor and not the tag around it.
	for i := range t.cyclic {
		if t.cyclic[i].anchor == anchor {
			t.cyclic[i].tagged = tagged
		}
	}
}

// take returns the anchors of the document just read, and empties the table for the next one.
// It first sets the Target of each alias that holdCyclic kept.
func (t *anchorTable) take() map[string]ast.Node {
	for _, cyclic := range t.cyclic {
		if cyclic.tagged != nil {
			cyclic.alias.Target = cyclic.tagged

			continue
		}
		cyclic.alias.Target = cyclic.anchor.Value
	}
	t.cyclic = t.cyclic[:0]

	anchors := t.nodes
	t.nodes = nil
	t.identities = nil
	t.open = t.open[:0]

	return anchors
}

// pinAnchoredNodes stops a walk reusing the anchored node's cells.
//
// An alias later in the document reads the node through [ast.AliasNode.Target].
// A walk rewinds the arena after it passes each entry to the visitor,
// so without the pin the next node overwrites the cell and the alias reads another part of the document.
// Only a walk rewinds, so this does nothing for a parse that builds a tree.
func (p *Parser) pinAnchoredNodes() {
	if !p.walking() || p.arena == nil {
		return
	}
	p.arena.Commit()
}

func (p *Parser) validateAnchorValueInMapOrSeq(value ast.Node, col int) error {
	anchor, ok := value.(*ast.AnchorNode)
	if !ok {
		return nil
	}
	tag, ok := anchor.Value.(*ast.TagNode)
	if !ok {
		return nil
	}
	anchorTk := anchor.GetToken()
	tagTk := tag.GetToken()

	if anchorTk.Position.Line == tagTk.Position.Line {
		// key:
		//   &anchor !!tag
		//
		// - &anchor !!tag
		return nil
	}

	if int(tagTk.Position.Column) <= col {
		// key: &anchor
		// !!tag
		//
		// - &anchor
		// !!tag
		return yamlerrors.NewSyntax("tag is not indented past its key", tagTk)
	}
	return nil
}

func (p *Parser) parseAnchor(ctx context, g *group.TokenGroup) (*ast.AnchorNode, error) {
	anchorNameGroup := g.First().Group
	anchor, err := p.parseAnchorName(ctx.withGroup(p, anchorNameGroup))
	if err != nil {
		return nil, err
	}
	ctx.goNext()
	value, err := p.parseAnchorValue(ctx, anchor)
	if err != nil {
		return nil, err
	}
	anchor.Value = value
	return anchor, nil
}

// parseAnchorValue reads the anchored node and records it under the anchor's name.
//
// An anchor with nothing after it names the empty node: "a: &x" is a valid document, and *x resolves to null.
func (p *Parser) parseAnchorValue(ctx context, anchor *ast.AnchorNode) (ast.Node, error) {
	defer p.closeAnchor(ctx)

	value, err := p.readAnchorValue(ctx, anchor)
	if err != nil {
		p.anchors.dropName()

		return nil, err
	}
	// keepAnchor records the name in nodes only now that its node is read.
	// An alias inside the node found the name through openName instead, and take fills its target.
	p.keepAnchor(anchorNameOf(anchor.Name), value)

	return value, nil
}

// readAnchorValue reads the anchored node, between the anchor's Enter and Leave on a walk.
func (p *Parser) readAnchorValue(ctx context, anchor *ast.AnchorNode) (ast.Node, error) {
	// The anchor encloses the node it names,
	// so the visitor gets the anchor's Enter before that node and its Leave after.
	// Passed as a leaf, the anchor would be at the same depth as its own value.
	if err := p.descent.nest(anchor.GetToken()); err != nil {
		return nil, err
	}
	defer p.descent.unnest()
	p.enter(ctx, anchor, KindAnchor)
	defer p.leave(ctx, anchor)

	if ctx.isTokenNotFound() || endsValue(ctx.currentToken()) {
		// Build the null node without inserting a token: the parser would read an inserted token again.
		return p.handNull(ctx, ctx.createImplicitNullToken(group.NewSynthetic(anchor.GetToken())))
	}
	// A comment may come between the anchor and the next token.
	// It belongs to what follows and does not end this node.
	after := ctx.currentToken()
	if ctx.isComment() {
		after = ctx.nextNotCommentToken()
	}
	if after != nil && p.descent.opensNextEntry(after, int(anchor.GetToken().Position.Line)) {
		// The anchor ends its line and the next token opens the next entry of the enclosing collection,
		// so the anchor names the empty node.
		// parseMapValue and parseSequenceValue apply this test to the entries they read,
		// but an explicit key's value is read only here: without it "? a" over ": &a1" over "? b" reads as {a: {b: nil}}.
		return p.handNull(ctx, ctx.createImplicitNullToken(group.NewSynthetic(anchor.GetToken())))
	}

	value, err := p.parseToken(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	if second := secondAnchor(value); second != nil {
		return nil, yamlerrors.NewSyntax("a node takes at most one anchor", second.GetToken())
	}
	// Set here as well as in parseAnchor, which runs after this returns:
	// the Leave deferred above runs first, and the visitor must see the anchor holding its value.
	anchor.Value = value

	return value, nil
}

// secondAnchor returns the second anchor written on an anchored node, or nil.
//
// A node takes one anchor.
// A tag may come between two: "&x !a" over "&y y" names the scalar twice.
// secondTag applies the same rule to tags.
func secondAnchor(value ast.Node) *ast.AnchorNode {
	if tag, ok := value.(*ast.TagNode); ok {
		value = tag.Value
	}
	anchor, _ := value.(*ast.AnchorNode)

	return anchor
}

func (p *Parser) parseAnchorName(ctx context) (*ast.AnchorNode, error) {
	// An alias may name this anchor anywhere later in the document, so the tokens the anchor covers outlive the tail.
	// The parser cannot tell yet how many there are,
	// so openAnchor holds the tape from the '&' until parseAnchorValue closes the node.
	p.openAnchor(ctx)

	anchor, err := newAnchorNode(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	ctx.goNext()
	if ctx.isTokenNotFound() {
		// A sanity guard between the grouper and the parser, normally unreachable:
		// group2 pairs the '&' with its name, and the scanner rejects a '&' with no name.
		return nil, yamlerrors.NewSyntax("an anchor must be followed by a name", anchor.GetToken())
	}

	anchorName, err := p.parseScalarValue(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	anchor.Name = anchorName
	// Open the name before reading its node, so an alias inside that node resolves to it: "&x [ *x ]" builds a cycle.
	p.anchors.openName(anchorNameOf(anchorName), anchor)

	return anchor, nil
}

func (p *Parser) parseAlias(ctx context) (*ast.AliasNode, error) {
	alias, err := newAliasNode(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	ctx.goNext()
	if ctx.isTokenNotFound() {
		// A sanity guard between the grouper and the parser, normally unreachable:
		// group2 pairs the '*' with its name, and the scanner rejects a '*' with no name.
		return nil, yamlerrors.NewSyntax("an alias must be followed by a name", alias.GetToken())
	}

	aliasName, err := p.parseScalarValue(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	alias.Value = aliasName

	if err := p.resolveAlias(alias, anchorNameOf(aliasName), aliasName.GetToken()); err != nil {
		return nil, err
	}

	return alias, nil
}

// anchorNameOf returns the name written on an anchor or an alias, and "" when the node or its token is nil.
func anchorNameOf(n ast.Node) string {
	if n == nil {
		return ""
	}
	tk := n.GetToken()
	if tk == nil {
		return ""
	}

	return tk.Value
}

// anchoredScalar returns the anchored scalar of an anchor group,
// or nil when tk is not an anchor group or its value is itself a group.
func anchoredScalar(tk *group.TapeToken) *group.TapeToken {
	if tk.GroupType() != group.TokenGroupAnchor {
		return nil
	}
	value := tk.Group.Last()
	if value == nil || value.Group != nil {
		return nil
	}

	return value
}

// anchorNamesNothing reports whether tk is an anchor with no node after it,
// and returns a group that pairs the anchor with the empty node.
//
// A "}", "]", "," or ":" after the anchor's name belongs to the enclosing collection,
// so the anchor names the empty node: "{a: !!str &x}".
// endsValue tests for these tokens, here and after a tag.
//
// When a property ends its line, its node must be indented further than the entry holding it.
// A token at that entry's column or before it belongs to an enclosing collection, so the anchor names the empty node.
// parseMapValue and parseSequenceValue apply this test to a bare anchor.
// With a tag before the anchor, the parser goes through parseTagValue instead,
// so the test runs here, through p.descent.
//
// Inside a sequence, any token at the '-' column opens the next entry.
// Inside a mapping only another key does: a '-' at the key's column starts a block sequence written as the value,
// as in "k: &a" over "- 1".
//
// At the document's root no entry encloses the anchor, so it names whatever follows:
// "!!str" over "&a2" over "scalar2" is one node on three lines.
//
// A comment between the anchor and the next token belongs to what follows.
func (p *Parser) anchorNamesNothing(ctx context, tk *group.TapeToken) (*group.TokenGroup, bool) {
	if tk.GroupType() != group.TokenGroupAnchorName {
		return nil, false
	}

	next := ctx.nextNotCommentToken()
	if next != nil && !endsValue(next) && !p.descent.opensNextEntry(next, tk.Line()) {
		return nil, false
	}

	return group.NewTokenGroup(group.TokenGroupAnchor, []*group.TapeToken{tk, ctx.createImplicitNullToken(tk)}), true
}
