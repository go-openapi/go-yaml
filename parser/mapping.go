// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser/internal/group"
	"github.com/go-openapi/go-yaml/token"
)

// mappingValue builds a mapping entry and passes it to the onComplete hook, which is experimental.
//
// The parser builds every entry here, block and flow alike, so a consumer can process entries without walking the tree.
func (p *Parser) mappingValue(ctx context, colon, entry *group.TapeToken, key ast.MapKeyNode, value ast.Node) (*ast.MappingValueNode, error) {
	if key != nil && key.IsMergeKey() {
		// The value of a "<<" in an "!!omap" entry is a source of the entry's key.
		// A mapping records its keys as it is read.
		// Record an alias here.
		p.recordAliasEntry(value)
		p.keys.UnmarkEntry()
	}
	if p.opts.jsonCompatible {
		if err := refuseCollectionKey(key); err != nil {
			return nil, err
		}
	}
	n, err := newMappingValueNode(ctx, colon, entry, key, value)
	if err == nil {
		p.recordBuiltKeyOnce(key)
		if p.opts.onComplete != nil {
			p.opts.onComplete(n)
		}
	}

	return n, err
}

// mergeKeysInForce reports whether a "<<" merges in the current document.
//
// The merge key, tag:yaml.org,2002:merge, is a YAML 1.1 type.
// [WithMergeKeys] turns it on under 1.2.
func (p *Parser) mergeKeysInForce() bool {
	return p.opts.mergeKeys || p.schemaInForce() == token.Schema11
}

// explicitMergeKey returns the "<<" written alone after the "?" at ctx,
// or nil when there is none or "<<" does not merge.
//
// "? <<" over ": *a" merges, as "<<: *a" does.
// The scanner types "<<" as a merge key only when a ':' follows it on its line,
// which "? <<" has in flow and not in block, so explicitMergeKey accepts the plain "<<" too.
// A quoted "<<" is a string under any version.
// With a comment between the '?' and the key, explicitMergeKey returns nil and the key is read as an ordinary one.
//
// The "<<" may carry an anchor and a tag, as an implicit one does: "? &a <<", "? !!merge <<", "? &a !!merge <<".
// Under "!!merge" it is the merge key in any version, as for [ast.TagNode.IsMergeKey].
// Under any other tag it is the string "<<".
func (p *Parser) explicitMergeKey(ctx context) *group.TapeToken {
	tk := ctx.nextToken()
	if tk == nil {
		return nil
	}
	if tk.Group != nil {
		if merge, tagged := p.mergeKeyUnderProperties(tk); merge && (tagged || p.mergeKeysInForce()) {
			return tk
		}

		return nil
	}
	if !p.mergeKeysInForce() {
		return nil
	}
	switch tk.Type() {
	case token.MergeKeyType:
		return tk
	case token.StringType:
		if tk.RawToken().Value == "<<" {
			return tk
		}
	default:
		// nothing to do
	}

	return nil
}

// mergeKeyUnderProperties reports whether tk groups anchors or tags with a "<<",
// and whether one of the tags is "!!merge".
//
// It returns false under any other tag.
func (p *Parser) mergeKeyUnderProperties(tk *group.TapeToken) (merge, tagged bool) {
	for tk.Group != nil && tk.Group.Len() == 2 {
		switch tk.GroupType() {
		case group.TokenGroupAnchor:
			tk = tk.Group.At(1)
		case group.TokenGroupScalarTag:
			// Resolve the tag first, to accept "!!merge", "!<tag:yaml.org,2002:merge>" and a declared handle alike.
			uri := p.resolveTag(tk.Group.At(0).RawToken().Value)
			if name, known := token.ReservedTagOf(uri); !known || name != token.MergeTag {
				return false, false
			}
			tagged = true
			tk = tk.Group.At(1)
		default:
			return false, false
		}
	}
	if tk.Group != nil {
		return false, false
	}

	return tk.Type() == token.MergeKeyType || group.IsPlainMergeSpelling(tk), tagged
}

