// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package group

import (
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/token"
)

// propState records which properties the grouper has read in front of a node: an anchor, a tag, or both.
//
// YAML allows an anchor, a tag, or both before a node, and an alias in place of one.
// The states and the tokens that move between them are:
//
//	none ──'&'──▶ sawAnchor ──name──▶ haveAnchor ──scalar────────▶ anchor
//	                                       │
//	                                       └──tag──▶ anchorAndTag ──scalar──▶ anchor of a tagged scalar
//	none ──'!'──▶ sawTag ──scalar──▶ tagged scalar
//	none ──'*'──▶ sawAlias ──name──▶ alias
//
// On any other token the state passes on the properties it holds, ungrouped, and reads the token again from none.
// The anchor then names the empty node.
type propState uint8

const (
	// propNone: no property read.
	// The next token is a node, or opens one.
	propNone propState = iota
	// propSawAnchor: a '&' read, without its name.
	propSawAnchor
	// propHaveAnchor: an anchor and its name read, without the node it names.
	propHaveAnchor
	// propSawAlias: a '*' read, without its name.
	propSawAlias
	// propSawTag: a tag read, without the node it tags.
	propSawTag
	// propAnchorAndTag: a named anchor then a tag read, without the scalar both apply to.
	propAnchorAndTag
	// propTagSawAnchor: a tag then a '&' read, without the anchor's name.
	// The tag waits, because it applies to the node the anchor names.
	propTagSawAnchor
	// propTagHaveAnchor: a tag then a named anchor read, without the scalar both apply to.
	propTagHaveAnchor
)

func (s propState) String() string {
	switch s {
	case propNone:
		return "none"
	case propSawAnchor:
		return "saw anchor"
	case propHaveAnchor:
		return "have anchor"
	case propSawAlias:
		return "saw alias"
	case propSawTag:
		return "saw tag"
	case propAnchorAndTag:
		return "anchor and tag"
	case propTagSawAnchor:
		return "tag, saw anchor"
	case propTagHaveAnchor:
		return "tag, have anchor"
	default:
		return "?"
	}
}

// stageProperties reads the anchors, aliases and tags written before a node.
//
// A state that cannot use the token passes on what it holds and returns to propNone.
// The loop then reads the token again from there.
func stageProperties(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	for {
		next, again := g.property(at, tk, out)
		out = next
		if !again {
			return out
		}
	}
}

// joins reports whether the property prop can apply to next.
//
// In block context a property applies only to a node on its own line: "&a" over "k: v" anchors the mapping, not k.
// Inside a flow collection, s-separate allows a line break between a node's properties and its content,
// so "{&a" over " k: v}" anchors k.
//
// A pair in a flow sequence still needs its key on one line.
// Once the anchor is part of the key, validateMapKey rejects "[&a" over " k: v]",
// and the key window rejects "[&a" over " [k]: v]".
func (g *Grouper) joins(prop, next *TapeToken) bool {
	return prop.Line() == next.Line() || g.propFlowDepth > 0
}

// property runs one step of the state machine on tk, and returns true when tk must be read again.
func (g *Grouper) property(at int, tk *TapeToken, out []*TapeToken) ([]*TapeToken, bool) {
	switch g.prop {
	case propNone:
		// An anchor, an alias or a tag begins the properties.
		// Each case records whether the token fed just before it was an explicit key's "?".
		switch tk.Type() {
		case token.AnchorType:
			g.anchor, g.prop = tk, propSawAnchor
			g.propAfterKey = g.fedBefore == token.MappingKeyType
		case token.AliasType:
			g.alias, g.prop = tk, propSawAlias
			g.propAfterKey = g.fedBefore == token.MappingKeyType
		case token.TagType:
			g.tag, g.prop = tk, propSawTag
			g.propAfterKey = g.fedBefore == token.MappingKeyType
		default:
			out = g.pass(at, tk, out)
		}

		return out, false

	case propSawAnchor:
		// The token after '&' is the name, whatever its type.
		g.name, g.anchor, g.prop = g.group2(TokenGroupAnchorName, g.anchor, tk), nil, propHaveAnchor

		return out, false

	case propSawAlias:
		// The token after '*' is the name, whatever its type.
		grouped := g.group2(TokenGroupAlias, g.alias, tk)
		g.alias, g.prop = nil, propNone

		return g.pass(at, grouped, out), false

	case propSawTag:
		return g.tagOrLetGo(at, tk, out)

	case propHaveAnchor:
		return g.anchorNames(at, tk, out)

	case propAnchorAndTag:
		return g.anchorNamesTagged(at, tk, out)

	case propTagSawAnchor:
		g.name, g.anchor, g.prop = g.group2(TokenGroupAnchorName, g.anchor, tk), nil, propTagHaveAnchor

		return out, false

	case propTagHaveAnchor:
		return g.taggedAnchorNames(at, tk, out)

	default:
		return g.pass(at, tk, out), false
	}
}

