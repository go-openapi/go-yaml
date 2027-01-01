// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser/internal/group"
	"github.com/go-openapi/go-yaml/parser/internal/key"
	"github.com/go-openapi/go-yaml/token"
)

func (p *Parser) parseFlowMap(ctx context) (*ast.MappingNode, error) {
	base := p.keys.Base()
	defer p.keys.Close(base)
	ctx = ctx.withMapping(base)

	// The '{' is the node's token, and leave passes the node to the visitor again once every entry is read.
	// A walk moves the tape's tail past the '{' as it passes the entries,
	// so holdRun keeps its chunk until the mapping closes.
	// Without it, in a flow mapping long enough to refill that chunk,
	// the root's leave reads the ',' of an entry deep inside it.
	runSeq := ctx.currentToken().Seq()
	p.holdRun(runSeq)
	defer p.releaseRun(runSeq)

	node, err := newMappingNode(ctx, ctx.currentToken().RawToken(), true, nil)
	if err != nil {
		return nil, err
	}
	defer p.keys.Open(node)()
	if err := p.descent.nest(node.GetToken()); err != nil {
		return nil, err
	}
	defer p.descent.unnest()
	p.enter(ctx, node, KindMapping)
	defer p.leave(ctx, node)

	// The comment closing the "{" line is recorded against the "{",
	// and the loop below reads only comments in front of a token.
	node.StartComment = openerComment(ctx, ctx.currentToken())

	// The entries are gathered on the same stack as in parseMap,
	// so Values is allocated once, at its length, when the '}' closes the mapping.
	// entryBase marks the start of this mapping's run on that stack.
	entryBase := p.descent.entryBase()
	defer p.descent.dropEntries(entryBase)

	ctx.goNext() // Skip the '{'.

	isFirst := true
	for ctx.next() {
		// As in a flow sequence: a comment may precede the ',' as well as
		// follow it.
		headComment := p.parseHeadComment(ctx)
		if ctx.isTokenNotFound() {
			break
		}

		tk := ctx.currentToken()
		if tk.Type() == token.MappingEndType {
			node.End = tk.RawToken()
			node.FootComment = headComment
			countFootAttached(node.FootComment)
			break
		}

		var entryTk *group.TapeToken
		if tk.Type() == token.CollectEntryType {
			// ns-s-flow-map-entries starts with an entry, so a ',' cannot come first: "{,}" is not a mapping.
			if isFirst {
				return nil, yamlerrors.NewSyntax("a flow mapping entry is missing before ','", tk.RawToken())
			}
			entryTk = tk
			if err := attachTrailingComment(ctx, entryTk, lastOf(p.descent.entriesFrom(entryBase))); err != nil {
				return nil, err
			}
			ctx.goNext()
			if next := p.parseHeadComment(ctx); next != nil {
				headComment = mergeComments(headComment, next)
			}
		} else if !isFirst {
			return nil, yamlerrors.NewSyntax("a flow mapping needs ',' or '}' after an entry", tk.RawToken())
		}

		if tk := ctx.currentToken(); tk.Type() == token.MappingEndType {
			// A ',' before the '}', as in "{ a, }", ends the mapping.
			node.End = tk.RawToken()
			node.TrailingComma = rawOf(entryTk)
			break
		}

		if ctx.isTokenNotFound() {
			// The tape ends after the ',' because the input ends,
			// or because the scanner stopped on a token it could not read.
			// unclosed returns the scanner's error if there is one.
			break
		}

		mapKeyTk := ctx.currentToken()
		entered := len(p.descent.entriesFrom(entryBase))
		// The comment closing the key's line is recorded against the key's group and not its token,
		// so the key's constructor does not find it.
		// Take it here, and put it on the key below.
		keyComment := ctx.takeLineComment(mapKeyTk)
		p.markNodes(ctx)
		keyComment, err := p.parseFlowMapEntryWithKeyComment(ctx, tk, mapKeyTk, entryTk, keyComment)
		if err != nil {
			return nil, err
		}
		if err := attachEntryComments(p.descent.entriesFrom(entryBase), entered, keyComment, headComment); err != nil {
			return nil, err
		}
		p.rewindNodes(ctx)
		isFirst = false
	}
	if node.End == nil {
		return nil, p.unclosed("a flow mapping is not closed by '}'", node.Start)
	}
	if entries := p.descent.entriesFrom(entryBase); len(entries) != 0 {
		node.Values = ctx.arena.MappingRun(entries)
	}

	// The comment closing the "}" line, as in "} # comment".
	if err := setLineComment(ctx, node, ctx.currentToken()); err != nil {
		return nil, err
	}
	ctx.goNext() // Skip the '}'.
	return node, nil
}