// parseExplicitMergeKey builds the merge key written after a "?", and sets it as the value of key.
//
// It passes nothing to the walk.
// The caller passes the whole key once this returns, before the entry's value.
// A visitor then receives a MappingKeyNode for which IsMergeKey is true, as it does for "<<:".
// Passed as it opens, as parseMapKey does for any other "?", the key holds nothing yet,
// and the walk, ToJSON and the tokens take it for an ordinary key.
func (p *Parser) parseExplicitMergeKey(ctx context, g *group.TokenGroup, key *ast.MappingKeyNode) (ast.MapKeyNode, error) {
	ctx.goNext() // Skip the '?'.
	// Read the merge key under quiet:
	// the caller's handKey passes the "?" whole, with the merge key inside it, as for "{? <<: *a}".
	// Without quiet, "? !!merge <<" passes the tag as the key and nothing for the "?",
	// and a walk that reads keys by their token disagrees with the tree.
	loud := p.quiet()
	value, err := p.explicitMergeKeyNode(ctx, ctx.currentToken())
	loud()
	if err != nil {
		return nil, err
	}
	ctx.goNext()
	if left := unreadInGroup(ctx); left != nil {
		return nil, yamlerrors.NewSyntax("an explicit key names one node, and this stands past it", left.RawToken())
	}
	// As parseMapKey does: the comment closing the line of the '?' goes to the key's own node.
	if cm := key.GetComment(); cm != nil && !holdsHeadComment(value) {
		ast.TakeComment(key)
		if err := value.SetComment(cm); err != nil {
			return nil, err
		}
	}
	key.Value = value
	key.SetPathNode(ctx.withChild(p, p.mapKeyText(value)).path)
	if err := p.validateMapKey(ctx, key, g.Last()); err != nil {
		return nil, err
	}

	return key, nil
}

// explicitMergeKeyNode builds the node of the "<<" at tk: a [ast.MergeKeyNode], or the anchor and tag nodes over one.
//
// The result is the same as for "&a !!merge <<:", with its ':' on the line.
func (p *Parser) explicitMergeKeyNode(ctx context, tk *group.TapeToken) (ast.Node, error) {
	if tk.Group == nil {
		return newMergeKeyNode(ctx, tk)
	}

	// The scanner typed a block "<<" a string; it is the merge key here.
	inner := tk
	for inner.Group != nil && inner.Group.Len() == 2 {
		inner = inner.Group.At(1)
	}
	if group.IsPlainMergeSpelling(inner) {
		inner.RawToken().Type = token.MergeKeyType
	}

	return p.parseScalarValue(ctx, tk)
}

// refuseMergeKeyAlone rejects a "<<" written as a flow entry with no value, when the merge key is in force.
//
// yaml.org/type/merge.html writes the merge key as "<<" followed by a ':' and a value to merge,
// so "{a: 1, <<}" is not a merge.
// The scanner types "<<" as MergeKeyType only when a ':' follows it, so here it is a plain string.
// As an ordinary key, it would be the string "<<" in a document where other "<<" keys merge.
//
// Only the plain spelling is rejected. Quoting makes it a string under any version,
// so {"<<": {x: 1}, "<<"} is an ordinary repeated key and is recorded as one.
// Under the core schema nothing merges and a bare "<<" is an ordinary key,
// so this returns nil and the duplicate check applies instead.
func (p *Parser) refuseMergeKeyAlone(key ast.MapKeyNode) error {
	if !p.mergeKeysInForce() {
		return nil
	}
	tk := key.GetToken()
	if tk == nil || tk.Type != token.StringType || tk.Value != "<<" {
		return nil
	}

	return yamlerrors.NewSyntax("merge key requires a ':' and a value to merge", tk)
}

