// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
	"strings"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser/internal/group"
	"github.com/go-openapi/go-yaml/token"
)

func (p *Parser) parseScalarTag(ctx context) (*ast.TagNode, error) {
	tag, err := p.parseTag(ctx)
	if err != nil {
		return nil, err
	}
	if tag.Value == nil {
		return nil, yamlerrors.NewSyntax("a scalar tag stands on a node that is not a scalar", tag.GetToken())
	}
	if _, ok := tag.Value.(ast.ScalarNode); !ok {
		return nil, yamlerrors.NewSyntax("a scalar tag stands on a node that is not a scalar", tag.GetToken())
	}
	return tag, nil
}

func (p *Parser) parseTag(ctx context) (*ast.TagNode, error) {
	tagTk := ctx.currentToken()
	tagRawTk := tagTk.RawToken()
	// The tag is the node's token, and leave passes the node to the visitor again after the whole value.
	// Keep its chunk, as parseFlowMap does for its '{'.
	// Without holdRun, a walk over a long collection refills the chunk,
	// and a "!!map" over a commented block mapping ends with a token of no width at 0:0.
	runSeq := tagTk.Seq()
	p.holdRun(runSeq)
	defer p.releaseRun(runSeq)
	if handle, named := namedTagHandle(tagRawTk.Value); named {
		if _, declared := p.tagHandles[handle]; !declared {
			return nil, yamlerrors.NewSyntax(
				fmt.Sprintf("tag handle %s is not defined by a TAG directive", handle), tagRawTk)
		}
	}
	node, err := newTagNode(ctx, tagTk)
	if err != nil {
		return nil, err
	}
	node.URI = p.resolveTag(tagRawTk.Value)
	node.LaxTags = p.opts.laxTags
	node.Schema = p.schemaInForce()

	// The tag encloses its value, so the visitor gets the tag's Enter before the value and its Leave after,
	// as for an anchor in readAnchorValue.
	// The walk does not pass a tagged scalar on its own,
	// because parseScalarValue builds it without going through parseToken.
	if err := p.descent.nest(node.GetToken()); err != nil {
		return nil, err
	}
	defer p.descent.unnest()
	p.enter(ctx, node, KindTag)
	defer p.leave(ctx, node)

	ctx.goNext()

	// The comment lines under a tag that ends its line go to the tag's value, unless that value is the empty node:
	// the next entry starts, or nothing follows.
	// The comments then come after the entry, and stay on the tape for the next node, as they do with no tag.
	// If the empty node took them, "k: !!null # c2" over "  # c3" over "j: 1" would render with a "null" under "# c3".
	//
	// Test for the empty node before reading the comments, because the cursor only moves forward.
	// parseTagValue builds the empty node without moving the cursor,
	// so pass it the token past the comments while the cursor stays on them.
	var (
		comment  *ast.CommentGroupNode
		tagValue ast.Node
	)
	if after := ctx.nextNotCommentToken(); ctx.isComment() && p.tagStandsOnNothing(node.URI, tagRawTk, after) {
		tagValue, err = p.parseTagValue(ctx, node.URI, tagRawTk, after)
	} else {
		comment = p.parseHeadComment(ctx)
		// A walk passes a collection to the visitor while the parser builds it,
		// so the collection takes the comment through pendComment.
		pending := pendingComment{head: comment}
		var prev pendingComment
		if comment != nil {
			prev = p.pendComment(pending)
		}
		tagValue, err = p.parseTagValue(ctx, node.URI, tagRawTk, ctx.currentToken())
		if comment != nil && p.tookComment(pending, prev) {
			comment = nil
		}
	}
	if err != nil {
		return nil, err
	}
	if p.walking() && p.walk.commentErr != nil {
		return nil, p.walk.commentErr
	}
	if second := secondTag(tagValue); second != nil {
		return nil, yamlerrors.NewSyntax("a node takes at most one tag", second.GetToken())
	}
	if err := setHeadComment(comment, tagValue); err != nil {
		return nil, err
	}
	node.Value = tagValue
	if name, known := token.ReservedTagOf(node.URI); known && name == token.MergeTag && !spellsTheMergeKey(tagValue) {
		// tag:yaml.org,2002:merge has one value, "<<".
		// The grouper rejects "!!merge" over any other scalar.
		// This check rejects the rest:
		// the empty node, as in "a: !!merge", a collection,
		// and the tags that the grouper cannot resolve without the TAG directives,
		// "!<tag:yaml.org,2002:merge>" and a declared handle.
		return nil, yamlerrors.NewSyntax("a !!merge tag must stand on '<<'", tagRawTk)
	}
	if p.opts.jsonCompatible {
		if err := jsonNumberless(node); err != nil {
			return nil, err
		}
	}
	p.anchors.retag(node)

	return node, nil
}