// parseFlowMapEntryAt reads the entry of a flow mapping that starts at mapKeyTk, and holds it for the mapping.
//
// entryTk is the ',' before the entry, or nil.
// The entry is a key grouped with its value, a key followed by a ':', or a key alone.
func (p *Parser) parseFlowMapEntryAt(ctx context, tk, mapKeyTk, entryTk *group.TapeToken) error {
	switch mapKeyTk.GroupType() {
	case group.TokenGroupMapKeyValue:
		value, err := p.parseMapKeyValue(ctx.withGroup(p, mapKeyTk.Group), mapKeyTk.Group, entryTk)
		if err != nil {
			return err
		}
		p.hold(value)
		ctx.goNext()
	case group.TokenGroupMapKey:
		mapValue, err := p.parseFlowMapPair(ctx, mapKeyTk, entryTk)
		if err != nil {
			return err
		}
		p.hold(mapValue)
	default:
		entry, err := p.parseFlowMapBareKey(ctx, tk, mapKeyTk, entryTk)
		if err != nil {
			return err
		}
		p.hold(entry)
	}

	return nil
}

// parseFlowMapPair reads a flow mapping entry whose key is followed by a ':', as in "{a: b}" or "{a:}".
//
// The cursor ends on the value's last token, or past the ':' when the value is left out.
func (p *Parser) parseFlowMapPair(ctx context, mapKeyTk, entryTk *group.TapeToken) (*ast.MappingValueNode, error) {
	p.markKey()
	key, err := p.parseMapKey(ctx.withGroup(p, mapKeyTk.Group), mapKeyTk.Group)
	if err != nil {
		return nil, err
	}
	p.handKey(ctx, key)
	ctx = p.valueContext(ctx, key)
	colonTk := mapKeyTk.Group.Last()
	// A ',' or '}' right after the ':' leaves the value out, and the cursor moves past the ':' only once
	// the entry is held; otherwise it moves onto the value before reading it.
	omitted := p.isFlowMapDelim(ctx.nextToken())
	value, err := p.flowMapValue(ctx, colonTk, omitted)
	if err != nil {
		return nil, err
	}
	mapValue, err := p.mappingValue(ctx, colonTk, entryTk, key, value)
	if err != nil {
		return nil, err
	}
	if omitted {
		ctx.goNext()
	}

	return mapValue, nil
}

// parseFlowMapBareKey reads a flow mapping entry written as a key alone, as in "{a}", "{&a}" or "{[a, b]}".
//
// The value is a null, which the walk passes to the visitor.
// tk is the current token of the caller's loop, for the error position.
func (p *Parser) parseFlowMapBareKey(ctx context, tk, mapKeyTk, entryTk *group.TapeToken) (*ast.MappingValueNode, error) {
	if opensAFlowCollection(mapKeyTk) || ctx.propertiesOpenAFlowCollection() {
		// A collection written as an entry of a flow mapping is a key with no value:
		// "{[a, b]}" holds the one entry [a, b]: null, as "{a}" holds a: null.
		// The ',' or '}' follows the collection's closer and not its first token,
		// so the branch below, which reads a key of one token, does not apply.
		//
		// Properties in front of the collection, as in "{&a {x: 1}}" or "{!!seq [1]}", belong to the key.
		// The grouper joins a property only to a scalar,
		// so the entry starts at the property and the collection comes after it.
		return p.flowCollectionKeyAlone(ctx, mapKeyTk, entryTk)
	}
	if !p.isFlowMapDelim(ctx.nextToken()) {
		errTk := mapKeyTk
		if errTk == nil {
			errTk = tk
		}
		return nil, yamlerrors.NewSyntax("a flow mapping entry must be followed by ':', ',' or '}'", errTk.RawToken())
	}
	// Do not read the key under quiet:
	// the walk then passes its anchors and tags as they open,
	// as for "{&a x: 1}", and markKey marks the outermost one as a key.
	// Read under quiet and passed once built, "{&a x}" gives the anchor without the "x",
	// and "{!!str &a x}" the tag without its anchor.
	// parseScalarValue does not pass a plain scalar, so handKey passes it below.
	p.markKey()
	scalar, err := p.parseScalarValue(ctx, mapKeyTk)
	if err != nil {
		return nil, err
	}
	// A plain key written as a timestamp resolves to one under %YAML 1.1,
	// as parseMapKeyValueNode does in a block mapping.
	// resolveTimestamp then passes the tag as the key, so handKey has nothing left to pass.
	key, _ := p.resolveTimestamp(ctx, mapKeyTk, scalar).(ast.MapKeyNode)
	p.handKey(ctx, key)

	if err := p.refuseMergeKeyAlone(key); err != nil {
		return nil, err
	}

	name, kind := p.mapKeyIdentity(key)
	p.recordKeyOnce(ctx, key.GetToken(), name, kind)

	// "{p}" leaves the value out, and the walk passes a null in its place.
	value, err := p.handNull(ctx, ctx.insertNullToken(mapKeyTk))
	if err != nil {
		return nil, err
	}
	mapValue, err := p.mappingValue(ctx, mapKeyTk, entryTk, key, value)
	if err != nil {
		return nil, err
	}
	if ctx.currentToken() == mapKeyTk {
		// A plain scalar key is still the current token, so skip it.
		// parseScalarValue already moved past a property group key, the "&a" of "{&a}",
		// and another goNext would skip the '}'.
		ctx.goNext()
	}

	return mapValue, nil
}