// parseMapEntry parses exactly one "key: value" pair at keyTk.
//
// parseMap calls it once per entry, in a loop.
func (p *Parser) parseMapEntry(ctx context, keyTk *group.TapeToken) (*ast.MappingValueNode, error) {
	if keyTk.Group == nil {
		return nil, yamlerrors.NewSyntax(fmt.Sprintf("found %q where a mapping key is expected", keyTk.RawToken().Value), keyTk.RawToken())
	}

	// holdRun keeps the entry's own tokens, which the parser reads again after the value.
	runSeq := keyTk.Seq()
	p.holdRun(runSeq)
	defer p.releaseRun(runSeq)
	if keyTk.GroupType() == group.TokenGroupMapKeyValue {
		node, err := p.parseMapKeyValue(ctx.withGroup(p, keyTk.Group), keyTk.Group, nil)
		if err != nil {
			return nil, err
		}
		ctx.goNext()
		if err := p.validateMapKeyValueNextToken(ctx, keyTk, ctx.currentToken()); err != nil {
			return nil, err
		}

		return node, nil
	}

	// The comment closing the line of the ':' goes to the key when the value starts below it,
	// and to the value otherwise.
	// newMappingValueNode attaches it once both are built, which is too late for a walk: it has already passed both.
	// So pend the comment here.
	colonComment := pendingComment{colon: keyTk.Group.Last()}
	keyPends := p.keyTakesColonComment(ctx, keyTk)
	var prev pendingComment
	if keyPends {
		prev = p.pendComment(colonComment)
	}
	p.markKey()
	key, err := p.parseMapKey(ctx.withGroup(p, keyTk.Group), keyTk.Group)
	if err != nil {
		return nil, err
	}
	// The key goes to the walk before its value is parsed: a writer needs it first,
	// and its token is still on the tape.
	p.handKey(ctx, key)
	if keyPends {
		p.tookComment(colonComment, prev)
	}
	ctx.goNext()

	valueTk := ctx.currentToken()
	sameLine := valueTk != nil && keyTk.Line() == valueTk.Line()
	if sameLine && valueTk.Type() == token.SequenceEntryType {
		return nil, yamlerrors.NewSyntax("a block sequence cannot start on the line of its key", valueTk.RawToken())
	}
	childCtx := p.valueContext(ctx, key)
	// Otherwise the comment goes to the value's first node, which is the null in "a: # c".
	// If the visitor skipped the key, newMappingValueNode gives the comment to the key.
	_, explicit := key.(*ast.MappingKeyNode)
	valuePends := p.walking() && !explicit && !keyPends
	if valuePends {
		prev = p.pendComment(colonComment)
	}
	value, err := p.explicitKeyValue(childCtx, keyTk, key)
	if valuePends {
		p.tookComment(colonComment, prev)
	}
	if err != nil {
		return nil, err
	}
	if p.walking() && p.walk.commentErr != nil {
		return nil, p.walk.commentErr
	}

	// A value on the key's own line completes the entry, so nothing indented under it belongs to this key.
	// The grouping has no group for this case, so sameLine tests the tokens.
	if sameLine {
		if err := p.validateMapKeyValueNextToken(ctx, keyTk, ctx.currentToken()); err != nil {
			return nil, err
		}
	}

	// The entry's token is its ':'.
	// An explicit key may have none: "? a" alone, or "? []: x", whose ':' belongs to the key's own mapping.
	// The entry then takes the '?', the key's first token, as MappingValueNode.Start documents.
	// The group's last token would be wrong: it belongs to the key's content, as "a", or the "[" of "[]".
	colon := keyTk.Group.Last()
	if colon.Type() != token.MappingValueType {
		colon = keyTk.Group.First()
	}

	return p.mappingValue(childCtx, colon, nil, key, value)
}

// keyTakesColonComment reports whether, on a walk, the comment closing the line of keyTk's ':' goes to the key.
//
// It does when the entry's value starts on a later line.
// When the value is absent, its null is on the key's line and takes the comment instead.
// keyTakesColonComment tests for an absent value as parseMapValue does.
func (p *Parser) keyTakesColonComment(ctx context, keyTk *group.TapeToken) bool {
	g := keyTk.Group
	colon := g.Last()
	// Do not test that colon is a ':'.
	// A group token returns the type of its first token, and a key written with a tag ends its group on another group.
	// newMappingValueNode reads the comment from the same token.
	if !p.walking() || g.First().Type() == token.MappingKeyType || ctx.lineComment(colon) == nil {
		return false
	}
	next := ctx.nextNotCommentToken()
	if next == nil || next.Line() == colon.Line() {
		return false
	}
	keyCol := keyTk.Column()
	absent := (next.Column() == keyCol && isMapToken(next)) || (ctx.isFlow && closesFlowEntry(next)) || next.Column() < keyCol

	return !absent
}

// explicitKeyValue reads the value of the entry that starts at keyTk.
//
// An explicit key whose group holds no ':' has no value written, and section 8.2.2 gives the entry an e-node.
// Reading forward would take the token at the column of the '?' as the value:
// "? a" over "1" would read as {a: 1}, a document with no ':' in it, which grammar.NewRecognizer rejects.
//
// explicitKeyValue leaves that token to the enclosing mapping,
// which rejects it if it does not start an entry, as it does for "a:" over "b".
func (p *Parser) explicitKeyValue(ctx context, keyTk *group.TapeToken, key ast.MapKeyNode) (ast.Node, error) {
	g := keyTk.Group
	if tk := ctx.currentToken(); tk != nil &&
		g.First().Type() == token.MappingKeyType && g.Last().Type() != token.MappingValueType {
		// parseMapValue builds the same null for a key whose value is absent,
		// so both forms give the entry the same node.
		// When nothing follows at all, leave it to parseMapValue, which also ends the run.
		return p.handNull(ctx, ctx.insertNullToken(g.Last()))
	}

	return p.parseMapValue(ctx, key, g.Last())
}