// Error messages for an explicit key's "?" written on the line of a node's properties.
// Section 8.2.2 puts the properties of a block mapping on a line of their own,
// as 8.2.1 does for a sequence entry's "-".
const (
	explicitKeyAfterTag    = "a block mapping cannot start on the line of its tag"
	explicitKeyAfterAnchor = "a block mapping cannot start on the line of its anchor"
)

// tagOrLetGo joins a tag with the node it tags.
// It passes the tag on alone when no scalar follows that it can join:
// when the tag is alone on its line, or stands before a flow indicator.
func (g *Grouper) tagOrLetGo(at int, tk *TapeToken, out []*TapeToken) ([]*TapeToken, bool) {
	if tk.Type() == token.SequenceEntryType && g.tag.Line() == tk.Line() {
		// Section 8.2.1 does not allow a block sequence to start on the line of its node's properties.
		// anchorNames makes the same check for an anchor.
		// The parser catches only the tags the core schema resolves, so the check is made here:
		// without it, "!foo - 1" reads as [1].
		g.fail(yamlerrors.NewSyntax("a block sequence cannot start on the line of its tag", tk.RawToken()))

		return out, false
	}
	if tk.Type() == token.MappingKeyType && g.tag.Line() == tk.Line() {
		// The same rule applies to a block mapping opened by an explicit key:
		// its properties need a line of their own, as in "!!map" over "? a".
		// Without this check, "!!null ?" reads as a tagged mapping, and "k: !!map ? a" as {k: {a: null}}.
		g.fail(yamlerrors.NewSyntax(explicitKeyAfterTag, tk.RawToken()))

		return out, false
	}
	if tk.Type() == token.AnchorType && g.joins(g.tag, tk) {
		// In "!!str &a1 foo" the tag applies to foo, so it waits while the anchor is read.
		// Outside a flow collection, a tag alone on its line does not join the next line.
		g.anchor, g.prop = tk, propTagSawAnchor

		return out, false
	}

	grouped, ok := g.taggedScalar(g.tag, tk, g.propAfterKey)
	if !ok {
		return out, false
	}
	if grouped != nil {
		g.tag, g.prop = nil, propNone

		return g.pass(at, grouped, out), false
	}

	out = g.pass(at, g.tag, out)
	g.tag, g.prop = nil, propNone

	return out, true
}

// anchorNames joins an anchor with the node it names.
// It joins a scalar on the anchor's line, and waits for the scalar when a tag comes first.
// On any other token the anchor names the empty node.
func (g *Grouper) anchorNames(at int, tk *TapeToken, out []*TapeToken) ([]*TapeToken, bool) {
	sameLine := g.name.Line() == tk.Line()

	switch {
	case sameLine && tk.Type() == token.SequenceEntryType:
		g.fail(yamlerrors.NewSyntax("a block sequence cannot start on the line of its anchor", tk.RawToken()))

		return out, false

	case sameLine && tk.Type() == token.MappingKeyType:
		// As for a tag, "&m" over "? a" anchors the mapping, and "&m ? a" is invalid.
		g.fail(yamlerrors.NewSyntax(explicitKeyAfterAnchor, tk.RawToken()))

		return out, false

	case g.joins(g.name, tk) && tk.Type() == token.TagType:
		g.tag, g.prop = tk, propAnchorAndTag

		return out, false

	case g.joins(g.name, tk) && (isScalarType(tk) || tk.Type() == token.MergeKeyType):
		// A "<<" is a scalar with a type of its own, so that a reader can recognize the merge key.
		// "&a <<: *b" anchors it, as "!!merge <<" tags it.
		// Without this case, the anchor names the empty node and the "<<" is left alone.
		grouped := g.group2(TokenGroupAnchor, g.name, tk)
		g.name, g.prop = nil, propNone

		return g.pass(at, grouped, out), false

	default:
		// The anchor names the empty node, and tk is read again from propNone.
		out = g.pass(at, g.name, out)
		g.name, g.prop = nil, propNone

		return out, true
	}
}