// tagStandsOnNothing reports whether the value of a tag is the empty node, when a comment ends the tag's line.
//
// tk is the first token past the comment lines, on a line below the tag's.
// The result must match the node that parseTagValue builds for tk.
//
// The value is the empty node when tk closes the enclosing collection or starts its next entry,
// or when nothing follows.
// A scalar tag may take a plain scalar from the line below, so for it startsEntry(tk) must be true as well.
func (p *Parser) tagStandsOnNothing(uri string, tagRawTk *token.Token, tk *group.TapeToken) bool {
	if tk == nil || endsValue(tk) {
		return true
	}
	if !p.descent.opensNextEntry(tk, int(tagRawTk.Position.Line)) {
		return false
	}

	tag, _ := token.ReservedTagOf(uri)
	switch tag {
	case token.IntegerTag, token.FloatTag, token.StringTag, token.BinaryTag, token.TimestampTag, token.BooleanTag, token.NullTag:
		return startsEntry(tk)
	default:
		return true
	}
}

// spellsTheMergeKey reports whether value, under any anchor, is a "<<".
//
// It is either the merge key, or the plain string that the parser builds when the merge key is not in force.
func spellsTheMergeKey(value ast.Node) bool {
	if anchor, ok := value.(*ast.AnchorNode); ok {
		value = anchor.Value
	}
	switch n := value.(type) {
	case *ast.MergeKeyNode:
		return true
	case *ast.StringNode:
		// Accept a plain "<<" only.
		// The scanner or the grouper types it MergeKeyType,
		// or the scanner leaves it a string when no ':' follows on its line.
		// A quoted "<<" is a string under any tag.
		tk := n.GetToken()
		return n.Value == "<<" && tk != nil && (tk.Type == token.MergeKeyType || tk.Type == token.StringType)
	default:
		return false
	}
}

// secondTag returns the second tag written on a tagged node, or nil.
//
// A node takes at most one tag and one anchor, in either order:
// c-ns-properties is a tag and an optional anchor, or an anchor and an optional tag.
// The two may be on separate lines, so the parser reads "!a" over "!b x" as a tag whose value is a tag,
// and "!a &x" over "!b y" as a tag whose value is an anchor on a tag.
//
// A tag on the first key of a block mapping is inside the mapping node.
// In "!a" over "!b k: v" one tag types the mapping and the other its key, so there is no second tag.
func secondTag(value ast.Node) *ast.TagNode {
	if anchor, ok := value.(*ast.AnchorNode); ok {
		value = anchor.Value
	}
	if tag, ok := value.(*ast.TagNode); ok {
		return tag
	}

	return nil
}

// jsonNumberless returns an error for a "!!float" tag on an infinity or a NaN, which are not JSON numbers.
// It applies under [WithJSONCompatible].
//
// parseScalarValue rejects an untagged ".inf" by its token type.
// A written tag sets the scalar's type, so parseScalarValue leaves a tagged one to this check:
// "!!str .inf" is the string ".inf", and "!!float .inf" is rejected.
func jsonNumberless(tag *ast.TagNode) error {
	res := tag.Resolve()
	if res.Verdict != ast.TagResolved || res.Empty || res.Tag != token.FloatTag {
		return nil
	}
	if base, ok := token.FloatBase(res.Text, res.Schema); !ok || (base != token.InfinityType && base != token.NanType) {
		return nil
	}

	scalar := tag.Value
	if anchor, ok := scalar.(*ast.AnchorNode); ok {
		scalar = anchor.Value
	}

	return yamlerrors.NewNotJSON("JSON has no number for "+res.Text, scalar.GetToken())
}