func (p *Parser) parseMap(ctx context) (*ast.MappingNode, error) {
	runSeq := ctx.currentToken().Seq()
	p.holdRun(runSeq)
	defer p.releaseRun(runSeq)

	base := p.keys.Base()
	defer p.keys.Close(base)
	ctx = ctx.withMapping(base)

	// The entries are gathered on a stack shared by every mapping, so Values is allocated once, at its length.
	// entryBase marks the start of this mapping's run on that stack.
	entryBase := p.descent.entryBase()
	defer p.descent.dropEntries(entryBase)

	keyTk := ctx.currentToken()

	// The node is built before its entries, so a walk receives the mapping while its token is still on the tape.
	// A parse fills Values at the end.
	// A walk leaves it empty and passes each entry to the visitor.
	mapNode := ctx.arena.Mapping(keyTk.RawToken(), false, nil)
	mapNode.SetPathNode(ctx.path)
	defer p.keys.Open(mapNode)()
	if err := p.descent.nest(mapNode.GetToken()); err != nil {
		return nil, err
	}
	defer p.descent.unnest()
	p.enter(ctx, mapNode, KindMapping)
	// Defer the leave here and not after the entries, so that the walk leaves the mapping even when the parse fails.
	// There are four returns between this line and the end of the loop below.
	defer p.leave(ctx, mapNode)

	// markNodes records the arena's position before each entry.
	// A walk keeps nothing of an entry once the visitor has received it,
	// so rewindNodes reuses its cells for the next one.
	// A parse that builds the tree never rewinds.
	p.markNodes(ctx)

	keyValueNode, err := p.parseMapEntry(ctx, keyTk)
	if err != nil {
		return nil, err
	}
	// The mapping's Start is its first entry's ':', known only now.
	// Enter received the node with the position of its first key instead.
	mapNode.Start = keyValueNode.GetToken()
	p.hold(keyValueNode)
	p.rewindNodes(ctx)

	var tk *group.TapeToken
	if ctx.isComment() {
		tk = ctx.nextNotCommentToken()
	} else {
		tk = ctx.currentToken()
	}
	// Inside a flow collection this mapping is a pair of a flow sequence, "[a: b]", and holds one entry.
	// A key below it in the same column is the next element, and needs a ',' before it.
	// Without the isFlow test, "[a: b # c" over " x: 1, d]" gives the one mapping {a: b, x: 1}.
	for !ctx.isFlow && tk.Column() == keyTk.Column() {
		typ := tk.Type()
		if ctx.isFlow && typ == token.SequenceEndType {
			// [
			// key: value
			// ] <=
			break
		}
		if !isMapToken(tk) {
			return nil, yamlerrors.NewSyntax("a line at the column of a mapping must open an entry: a key and its ':'", tk.RawToken())
		}
		cm := p.parseHeadComment(ctx)
		if typ == token.MappingEndType {
			// a: {
			//  b: c
			// } <=
			ctx.goNext()
			break
		}
		p.markNodes(ctx)
		entry, err := p.parseMapEntry(ctx, ctx.currentToken())
		if err != nil {
			return nil, err
		}
		if err := setHeadComment(cm, entry); err != nil {
			return nil, err
		}
		p.hold(entry)
		p.rewindNodes(ctx)
		if ctx.isComment() {
			tk = ctx.nextNotCommentToken()
		} else {
			tk = ctx.currentToken()
		}
	}
	if !p.walking() || !p.keepsNothing() {
		mapNode.Values = ctx.arena.MappingRun(p.descent.entriesFrom(entryBase))
	}

	if ctx.isComment() {
		if keyTk.Column() <= ctx.currentToken().Column() {
			// A comment at or past the column of the mapping's keys is a foot comment for the last entry,
			// not for the mapping.
			// A walk has already passed that entry and gathers none,
			// so it reads the comment and attaches it to nothing.
			foot := p.parseFootComment(ctx, keyTk.Column())
			if len(mapNode.Values) != 0 {
				last := mapNode.Values[len(mapNode.Values)-1]
				last.FootComment = foot
				last.FootComment.SetPathNode(last.Key.GetPathNode())
				countFootAttached(last.FootComment)
			}
		}
	}
	return mapNode, nil
}

func (p *Parser) validateMapKeyValueNextToken(ctx context, keyTk, tk *group.TapeToken) error {
	if tk == nil {
		return nil
	}
	if tk.Column() <= keyTk.Column() {
		return nil
	}
	if ctx.isComment() {
		return nil
	}
	if ctx.isFlow && (tk.Type() == token.CollectEntryType || tk.Type() == token.SequenceEndType) {
		return nil
	}
	// a: b
	//  c <= this token is invalid.
	return yamlerrors.NewSyntax("value is not allowed in this context. map key-value is pre-defined", tk.RawToken())
}