// attachEntryComments puts keyComment, which closes the key's line, on the key of the entry at index entered,
// and headComment, written above the entry, on the entry itself.
//
// A walk gathers no entries, so the length checks skip both there.
func attachEntryComments(
	entries []*ast.MappingValueNode, entered int, keyComment *token.Token, headComment *ast.CommentGroupNode,
) error {
	if keyComment != nil && len(entries) > entered {
		if key := entries[entered].Key; key != nil && key.GetComment() == nil {
			group := ast.CommentGroup([]*token.Token{keyComment})
			group.SetPathNode(key.GetPathNode())
			if err := key.SetComment(group); err != nil {
				return err
			}
		}
	}
	if headComment != nil && len(entries) > entered {
		// The comment introduces this entry, so it goes above it.
		// A walk gathers no entries, so the length check above skips it there.
		if err := entries[entered].SetComment(headComment); err != nil {
			return err
		}
	}

	return nil
}

// parseFlowMapEntryWithKeyComment reads the entry at mapKeyTk, and returns the comment left for attachEntryComments.
//
// It returns keyComment, or nil when a walk has already put the comment on the key.
// A walk passes the key before attachEntryComments runs, so the key takes the comment at its Leave.
func (p *Parser) parseFlowMapEntryWithKeyComment(
	ctx context, tk, mapKeyTk, entryTk *group.TapeToken, keyComment *token.Token,
) (*token.Token, error) {
	var pending, prev pendingComment
	if keyComment != nil && p.walking() {
		pending = pendingComment{line: ast.CommentGroup([]*token.Token{keyComment})}
		prev = p.pendComment(pending)
	}
	err := p.parseFlowMapEntryAt(ctx, tk, mapKeyTk, entryTk)
	if pending.line != nil && p.tookComment(pending, prev) {
		keyComment = nil
	}
	if err != nil {
		return nil, err
	}
	if p.walking() && p.walk.commentErr != nil {
		return nil, p.walk.commentErr
	}

	return keyComment, nil
}

// flowMapValue reads the value of a flow mapping entry whose ':' is colonTk.
//
// When omitted is true, as for p in "{p: , q: 2}", it returns a null, which the walk passes like any other value.
// Otherwise it moves the cursor onto the value and reads it.
func (p *Parser) flowMapValue(ctx context, colonTk *group.TapeToken, omitted bool) (ast.Node, error) {
	if omitted {
		return p.handNull(ctx, ctx.insertNullToken(colonTk))
	}
	ctx.goNext()
	if ctx.isTokenNotFound() {
		return nil, yamlerrors.NewSyntax("a flow mapping is not closed by '}'", colonTk.RawToken())
	}
	if tk := ctx.currentToken(); tk.GroupType() == group.TokenGroupMapKey || tk.GroupType() == group.TokenGroupMapKeyValue {
		// "{a: b: c}": a flow mapping entry holds one pair, and its value is a node, not another pair.
		// parseMapValue rejects the same in block context, but only for a pair on the key's line.
		// In a flow collection the value may be on the next line, so there is no such test here.
		//
		// The usual cause is a missing comma between two entries: "foo: 1" over "bar: 2" reads "1 bar" as foo's value.
		// So the message is the same as for a missing comma in the loop, and the caret goes on the second ':'.
		return nil, yamlerrors.NewSyntax("a flow mapping needs ',' or '}' after an entry", pairColon(tk).RawToken())
	}

	trailing, prev := p.pendTrailingComment(ctx)
	value, err := p.parseToken(ctx, ctx.currentToken())
	if trailing.colon != nil {
		p.tookComment(trailing, prev)
	}

	return value, err
}