// taggedScalar returns the plain scalar under a tag,
// when tk is that scalar or an anchor group around it, and nil otherwise.
//
// For a tag on a mapping, tk is the mapping's group.
// A tag on a key is inside the key's group.
// So a collection's tag never receives a key here.
func taggedScalar(tk *group.TapeToken) *group.TapeToken {
	if tk.Group == nil {
		if !resolvedByAnySchema(tk.Type()) {
			return nil
		}

		return tk
	}

	return anchoredScalar(tk)
}

func (p *Parser) clearTagDirectives() {
	p.tagHandles = nil
}

// namedTagHandle returns the handle a tag shorthand uses, and whether a TAG directive must declare that handle.
//
// The primary "!" and secondary "!!" handles are always available, and a verbatim "!<...>" tag uses none.
// Only a named handle such as "!name!" must be declared.
func namedTagHandle(value string) (string, bool) {
	if !strings.HasPrefix(value, "!") || strings.HasPrefix(value, "!<") {
		return "", false
	}

	name, _, found := strings.Cut(value[1:], "!")
	if !found || name == "" {
		return "", false
	}

	return "!" + name + "!", true
}

// resolveTag expands a tag shorthand to its URI.
//
// "!!int" is the secondary handle and a suffix,
// and expands to tag:yaml.org,2002:int unless a "%TAG !!" directive gives that handle another prefix.
// "!<...>" contains the URI already.
// "!thing" is the primary handle, whose prefix is "!" unless a "%TAG !" directive changes it,
// so a local tag expands to itself.
// "!name!suffix" needs its handle declared, which parseTag has already checked.
func (p *Parser) resolveTag(text string) string {
	if suffix, ok := strings.CutPrefix(text, "!<"); ok {
		return strings.TrimSuffix(suffix, ">")
	}
	if suffix, ok := strings.CutPrefix(text, "!!"); ok {
		return p.tagPrefix("!!", token.YAMLTagPrefix) + suffix
	}
	if handle, ok := namedTagHandle(text); ok {
		return p.tagPrefix(handle, "!") + strings.TrimPrefix(text, handle)
	}
	if suffix, ok := strings.CutPrefix(text, "!"); ok {
		return p.tagPrefix("!", "!") + suffix
	}

	return text
}

// drawnAt returns the token that places an error's caret: at when an alias set it, and the node's own token otherwise.
func drawnAt(at *token.Token, node ast.Node) *token.Token {
	if at != nil {
		return at
	}

	return node.GetToken()
}

// tagPrefix returns the prefix declared for handle, or fallback when no directive declares it.
func (p *Parser) tagPrefix(handle, fallback string) string {
	if prefix, declared := p.tagHandles[handle]; declared {
		return prefix
	}

	return fallback
}

