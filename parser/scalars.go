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

func (p *Parser) parseTokenNode(ctx context, tk *group.TapeToken) (ast.Node, error) {
	switch tk.GroupType() {
	case group.TokenGroupMapKey, group.TokenGroupMapKeyValue:
		return p.parseMap(ctx)
	case group.TokenGroupDirective:
		return ctx.passed(p.parseDirective(ctx.withGroup(p, tk.Group), tk.Group))
	case group.TokenGroupDirectiveName:
		return ctx.passed(p.parseBareDirective(ctx.withGroup(p, tk.Group)))
	case group.TokenGroupAnchor:
		return ctx.passed(p.parseAnchor(ctx.withGroup(p, tk.Group), tk.Group))
	case group.TokenGroupAnchorName:
		anchor, err := p.parseAnchorName(ctx.withGroup(p, tk.Group))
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
	case group.TokenGroupAlias:
		return ctx.passed(p.parseAlias(ctx.withGroup(p, tk.Group)))
	case group.TokenGroupLiteral, group.TokenGroupFolded:
		return ctx.passed(p.parseLiteral(ctx.withGroup(p, tk.Group)))
	case group.TokenGroupScalarTag:
		return ctx.passed(p.parseTag(ctx.withGroup(p, tk.Group)))
	default:
		// nothing to do
	}
	switch tk.Type() {
	case token.CommentType:
		return p.parseComment(ctx)
	case token.TagType:
		return p.parseTag(ctx)
	case token.MappingStartType:
		return p.parseFlowMap(ctx.withFlow(true))
	case token.SequenceStartType:
		return p.parseFlowSequence(ctx.withFlowSequence())
	case token.SequenceEntryType:
		return p.parseSequence(ctx)
	case token.SequenceEndType:
		// parseFlowSequence consumes every ']' that closes a '[', so one found here has no '[' to close.
		return nil, yamlerrors.NewSyntax("found ']' with no '[' to close", tk.RawToken())
	case token.MappingEndType:
		// parseFlowMap consumes every '}' that closes a '{', so one found here has no '{' to close.
		return nil, yamlerrors.NewSyntax("found '}' with no '{' to close", tk.RawToken())
	case token.MappingValueType:
		return nil, yamlerrors.NewSyntax("found a ':' with no mapping key before it", tk.RawToken())
	default:
		// nothing to do
	}
	node, err := p.parseScalarValue(ctx, tk)
	if err != nil {
		return nil, err
	}
	ctx.goNext()

	return p.resolveTimestamp(ctx, tk, node), nil
}

// parseScalarValue builds the scalar node that starts at tk.
//
// It always returns a node or an error, so a caller does not need to check for a nil node.
func (p *Parser) parseScalarValue(ctx context, tk *group.TapeToken) (ast.ScalarNode, error) {
	if tk.Group != nil {
		switch tk.GroupType() {
		case group.TokenGroupAnchor:
			return p.parseAnchor(ctx.withGroup(p, tk.Group), tk.Group)
		case group.TokenGroupAnchorName:
			anchor, err := p.parseAnchorName(ctx.withGroup(p, tk.Group))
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
		case group.TokenGroupAlias:
			return p.parseAlias(ctx.withGroup(p, tk.Group))
		case group.TokenGroupLiteral, group.TokenGroupFolded:
			return p.parseLiteral(ctx.withGroup(p, tk.Group))
		case group.TokenGroupScalarTag:
			return p.parseTag(ctx.withGroup(p, tk.Group))
		default:
			return nil, yamlerrors.NewSyntax(fmt.Sprintf("found %q where a scalar is expected", tk.RawToken().Value), tk.RawToken())
		}
	}
	switch tk.Type() {
	case token.MergeKeyType:
		if !p.mergeKeysInForce() {
			// The merge key, tag:yaml.org,2002:merge, is a YAML 1.1 type, so under 1.2 a bare "<<" is an ordinary key.
			// The scanner types "<<" whatever the version, so the version is checked here.
			// A tagged "!!merge <<" merges through TagNode.IsMergeKey, which reads the tag's URI.
			return newStringNode(ctx, tk)
		}

		return newMergeKeyNode(ctx, tk)
	case token.NullType, token.ImplicitNullType:
		return newNullNode(ctx, tk)
	case token.BoolType:
		return newBoolNode(ctx, tk)
	case token.IntegerType, token.BinaryIntegerType, token.OctetIntegerType, token.HexIntegerType:
		return newIntegerNode(ctx, tk)
	case token.FloatType:
		return newFloatNode(ctx, tk)
	case token.InfinityType, token.NanType:
		// A written tag sets the scalar's type, so jsonNumberless checks a tagged one once the tag resolves.
		if p.opts.jsonCompatible && !p.descent.isTagged(tk.RawToken()) {
			return nil, yamlerrors.NewNotJSON(
				"JSON has no number for "+tk.RawToken().Value, tk.RawToken())
		}
		if tk.Type() == token.InfinityType {
			return newInfinityNode(ctx, tk)
		}

		return newNanNode(ctx, tk)
	case token.StringType, token.SingleQuoteType, token.DoubleQuoteType:
		return newStringNode(ctx, tk)
	case token.TagType:
		// A scalar tag with no value, as in "key: !!str," or "!!str : value".
		return p.parseScalarTag(ctx)
	case token.AliasType:
		// The grouper joins a '*' to its name only when no property comes before it,
		// so a '*' found here follows an anchor or a tag.
		// c-ns-alias-node allows neither, so "&a *b" and "!!bool *TRUE" are errors.
		return nil, yamlerrors.NewSyntax("an alias cannot carry an anchor or a tag", tk.RawToken())
	default:
		// nothing to do
	}
	return nil, yamlerrors.NewSyntax(fmt.Sprintf("found %q where a scalar is expected", tk.RawToken().Value), tk.RawToken())
}