// pendTrailingComment pends the comment after the ',' that follows the scalar at ctx on its line, for the scalar.
//
// attachTrailingComment gives it to the scalar once the ',' is read, which is too late for a walk:
// the scalar has already gone to the visitor.
// The grouper records the comment only once the token past it is read, so pendTrailingComment reads that token first.
// It covers a scalar of one token only:
// a collection or a node with properties still reaches its Leave without the comment.
func (p *Parser) pendTrailingComment(ctx context) (pending, prev pendingComment) {
	if !p.walking() {
		return pendingComment{}, pendingComment{}
	}
	tk, comma := ctx.currentToken(), ctx.nextToken()
	if tk == nil || tk.Group != nil || isProperty(tk) || opensAFlowCollection(tk) ||
		comma == nil || comma.Type() != token.CollectEntryType || comma.Line() != tk.Line() {
		return pendingComment{}, pendingComment{}
	}
	ctx.drawPast(comma)
	if ctx.lineComment(comma) == nil {
		return pendingComment{}, pendingComment{}
	}
	pending = pendingComment{colon: comma}

	return pending, p.pendComment(pending)
}

// pairColon returns the ':' of the pair grouped in tk, or tk itself when it holds no pair.
// A key-value group holds its key group first, and a key group ends on its ':'.
func pairColon(tk *group.TapeToken) *group.TapeToken {
	g := tk.Group
	if g != nil && g.Type == group.TokenGroupMapKeyValue && g.First() != nil {
		g = g.First().Group
	}
	if g == nil || g.Type != group.TokenGroupMapKey || g.Last() == nil {
		return tk
	}

	return g.Last()
}

// unclosed returns the error for a flow collection that ran out of tokens before its closer.
//
// The scanner rejects a continuation line that is not indented past the line the collection opened on,
// and the reader keeps that error in err, because the descent's pull cannot return it.
// The descent sees only the end of the tokens.
// So unclosed returns the reader's error if there is one, which names the badly indented line, as libfyaml does.
// Otherwise it reports the missing "]" or "}" at the opener, with the message fallback.
func (p *Parser) unclosed(fallback string, at *token.Token) error {
	if p.reader != nil && p.reader.err != nil {
		return p.reader.err
	}

	return yamlerrors.NewSyntax(fallback, at)
}

// opensAFlowCollection reports whether tk is a '[' or a '{'.
func opensAFlowCollection(tk *group.TapeToken) bool {
	switch tk.Type() {
	case token.SequenceStartType, token.MappingStartType:
		return true
	default:
		return false
	}
}

// flowCollectionKeyAlone reads a flow mapping entry written as a collection with no value, and gives it a null value.
//
// The reference parser reads "{[a, b]}" as one entry keyed on the sequence, and "{[a," over " b]}" as the same.
// An entry of a flow mapping is a key, with or without a ':' after it,
// so it is not limited to one line or to a number of characters, as an implicit key is elsewhere.
func (p *Parser) flowCollectionKeyAlone(ctx context, keyTk, entryTk *group.TapeToken) (*ast.MappingValueNode, error) {
	p.markKey()
	collection, err := p.parseToken(ctx, keyTk)
	if err != nil {
		return nil, err
	}

	key, ok := collection.(ast.MapKeyNode)
	if !ok {
		return nil, yamlerrors.NewSyntax("this node cannot be a mapping key", keyTk.RawToken())
	}
	p.handKey(ctx, key)

	name, kind := p.mapKeyIdentity(key)
	p.recordKeyOnce(ctx, key.GetToken(), name, kind)

	// Give the entry and its null the position after the collection's closer,
	// where the value would be written, as an entry with a value takes the position of its ':'.
	// At the '[' they would come before the key's own tokens,
	// and the verbatim descent would read a document that goes backwards.
	at := ctx.currentToken()
	if at == nil {
		at = keyTk
	}
	// newMappingValueNode gives the null the comment closing the line of at,
	// but only after the walk has passed the null.
	// So pend the comment first.
	pending := pendingComment{colon: at}
	prev := p.pendComment(pending)
	value, err := p.handNull(ctx, ctx.insertNullToken(at))
	p.tookComment(pending, prev)
	if err != nil {
		return nil, err
	}
	if p.walking() && p.walk.commentErr != nil {
		return nil, p.walk.commentErr
	}

	return p.mappingValue(ctx, at, entryTk, key, value)
}