// parseTagValue reads the value of a tag.
//
// A collection tag reads the collection, and a scalar tag the scalar after it.
// A tag that the core schema does not resolve keeps its scalar as written text.
//
// Every branch must leave the cursor in the right place.
// A branch that reads tk moves past it, and a branch that builds the empty node does not.
// So the calls to parseScalarValue, parseAnchor, parseLiteral and newStringNode go through ctx.passed,
// which moves past tk.
// newTagDefaultScalarValueNode does not, because tk belongs to the next node.
//
// parseToken, parseMap, parseSequence and the two flow readers move the cursor themselves.
// A branch that wrongly leaves tk unread makes the document fail in parseDocumentBody,
// with the error "a document holds one root node, and this stands past it" at a position away from the tag.
func (p *Parser) parseTagValue(ctx context, uri string, tagRawTk *token.Token, tk *group.TapeToken) (ast.Node, error) {
	if tk == nil {
		return p.handNull(ctx, ctx.createImplicitNullToken(group.NewSynthetic(tagRawTk)))
	}
	scalar := taggedScalar(tk)
	if scalar != nil {
		// The tag types the scalar, so resolveTimestamp must leave it as written text.
		defer p.descent.enterTagged(scalar.RawToken())()
	}

	// Match on the URI, not the shorthand:
	// when a "%TAG" line gives "!!" another prefix, "!!seq" is a local tag, and accepts any node.
	tag, _ := token.ReservedTagOf(uri)
	switch tag {
	case token.MappingTag, token.SetTag:
		if p.collectionTagEndsItsEntry(tk, tagRawTk) {
			return newTagDefaultScalarValueNode(ctx, uri, tagRawTk)
		}
		if !isMapToken(tk) {
			return p.parseTaggedOtherKind(ctx, uri, tagRawTk, tk)
		}
		if tk.Type() == token.MappingStartType {
			return p.parseFlowMap(ctx.withFlow(true))
		}
		return p.parseMap(ctx)
	case token.IntegerTag, token.FloatTag, token.StringTag, token.BinaryTag, token.TimestampTag, token.BooleanTag, token.NullTag:
		return p.parseScalarTagValue(ctx, uri, tagRawTk, tk)
	case token.SequenceTag, token.OrderedMapTag:
		if p.collectionTagEndsItsEntry(tk, tagRawTk) {
			return newTagDefaultScalarValueNode(ctx, uri, tagRawTk)
		}
		if tag == token.OrderedMapTag {
			// An ordered map's keys must be unique across its entries, and each entry is a mapping of its own.
			// ExpectOrderedMap marks the sequence under the tag,
			// so that the ledger records every entry's key in one set.
			// A mapping that opens first clears the mark, and so does the end of the tagged node.
			p.keys.ExpectOrderedMap()
			defer p.keys.TakeOrderedMap()
		}
		if tk.Type() == token.SequenceStartType {
			return p.parseFlowSequence(ctx.withFlowSequence())
		}
		if tk.Type() != token.SequenceEntryType {
			return p.parseTaggedOtherKind(ctx, uri, tagRawTk, tk)
		}
		return p.parseSequence(ctx)
	default:
		// nothing to do
	}

	return p.parseUnresolvedTagValue(ctx, uri, tagRawTk, tk, scalar)
}

// collectionTagEndsItsEntry reports whether the value of a collection tag that ends its line is the empty node,
// because tk starts the next entry of the enclosing collection.
//
// Such a tag takes the collection below only if that collection could be the value with no tag:
// it is indented past the key or the '-', or is a block sequence at the key's own column.
// Without this test, "a: !!map" over "b: 1", both at column 1, gives {a: {b: 1}}, and "- !!seq" over "- b" gives [[b]].
func (p *Parser) collectionTagEndsItsEntry(tk *group.TapeToken, tagRawTk *token.Token) bool {
	return p.descent.opensNextEntry(tk, int(tagRawTk.Position.Line))
}

// parseScalarTagValue reads the value of a scalar tag, such as "!!int" or "!!str".
//
// The value is a block scalar on the line below, the empty node when nothing follows,
// an anchor on the empty node, or a scalar.
// parseScalarTagValue reads a collection under a scalar tag as written,
// and the collection keeps the tag, as parseTaggedOtherKind describes.
func (p *Parser) parseScalarTagValue(ctx context, uri string, tagRawTk *token.Token, tk *group.TapeToken) (ast.Node, error) {
	if tk.GroupType() == group.TokenGroupLiteral || tk.GroupType() == group.TokenGroupFolded {
		// A block scalar written on the line below the tag.
		// The grouping joins a tag only to a scalar on its own line,
		// so "!!null" over ">" arrives as a tag then a folded group.
		// ctx.passed moves the cursor past the folded group, as parseTokenNode does.
		return ctx.passed(p.parseLiteral(ctx.withGroup(p, tk.Group)))
	}
	if endsValue(tk) || (startsEntry(tk) && !p.tagStandsOver(tk, tagRawTk)) {
		// tk is not the tag's value: it closes the enclosing collection or starts its next entry.
		// The value is the empty node.
		return newTagDefaultScalarValueNode(ctx, uri, tagRawTk)
	}
	if group, ends := p.anchorNamesNothing(ctx, tk); ends {
		return ctx.passed(p.parseAnchor(ctx.withGroup(p, group), group))
	}
	if opensCollection(tk) || isMapToken(tk) {
		// Read a collection under a scalar tag.
		// The code above has already made the first checks of parseTaggedOtherKind.
		return p.parseToken(ctx, tk)
	}
	if tk.Type() == token.TagType {
		// No entry starts between the two tags, so the second one tags the same node.
		// Reject it here: for "!!str !a [b]", or "!!int !a" over "? x", parseScalarValue returns a misleading error,
		// "a scalar tag stands on a node that is not a scalar".
		return nil, yamlerrors.NewSyntax("a node takes at most one tag", tk.RawToken())
	}

	return ctx.passed(p.parseScalarValue(ctx, tk))
}