// resolveTimestamp returns node under an implicit "!!timestamp" tag when YAML 1.1 resolves it to a timestamp.
// Otherwise it returns node unchanged.
//
// A timestamp, tag:yaml.org,2002:timestamp, is a 1.1 type.
// The 1.2 core schema resolves no timestamp, so under 1.2 "a: 2001-12-14" is a string.
// As for the merge key, the version comes from the document's "%YAML" line, or from [WithYAMLVersion] without one.
//
// The tag is marked implicit, so a renderer writing the document back leaves it off.
// The decoder and ToJSON read the tag's URI, so a timestamp needs no token type of its own.
//
// Only a plain scalar resolves. A quoted scalar is a string at every version.
// So is the content of a block scalar, which section 10.2.1.2 types tag:yaml.org,2002:str.
// The scanner cuts that content as a plain String token, so the inBlockScalar check tells the two apart.
//
// Only an untagged scalar resolves.
// A written tag types its scalar, even a tag that resolves to nothing,
// so "!a 2001-12-14" is a string with the local tag "!a", and "!!str &x 2001-12-14" a string.
// parseTagValue records the scalar under its tag, and the isTagged check excludes it here.
// A tag on a collection records no scalar, so a timestamp inside a tagged collection still resolves.
//
// token.ParseTimestamp defines the accepted formats.
func (p *Parser) resolveTimestamp(ctx context, tk *group.TapeToken, node ast.ScalarNode) ast.Node {
	if tk.Type() != token.StringType || p.descent.inBlockScalar() || p.descent.isTagged(tk.RawToken()) ||
		p.schemaInForce() != token.Schema11 {
		return node
	}
	text, isString := node.(*ast.StringNode)
	if !isString {
		return node
	}
	if _, isTimestamp := token.ParseTimestamp(text.Value); !isTimestamp {
		return node
	}

	// Build a tag token at the scalar's position, so the node has the same shape as any other tagged node.
	// Do not insert it into the stream, where the descent would read it again.
	at := tk.RawToken()
	marker := token.Tag(string(token.TimestampTag), string(token.TimestampTag), at.Position)

	tag := ast.Tag(marker)
	tag.URI = token.YAMLTagPrefix + strings.TrimPrefix(string(token.TimestampTag), "!!")
	tag.Implicit = true
	tag.Value = node
	tag.SetPathNode(ctx.path)

	// Pass the tag to the walk like a written tag on a scalar.
	// parseToken does not pass a TagNode, so without this a walk receives no value for the entry.
	p.enter(ctx, tag, KindTag)
	p.leave(ctx, tag)

	return tag
}

func (p *Parser) parseLiteral(ctx context) (*ast.LiteralNode, error) {
	node, err := newLiteralNode(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	ctx.goNext() // Skip the "|" or ">" header.

	tk := ctx.currentToken()
	if tk == nil {
		value, err := newStringNode(ctx, group.NewSynthetic(token.New("", "", node.Start.Position)))
		if err != nil {
			return nil, err
		}
		node.Value = value
		return node, nil
	}
	// The content belongs to the literal, so stop the walk from passing it as a separate value.
	loud := p.quiet()
	doneLiteral := p.descent.enterLiteral()
	value, err := p.parseToken(ctx, tk)
	doneLiteral()
	loud()
	if err != nil {
		return nil, err
	}
	str, ok := value.(*ast.StringNode)
	if !ok {
		// A sanity guard between the scanner and the parser, normally unreachable: the scanner cuts a block scalar's
		// content as a string, and the version pass in version.go leaves that token's type alone.
		return nil, yamlerrors.NewSyntax("the content of a block scalar must be a string", value.GetToken())
	}
	node.Value = str
	node.Source = ast.BlockSource(p.src, node.Start, str.GetToken())

	return node, nil
}

// handNull builds the null node for a missing value and passes it to the walk.
//
// The null's token is not in the stream, so the null does not go through parseToken, which passes the other nodes.
func (p *Parser) handNull(ctx context, tk *group.TapeToken) (ast.Node, error) {
	node, err := newNullNode(ctx, tk)
	if err != nil {
		return nil, err
	}
	p.hand(ctx, node)

	return node, nil
}