// propertiesOpenAFlowCollection reports whether the current token is an anchor or a tag, and the first token after
// the run of anchors and tags opens a flow collection, as "&a !!map {" does.
//
// The collection must not be grouped.
// "{x: 1}:" makes a key group that starts with '{' when a comment separates the property from it,
// and parseFlowMapPair reads that group.
func (c context) propertiesOpenAFlowCollection() bool {
	i := c.tokenRef.idx
	for isProperty(c.tokenRef.at(i)) {
		i++
	}
	if i == c.tokenRef.idx {
		return false
	}
	tk := c.tokenRef.at(i)

	return tk.GroupType() == group.TokenGroupNone && opensAFlowCollection(tk)
}

// isProperty reports whether tk is an anchor or a tag not grouped with the node after it.
func isProperty(tk *group.TapeToken) bool {
	if tk == nil {
		return false
	}
	if tk.GroupType() == group.TokenGroupAnchorName {
		return true
	}

	return tk.GroupType() == group.TokenGroupNone && tk.Type() == token.TagType
}

func (p *Parser) isFlowMapDelim(tk *group.TapeToken) bool {
	return tk.Type() == token.MappingEndType || tk.Type() == token.CollectEntryType
}

// closesFlowEntry reports whether tk is a ',', a '}' or a ']', each of which ends a flow collection's entry.
func closesFlowEntry(tk *group.TapeToken) bool {
	switch tk.Type() {
	case token.CollectEntryType, token.MappingEndType, token.SequenceEndType:
		return true
	default:
		return false
	}
}

func (p *Parser) parseFlowSequence(ctx context) (*ast.SequenceNode, error) {
	// Keep the '[' for the sequence's leave, as parseFlowMap keeps its '{'.
	runSeq := ctx.currentToken().Seq()
	p.holdRun(runSeq)
	defer p.releaseRun(runSeq)

	node, err := newSequenceNode(ctx, ctx.currentToken(), true)
	if err != nil {
		return nil, err
	}
	if err := p.descent.nest(node.GetToken()); err != nil {
		return nil, err
	}
	defer p.descent.unnest()
	p.enter(ctx, node, KindSequence)
	defer p.leave(ctx, node)
	orderedMap := p.keys.TakeOrderedMap()
	if orderedMap {
		defer p.keys.OpenOrderedMap(node)()
	}
	// When this sequence is the value of a "<<" in an "!!omap" entry,
	// each of its mappings is a source of the entry's key.
	mergeMark, mergeSeq := p.keys.MergeSequence()
	p.keys.UnmarkEntry()
	marks := entryMarks{orderedMap: orderedMap, merge: mergeMark, mergeSeq: mergeSeq}

	// The elements are gathered on the same stack as in parseSequence,
	// so fillSequence allocates each slice once, when the ']' closes the sequence.
	// base indexes the start of this sequence's elements on the stack.
	base := p.descent.seqBase()
	defer p.descent.dropSeqEntries(base)

	ctx.goNext() // Skip the '['.

	// index counts the elements read. A walk gathers no element, so len(node.Values) cannot count them.
	var index uint
	isFirst := true
	for ctx.next() {
		// A comment may come anywhere a separation may, including before the ',' after an element.
		// Collect it here, and read the token after it to find what comes next.
		headComment := p.parseHeadComment(ctx)
		if ctx.isTokenNotFound() {
			break
		}

		tk := ctx.currentToken()
		if tk.Type() == token.SequenceEndType {
			node.End = tk.RawToken()
			node.FootComment = headComment
			countFootAttached(node.FootComment)
			break
		}

		var entryTk *group.TapeToken
		if tk.Type() == token.CollectEntryType {
			if isFirst {
				return nil, yamlerrors.NewSyntax("a flow sequence entry is missing before ','", tk.RawToken())
			}
			entryTk = tk
			if err := attachTrailingComment(ctx, entryTk, lastValue(p.descent.seqEntriesFrom(base))); err != nil {
				return nil, err
			}
			ctx.goNext()
			if next := p.parseHeadComment(ctx); next != nil {
				headComment = mergeComments(headComment, next)
			}
		} else if !isFirst {
			return nil, yamlerrors.NewSyntax("a flow sequence needs ',' or ']' after an entry", tk.RawToken())
		}

		if tk := ctx.currentToken(); tk.Type() == token.SequenceEndType {
			// A ',' before the ']', as in "[ a, ]", ends the sequence.
			node.End = tk.RawToken()
			node.TrailingComma = rawOf(entryTk)
			break
		}

		if ctx.isTokenNotFound() {
			break
		}

		ctx := ctx.withIndex(p, index)
		value, seqEntry, err := p.parseFlowSequenceElement(ctx, index, marks, entryTk, headComment)
		if err != nil {
			return nil, err
		}
		index++
		p.holdFlowElement(ctx, pendingEntry{value: value, entry: seqEntry, headComment: headComment, comma: rawOf(entryTk)})

		isFirst = false
	}
	if node.End == nil {
		return nil, p.unclosed("a flow sequence is not closed by ']'", node.Start)
	}
	fillSequence(node, p.descent.seqEntriesFrom(base))

	// The comment closing the "]" line, as in "] # comment".
	if err := setLineComment(ctx, node, ctx.currentToken()); err != nil {
		return nil, err
	}
	ctx.goNext() // Skip the ']'.
	return node, nil
}