// anchorNamesTagged joins an anchor and a tag with the scalar that follows them.
func (g *Grouper) anchorNamesTagged(at int, tk *TapeToken, out []*TapeToken) ([]*TapeToken, bool) {
	if tk.Type() == token.MappingKeyType && g.tag.Line() == tk.Line() {
		g.fail(yamlerrors.NewSyntax(explicitKeyAfterTag, tk.RawToken()))

		return out, false
	}

	grouped, ok := g.taggedScalar(g.tag, tk, g.propAfterKey)
	if !ok {
		return out, false
	}

	if grouped != nil {
		joined := g.group2(TokenGroupAnchor, g.name, grouped)
		g.name, g.tag, g.prop = nil, nil, propNone

		return g.pass(at, joined, out), false
	}

	// The tag joins no scalar, so neither does the anchor.
	// Both are passed on alone, and tk is read again.
	out = g.pass(at, g.name, out)
	out = g.pass(at, g.tag, out)
	g.name, g.tag, g.prop = nil, nil, propNone

	return out, true
}

// taggedAnchorNames joins a tag and the anchor after it with the scalar that follows them.
// The anchor names the scalar, and the tag applies to the two together.
func (g *Grouper) taggedAnchorNames(at int, tk *TapeToken, out []*TapeToken) ([]*TapeToken, bool) {
	if g.name.Line() == tk.Line() && tk.Type() == token.SequenceEntryType {
		// As without a tag, the anchor names the node on its own line,
		// and a '-' opens a sequence entry, which cannot start there.
		g.fail(yamlerrors.NewSyntax("a block sequence cannot start on the line of its anchor", tk.RawToken()))

		return out, false
	}
	if g.name.Line() == tk.Line() && tk.Type() == token.MappingKeyType {
		g.fail(yamlerrors.NewSyntax(explicitKeyAfterAnchor, tk.RawToken()))

		return out, false
	}

	if g.joins(g.name, tk) && tk.Type() == token.MergeKeyType &&
		token.ReservedTagKeyword(g.tag.RawToken().Value) != token.MergeTag {
		// As in taggedScalar, "<<" is a plain string under any tag but "!!merge".
		tk.RawToken().Type = token.StringType
	}
	if g.joins(g.name, tk) && (isScalarType(tk) || tk.Type() == token.MergeKeyType) {
		// "!!merge &a <<" anchors the merge key, as "&a !!merge <<" does.
		named := g.group2(TokenGroupAnchor, g.name, tk)
		g.name = nil

		grouped, ok := g.taggedScalar(g.tag, named, g.propAfterKey)
		if !ok {
			g.tag, g.prop = nil, propNone

			return out, false
		}
		if grouped != nil {
			g.tag, g.prop = nil, propNone

			return g.pass(at, grouped, out), false
		}

		out = g.pass(at, g.tag, out)
		g.tag, g.prop = nil, propNone

		return g.pass(at, named, out), false
	}

	// The anchor names the empty node, so the tag joins no scalar either.
	out = g.pass(at, g.tag, out)
	out = g.pass(at, g.name, out)
	g.tag, g.name, g.prop = nil, nil, propNone

	return out, true
}

// flushProperties passes on the properties still held when the stream ends.
//
// Its three errors, for a '&' or a '*' with no name, guard against a scanner bug and are normally unreachable:
// the scanner rejects such a property before the stream can end on it.
func flushProperties(g *Grouper, at int, out []*TapeToken) []*TapeToken {
	switch g.prop {
	case propSawAnchor:
		g.fail(yamlerrors.NewSyntax("an anchor must be followed by a name", g.anchor.RawToken()))
	case propSawAlias:
		g.fail(yamlerrors.NewSyntax("an alias must be followed by a name", g.alias.RawToken()))
	case propHaveAnchor:
		// An anchor with nothing after it names the empty node.
		// The parser supplies that null, so there is nothing to group here.
		out = g.pass(at, g.name, out)
		g.name = nil
	case propSawTag:
		out = g.pass(at, g.tag, out)
		g.tag = nil
	case propAnchorAndTag:
		// The anchor was read first, so it is passed on first.
		out = g.pass(at, g.name, out)
		out = g.pass(at, g.tag, out)
		g.name, g.tag = nil, nil
	case propTagHaveAnchor:
		// The tag was read first, so it is passed on first.
		// In the other order, the descent builds two nodes instead of one.
		out = g.pass(at, g.tag, out)
		out = g.pass(at, g.name, out)
		g.tag, g.name = nil, nil
	case propTagSawAnchor:
		g.fail(yamlerrors.NewSyntax("an anchor must be followed by a name", g.anchor.RawToken()))
	default:
		// nothing to do
	}
	g.prop = propNone

	return out
}