func isMapToken(tk *group.TapeToken) bool {
	if tk.Group == nil {
		return tk.Type() == token.MappingStartType || tk.Type() == token.MappingEndType
	}
	g := tk.Group
	return g.Type == group.TokenGroupMapKey || g.Type == group.TokenGroupMapKeyValue
}

// parseMapKeyValue parses an entry whose key and value are grouped in g, a [group.TokenGroupMapKeyValue].
//
// Both callers check the group type before calling.
func (p *Parser) parseMapKeyValue(ctx context, g *group.TokenGroup, entryTk *group.TapeToken) (*ast.MappingValueNode, error) {
	if g.First().Group == nil {
		return nil, yamlerrors.NewSyntax(fmt.Sprintf("found %q where a mapping key is expected", g.RawToken().Value), g.RawToken())
	}
	keyGroup := g.First().Group
	p.markKey()
	key, err := p.parseMapKey(ctx.withGroup(p, keyGroup), keyGroup)
	if err != nil {
		return nil, err
	}
	// As in parseMapEntry, the key goes to the walk before its value.
	// The key and the value are in one group here, so parseMapEntry calls this before it passes anything.
	// parseFlowMapEntryAt also calls it, for a flow entry grouped with its value.
	p.handKey(ctx, key)

	c := p.valueContext(ctx, key)
	// enterEntry records the value's entry,
	// which gives the indentation that the node of a property at the end of its line must exceed.
	// parseMapValue does the same for the "k: v" form.
	// Without it, "? a" over ": &a1" would take the "? b" below as the anchored node.
	defer p.descent.enterEntry(int(key.GetToken().Position.Column), true)()

	value, err := p.parseToken(c, g.Last())
	if err != nil {
		return nil, err
	}
	return p.mappingValue(c, keyGroup.Last(), entryTk, key, value)
}

// parseMapKeyValueNode parses the key part of a map-key group.
//
// A key of one scalar token takes the scalar path, which covers every ordinary document.
// A key of more tokens is a flow collection used as a key, and is parsed as a node like any other.
//
// Under %YAML 1.1 a plain key written as a timestamp resolves to one, as a value or a key after a "?" does.
// Read as a string, "2001-12-14" and "2001-12-14 00:00:00" would be two keys,
// and a string key "2001-12-14" beside the timestamp would count as a repeat.
func (p *Parser) parseMapKeyValueNode(ctx context, g *group.TokenGroup) (ast.Node, error) {
	if g.Len() <= 2 {
		node, err := p.parseScalarValue(ctx, g.First())
		if err != nil {
			return nil, err
		}

		return p.resolveTimestamp(ctx, g.First(), node), nil
	}

	return p.parseToken(ctx, g.First())
}

// unreadInGroup returns the first token left in the group at ctx that is not a comment, or nil when there is none.
//
// A comment is not a node, and may come anywhere.
func unreadInGroup(ctx context) *group.TapeToken {
	for !ctx.isTokenNotFound() {
		if tk := ctx.currentToken(); tk.Type() != token.CommentType {
			return tk
		}
		ctx.goNext()
	}

	return nil
}

func (p *Parser) parseMapKey(ctx context, g *group.TokenGroup) (ast.MapKeyNode, error) {
	if g.Type != group.TokenGroupMapKey {
		return nil, yamlerrors.NewSyntax(fmt.Sprintf("found %q where a mapping key is expected", g.RawToken().Value), g.RawToken())
	}
	if g.First().Type() == token.MappingKeyType {
		return p.parseExplicitMapKey(ctx, g)
	}
	if g.Last().Type() != token.MappingValueType {
		return nil, yamlerrors.NewSyntax("a mapping key needs a ':' after it", g.Last().RawToken())
	}

	doneKey := p.descent.enterKey()
	scalar, err := p.parseMapKeyValueNode(ctx, g)
	doneKey()
	if err != nil {
		return nil, err
	}
	key, ok := scalar.(ast.MapKeyNode)
	if !ok {
		return nil, yamlerrors.NewSyntax("this node cannot be a mapping key", scalar.GetToken())
	}
	keyText := p.mapKeyText(key)
	key.SetPathNode(ctx.withChild(p, keyText).path)
	if err := p.validateMapKey(ctx, key, g.Last()); err != nil {
		return nil, err
	}

	return key, nil
}