// entryMarks records how the key ledger takes the elements of a flow sequence:
// as the entries of an "!!omap",
// or as sources of the key of the "!!omap" entry whose "<<" has the sequence as its value.
type entryMarks struct {
	orderedMap bool
	merge      key.Mark
	mergeSeq   bool
}

// parseFlowSequenceElement reads the element at index of a flow sequence.
//
// It also returns the sequenceEntry node, which holds the ',' before the element and its comments,
// and is nil when the parse drops comments.
// Under an ordered map, it marks the element as an entry while reading it.
func (p *Parser) parseFlowSequenceElement(
	ctx context, index uint, marks entryMarks, entryTk *group.TapeToken, headComment *ast.CommentGroupNode,
) (ast.Node, *ast.SequenceEntryNode, error) {
	switch {
	case marks.orderedMap:
		p.keys.MarkEntry(int(index))
	case marks.mergeSeq:
		p.keys.Remark(marks.merge)
	}
	p.markNodes(ctx)
	trailing, prev := p.pendTrailingComment(ctx)
	value, err := p.parseToken(ctx, ctx.currentToken())
	if trailing.colon != nil {
		p.tookComment(trailing, prev)
	}
	if marks.orderedMap || marks.mergeSeq {
		p.recordAliasEntry(value)
	}
	p.keys.UnmarkEntry()
	if err != nil {
		return nil, nil, err
	}
	seqEntry, err := p.sequenceEntry(ctx, entryTk, value, headComment)
	if err != nil {
		return nil, nil, err
	}

	return value, seqEntry, nil
}

// holdFlowElement keeps an element for the flow sequence being read.
//
// When keepsNothing is true on a walk, the visitor has received the element,
// so holdFlowElement drops it and returns its node cells to the arena for the next one.
// Inside a key it keeps the elements, because they name the key.
func (p *Parser) holdFlowElement(ctx context, elem pendingEntry) {
	if p.walking() && p.keepsNothing() {
		p.rewindNodes(ctx)

		return
	}
	p.descent.holdSeqEntry(elem)
}

// lastValue returns the value of the last entry held, or nil when there is none.
func lastValue(entries []pendingEntry) ast.Node {
	if len(entries) == 0 {
		return nil
	}

	return entries[len(entries)-1].value
}

// rawOf returns the raw token of tk, or nil when tk is nil.
func rawOf(tk *group.TapeToken) *token.Token {
	if tk == nil {
		return nil
	}

	return tk.RawToken()
}