// parseUnresolvedTagValue reads the value of a tag that the core schema does not resolve.
//
// Such a tag is the non-specific "!", a local tag, or a "!!" tag when a "%TAG" line gives "!!" another prefix.
// scalar is the result of [taggedScalar] for tk.
func (p *Parser) parseUnresolvedTagValue(
	ctx context, uri string, tagRawTk *token.Token, tk, scalar *group.TapeToken,
) (ast.Node, error) {
	if endsValue(tk) {
		// When punctuation that closes the enclosing collection follows the tag,
		// its value is the empty node: "[!]", "{a: !}".
		// The resolved tags do the same, and newTagDefaultScalarValueNode builds the node for each tag.
		return newTagDefaultScalarValueNode(ctx, uri, tagRawTk)
	}
	if p.descent.opensNextEntry(tk, int(tagRawTk.Position.Line)) {
		// When the next entry of the enclosing collection follows the tag, its value is the empty node.
		// parseTagValue and parseScalarTagValue make the same test for the resolved tags.
		// Without the test, "a: !foo" over "b: 1" parses the next entry as the tag's value.
		return newTagDefaultScalarValueNode(ctx, uri, tagRawTk)
	}
	if tk.Group == nil && resolvedBySchema(tk) {
		// A tag the core schema does not resolve leaves its scalar as text: "!thing 12" is the string "12".
		// The parser applies this rule and not the scanner, because only the parser holds the "%TAG" lines:
		// under "%TAG !! !local-", "!!int" expands to !local-int and resolves to nothing.
		return ctx.passed(newStringNode(ctx, tk))
	}
	if tk.Group != nil && scalar != nil && resolvedBySchema(scalar) {
		// The same rule, with an anchor between the tag and the scalar:
		// "!foo &a1 true" is the string "true", as "!foo true" and "&a1 !foo true" are.
		// Retype the token before building the node, as retypeAhead does when a directive changes the schema.
		scalar.RawToken().Type = token.StringType
	}

	return p.parseToken(ctx, tk)
}

// parseTaggedOtherKind reads a node whose tag is for another kind, such as "!!seq 5" or "!!map [1, 2]".
//
// The YAML 1.2 grammar allows any tag on any node.
// The parser builds the node as written and keeps the tag on it, so the document renders as written.
//
// [ast.TagNode.Resolve] reports the mismatch, and the load rejects it even under [WithLaxTags],
// because a scalar's text cannot replace a collection.
func (p *Parser) parseTaggedOtherKind(ctx context, uri string, tagRawTk *token.Token, tk *group.TapeToken) (ast.Node, error) {
	if endsValue(tk) || (startsEntry(tk) && !p.tagStandsOver(tk, tagRawTk)) {
		// The value is the empty node.
		// This is not a mismatch: the document leaves the value out.
		return newTagDefaultScalarValueNode(ctx, uri, tagRawTk)
	}
	if group, ends := p.anchorNamesNothing(ctx, tk); ends {
		anchor, err := p.parseAnchor(ctx.withGroup(p, group), group)
		if err != nil {
			return nil, err
		}
		ctx.goNext()

		return anchor, nil
	}

	return p.parseToken(ctx, tk)
}

// tagStandsOver reports whether tk starts the value of the tag, and not the next entry of the enclosing collection.
//
// A mapping entry may start on the tag's own line: "!!str &a [1]: v" is one entry, and the tag applies to its key.
// The grouping makes that key a map key group.
//
// A block sequence may not begin on that line.
// Section 8.2.1 does not allow a "-" on the same line as the node's properties,
// so "!!int - 8" is not a valid document, and the "-" belongs to neither the tag nor the enclosing collection.
// For a "-" on a later line, opensNextEntry gives the result.
func (p *Parser) tagStandsOver(tk *group.TapeToken, tag *token.Token) bool {
	if tk.Type() == token.SequenceEntryType && tk.Line() == int(tag.Position.Line) {
		return false
	}

	return !p.descent.opensNextEntry(tk, int(tag.Position.Line))
}