// parseExplicitMapKey reads the key of group g, which starts with a "?".
func (p *Parser) parseExplicitMapKey(ctx context, g *group.TokenGroup) (ast.MapKeyNode, error) {
	mapKeyTk := g.First()
	if mapKeyTk.Group != nil {
		ctx = ctx.withGroup(p, mapKeyTk.Group)
	}
	key, err := newMappingKeyNode(ctx, mapKeyTk)
	if err != nil {
		return nil, err
	}
	if cm := takeIndicatorComment(ctx, mapKeyTk); cm != nil {
		group := ast.CommentGroup([]*token.Token{cm})
		group.SetPathNode(ctx.path)
		if err := key.SetComment(group); err != nil {
			return nil, err
		}
	}
	if p.explicitMergeKey(ctx) != nil {
		return p.parseExplicitMergeKey(ctx, g, key)
	}

	// A "?" encloses the key node,
	// so the walk enters it before that node and leaves it after, as for an anchor or a tag.
	// Passed afterwards, as parseMapEntry does for a plain key, it would follow its own content,
	// and "? a\n: b" would give three values: a, "?" and b.
	if err := p.descent.nest(key.GetToken()); err != nil {
		return nil, err
	}
	defer p.descent.unnest()
	p.enterKey(ctx, key, KindKey)
	defer p.leave(ctx, key)

	ctx.goNext() // Skip the '?'.
	if ctx.isTokenNotFound() {
		return nil, yamlerrors.NewSyntax("the '?' of an explicit key has no node after it", mapKeyTk.RawToken())
	}

	// The comment on the '?' line moves to the key's node below.
	// A walk passes that node before the move, so pend the comment first.
	var questionComment pendingComment
	var prev pendingComment
	if cm := key.GetComment(); cm != nil && p.walking() {
		questionComment = pendingComment{line: cm}
		prev = p.pendComment(questionComment)
	}
	doneKey := p.descent.enterKey()
	value, err := p.parseToken(ctx, ctx.currentToken())
	doneKey()
	if questionComment.line != nil {
		p.tookComment(questionComment, prev)
	}
	if err != nil {
		return nil, err
	}
	if p.walking() && p.walk.commentErr != nil {
		return nil, p.walk.commentErr
	}
	// Section 8.2.2 gives the key one node (s-l+block-indented(n, block-out)),
	// and everything indented past the '?' belongs to it.
	// A token left over is a second node, which the key cannot hold.
	// Without this check, "? a" over " : b" would lose the b.
	if left := unreadInGroup(ctx); left != nil {
		return nil, yamlerrors.NewSyntax("an explicit key names one node, and this stands past it", left.RawToken())
	}
	scalar, ok := value.(ast.MapKeyNode)
	if !ok {
		return nil, yamlerrors.NewSyntax("this node cannot be a mapping key", value.GetToken())
	}
	// A comment closing the line of the '?' belongs to the key, and the renderer writes it on the key's node,
	// as it does for "? a # note". Left on the MappingKeyNode, no renderer writes it,
	// and "? # c" over "  k" over ": v" would render as "? k" over ": v".
	// The comment moves to the key's own line: "? # c" over "  k" comes back as "? k # c".
	if cm := key.GetComment(); cm != nil && value.GetComment() == cm {
		// A walk moved it already, before the node's Leave.
		ast.TakeComment(key)
	} else if cm != nil && !holdsHeadComment(value) {
		// ast.TakeComment and not SetComment(nil): the tree is being built, and the document's text is not changing.
		// SetComment returns an error when asked to drop a comment written in the document,
		// because the renderer would have no record of the text to remove.
		ast.TakeComment(key)
		if err := value.SetComment(cm); err != nil {
			return nil, err
		}
	}
	key.Value = scalar
	if _, isScalar := value.(ast.ScalarNode); isScalar {
		keyText := p.mapKeyText(scalar)
		key.SetPathNode(ctx.withChild(p, keyText).path)
	}
	// A collection used as a key gets no path: neither YAMLPath nor JSON Pointer has syntax that reaches one.
	// It is still a key, so validateMapKey still checks it for a repeat.
	if err := p.validateMapKey(ctx, key, g.Last()); err != nil {
		return nil, err
	}

	return key, nil
}

// validateMapKey checks key against the mapping key rules, and records it among the keys of the mapping being parsed.
//
// Two entries of one mapping repeat a key when their keys resolve to the same node.
// mapKeyIdentity returns that identity as a name and a kind, so the check needs the key and not its path.
func (p *Parser) validateMapKey(ctx context, key ast.MapKeyNode, colonTk *group.TapeToken) error {
	tk := key.GetToken()
	name, kind := p.mapKeyIdentity(key)
	if key.IsMergeKey() {
		p.recordMergeKeyOnce(ctx, tk, name, kind)
	} else {
		p.recordKeyOnce(ctx, tk, name, kind)
	}
	if ctx.isFlow {
		// A pair written inside a flow sequence is an implicit key: it must fit on one line, with its ':' on that line.
		// A flow mapping's key has neither restriction.
		// It may span lines, with a line break before the ':', so "{foo\n: bar}" is valid.
		if scalar := keyScalarToken(key); ctx.inFlowSequence && scalar != nil && isScalarKeyToken(scalar) {
			// Check both ends of the key: in "[a" over " b: c]" it ends on the ':' line and starts on the line above.
			// The key starts at its first property and ends on its scalar, so "[&a b" over ": c]" breaks the rule too.
			if int(tk.Position.Line) != colonTk.Line() || int(scalar.EndLine()) != colonTk.Line() {
				return yamlerrors.NewSyntax("an implicit key must stand on one line", tk)
			}
		}
		return nil
	}
	if tk.Type != token.StringType && tk.Type != token.SingleQuoteType && tk.Type != token.DoubleQuoteType {
		return nil
	}
	if tk.BreaksAfterLeading() > 0 {
		return yamlerrors.NewSyntax("an implicit key must stand on one line", tk)
	}
	return nil
}

// keyScalarToken returns the token of the node under key's anchors and tags, as x in "&a !!str x".
//
// It returns the key's own token when it has no anchor or tag.
func keyScalarToken(key ast.Node) *token.Token {
	for {
		switch n := key.(type) {
		case *ast.AnchorNode:
			key = n.Value
		case *ast.TagNode:
			key = n.Value
		default:
			if key == nil {
				return nil
			}

			return key.GetToken()
		}
	}
}

// carriesProperty reports whether tk is an anchor or a tag, a property of the node that follows it.
func carriesProperty(tk *group.TapeToken) bool {
	return tk.GroupType() == group.TokenGroupAnchorName || tk.Type() == token.TagType
}

// valueContext returns the context for the value of key.
//
// parseMapKey has already built the key's path and stored it on the key node, so valueContext reads it back.
// A flow collection used as a key has no path, and gets one here from mapKeyText.
func (p *Parser) valueContext(ctx context, key ast.MapKeyNode) context {
	if path := key.GetPathNode(); path != nil {
		return ctx.withPath(path)
	}
	return ctx.withChild(p, p.mapKeyText(key))
}

// refusePropertyBelowKey rejects an anchor or a tag written alone at or before keyCol, below a key with no value.
//
//	key: <no value>
//	&anchor
//
// Such a property has no node:
// it is not indented past the key, so it is not the key's value,
// and nothing follows it on its line to make it the next entry.
//
// A map key that starts with a tag is the next entry of an enclosing mapping, as an untagged key is.
// Its group has the type of its first token, the tag.
// Without the isMapToken test, the key "!!null :" in "a:" over " b:" over "!!null : 1" is rejected here.
func refusePropertyBelowKey(tk *group.TapeToken, keyCol int) error {
	if tk == nil || tk.Column() > keyCol || isMapToken(tk) {
		return nil
	}

	switch {
	case tk.GroupType() == group.TokenGroupAnchorName:
		return yamlerrors.NewSyntax("anchor is not indented past its key", tk.RawToken())
	case tk.Type() == token.TagType:
		return yamlerrors.NewSyntax("tag is not indented past its key", tk.RawToken())
	default:
		return nil
	}
}

func (p *Parser) parseMapValue(ctx context, key ast.MapKeyNode, colonTk *group.TapeToken) (ast.Node, error) {
	tk := ctx.currentToken()
	if tk == nil {
		return p.handNull(ctx, ctx.addNullValueToken(colonTk))
	}

	if ctx.isComment() {
		tk = ctx.nextNotCommentToken()
	}
	keyCol := int(key.GetToken().Position.Column)
	keyLine := int(key.GetToken().Position.Line)

	defer p.descent.enterEntry(keyCol, true)()

	if tk.Column() != keyCol && tk.Line() == keyLine && (tk.GroupType() == group.TokenGroupMapKey || tk.GroupType() == group.TokenGroupMapKeyValue) {
		// a: b:
		//    ^
		//
		// a: b: c
		//    ^
		return nil, yamlerrors.NewSyntax("a mapping value cannot open a mapping on the line of its key", tk.RawToken())
	}

	if tk.Column() == keyCol && isMapToken(tk) {
		// key: <no value>
		// next
		return p.handNull(ctx, ctx.insertNullToken(colonTk))
	}

	if ctx.isFlow && closesFlowEntry(tk) {
		// In "[a:]", "[:]" and "[a, :]" the punctuation belongs to the enclosing collection,
		// so the pair's value is an e-node.
		return p.handNull(ctx, ctx.insertNullToken(colonTk))
	}

	if tk.Line() == keyLine {
		if node, done, err := p.parsePropertyOnKeyLine(ctx, tk, keyCol); done {
			return node, err
		}
	}

	if err := refusePropertyBelowKey(tk, keyCol); err != nil {
		return nil, err
	}

	if tk.Column() < keyCol {
		//   key: <no value>
		// next
		return p.handNull(ctx, ctx.insertNullToken(colonTk))
	}

	if tk.Column() == keyCol && tk.Line() != keyLine && tk.Type() != token.SequenceEntryType {
		// a:
		// b
		// ^
		//
		// A value must be indented further than its key.
		// A token at the key's column can only be another key, handled above,
		// or the '-' of a block sequence, which may be at its key's column.
		//
		// Apply this to every key and not only to a plain or quoted one:
		// otherwise "!!str a:" over "b" and "? a" over ":" over "~" are accepted.
		// The key's token starts the entry in each case, whether it is a property or a '?'.
		return nil, yamlerrors.NewSyntax("value is not indented past its key", tk.RawToken())
	}

	value, err := p.parseToken(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	if err := p.validateAnchorValueInMapOrSeq(value, keyCol); err != nil {
		return nil, err
	}
	return value, nil
}

// parsePropertyOnKeyLine handles a property tk that ends its key's line with no node for it to apply to.
//
// It tests next, the first token after tk that is not a comment.
// It returns an error when next is at or left of the key's column and starts no entry.
// It builds an anchor on a null when next starts the next entry, or is left of the key's column.
// Otherwise done is false.
func (p *Parser) parsePropertyOnKeyLine(ctx context, tk *group.TapeToken, keyCol int) (node ast.Node, done bool, err error) {
	next := ctx.nextNotCommentToken()
	if nextType := next.Type(); carriesProperty(tk) &&
		next != nil && next.Column() <= keyCol && !isMapToken(next) &&
		nextType != token.SequenceEntryType && nextType != token.DocumentHeaderType && nextType != token.DocumentEndType {
		// key: &anchor
		// next
		// ^
		//
		// The property is on the key's line, so its node is a block node and must be indented past the key.
		// At the key's column a token can only start the next entry, and this one does not.
		return nil, true, yamlerrors.NewSyntax("value is not indented past its key", next.RawToken())
	}

	if tk.GroupType() == group.TokenGroupAnchorName && (next.Column() == keyCol && isMapToken(next) || next.Column() < keyCol) {
		// key: &anchor
		// next
		//
		//   key: &anchor
		// next
		//
		// A comment may come between the two.
		// It belongs to the entry below, so nextNotCommentToken skips it.
		group := group.NewTokenGroup(group.TokenGroupAnchor, []*group.TapeToken{tk, ctx.createImplicitNullToken(tk)})
		node, err := ctx.passed(p.parseAnchor(ctx.withGroup(p, group), group))

		return node, true, err
	}

	return nil, false, nil
}

// refuseCollectionKey returns the error for a mapping key JSON cannot write, or nil when the key is a scalar.
//
// A "?" key, an anchor and a tag enclose the key, so the loop unwraps them to reach the node a converter would write.
// The loop follows an alias to its anchored node: after "a: &x [1, 2]", the key "? *x" is a sequence.
//
// The loop always ends.
// An anchor's value is never another anchor and never an alias:
// the parser rejects "&x &y 1", and "&x *y" because section 7.1 gives an alias no properties.
// So the loop follows at most one alias, to a tag or a node.
func refuseCollectionKey(key ast.MapKeyNode) error {
	var (
		node ast.Node = key
		// at, when set, places the caret of the error. Following an alias lands on the anchored node,
		// elsewhere in the document, so the alias token keeps the caret on the key.
		at *token.Token
	)

	for {
		switch n := node.(type) {
		case *ast.MappingKeyNode:
			node = n.Value
		case *ast.AnchorNode:
			node = n.Value
		case *ast.TagNode:
			node = n.Value
		case *ast.AliasNode:
			at, node = n.GetToken(), n.Target
		case *ast.MappingNode, *ast.MappingValueNode:
			return yamlerrors.NewNotJSON("a mapping cannot be a JSON key", drawnAt(at, node))
		case *ast.SequenceNode:
			return yamlerrors.NewNotJSON("a sequence cannot be a JSON key", drawnAt(at, node))
		default:
			return nil
		}
		if node == nil {
			return nil
		}
	}
}
