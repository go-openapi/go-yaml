// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"fmt"
	"math"
	"slices"
	"strings"

	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/internal/probe"
	"github.com/go-openapi/go-yaml/parser/internal/arena"
	"github.com/go-openapi/go-yaml/token"
)

type TokenGroupType uint8

const (
	TokenGroupNone TokenGroupType = iota
	TokenGroupDirective
	TokenGroupDirectiveName
	TokenGroupDocument
	TokenGroupDocumentBody
	TokenGroupAnchor
	TokenGroupAnchorName
	TokenGroupAlias
	TokenGroupLiteral
	TokenGroupFolded
	TokenGroupScalarTag
	TokenGroupMapKey
	TokenGroupMapKeyValue
)

func (t TokenGroupType) String() string {
	switch t {
	case TokenGroupNone:
		return "none"
	case TokenGroupDirective:
		return "directive"
	case TokenGroupDirectiveName:
		return "directive_name"
	case TokenGroupDocument:
		return "document"
	case TokenGroupDocumentBody:
		return "document_body"
	case TokenGroupAnchor:
		return "anchor"
	case TokenGroupAnchorName:
		return "anchor_name"
	case TokenGroupAlias:
		return "alias"
	case TokenGroupLiteral:
		return "literal"
	case TokenGroupFolded:
		return "folded"
	case TokenGroupScalarTag:
		return "scalar_tag"
	case TokenGroupMapKey:
		return "map_key"
	case TokenGroupMapKeyValue:
		return "map_key_value"
	default:
		return "none"
	}
}

/*
type groupTokenRenderContext struct {
	num int
}
*/

// TokenGroup joins consecutive tokens that the parser reads as one.
//
// Nearly every group holds exactly two members: a key and its ':', a key group and its value, an anchor and its node.
// The group stores those two in a and b.
// Longer groups, such as an explicit key, a directive, or a flow collection used as a key, use a slice:
// 446 of the 256,848 groups the corpus builds, or 0.17%.
// Storing the pair inline saves the pointers a slice would need.
type TokenGroup struct {
	a, b *TapeToken
	// more holds the members when there are more than two, and a and b are then unused.
	// It is a pointer to a slice, and not a slice, to keep the group at 32 bytes.
	more *[]*TapeToken
	Type TokenGroupType
	n    uint8
}

// NewTokenGroup allocates a group of typ over tks on the heap.
// The parser calls it for the few groups it builds itself.
// The Grouper allocates its own groups from blocks.
func NewTokenGroup(typ TokenGroupType, tks []*TapeToken) *TokenGroup {
	g := new(TokenGroup)
	g.set(typ, tks)

	return g
}

// Len returns the number of members of g.
func (g *TokenGroup) Len() int {
	g.checkLive("TokenGroup.Len")
	if g.more != nil {
		return len(*g.more)
	}

	return int(g.n)
}

// At returns the i'th member.
func (g *TokenGroup) At(i int) *TapeToken {
	g.checkLive("TokenGroup.At")
	if g.more != nil {
		return (*g.more)[i]
	}
	if i == 0 {
		return g.a
	}

	return g.b
}

// Members returns the members as a slice.
// It copies an inline pair into pair, which the caller provides, so it allocates nothing.
func (g *TokenGroup) Members(pair *[2]*TapeToken) []*TapeToken {
	if g.more != nil {
		return *g.more
	}
	pair[0], pair[1] = g.a, g.b

	return pair[:g.n]
}

func (g *TokenGroup) First() *TapeToken {
	if g.Len() == 0 {
		return nil
	}

	return g.At(0)
}

func (g *TokenGroup) Last() *TapeToken {
	n := g.Len()
	if n == 0 {
		return nil
	}

	return g.At(n - 1)
}

func (g *TokenGroup) RawToken() *token.Token {
	if g.Len() == 0 {
		return nil
	}

	return g.At(0).RawToken()
}

/*
func (g *TokenGroup) dump(ctx *groupTokenRenderContext) {
	num := ctx.num
	fmt.Fprint(os.Stdout, colorize(num, "("))
	ctx.num++
	for i := range g.Len() {
		g.At(i).dump(ctx)
	}
	fmt.Fprint(os.Stdout, colorize(num, ")"))
}
*/

func (g *TokenGroup) Line() int {
	if g.Len() == 0 {
		return 0
	}

	return g.At(0).Line()
}

func (g *TokenGroup) Column() int {
	if g.Len() == 0 {
		return 0
	}

	return g.At(0).Column()
}

func (g *TokenGroup) TokenType() token.Type {
	if g.Len() == 0 {
		return 0
	}

	return g.At(0).Type()
}

// set stores the members tks in g, inline when there are at most two.
func (g *TokenGroup) set(typ TokenGroupType, tks []*TapeToken) {
	g.Type = typ
	switch len(tks) {
	case 0:
		g.a, g.b, g.more, g.n = nil, nil, nil, 0
	case 1:
		g.a, g.b, g.more, g.n = tks[0], nil, nil, 1
	case 2:
		g.a, g.b, g.more, g.n = tks[0], tks[1], nil, 2
	default:
		held := tks
		g.a, g.b, g.more, g.n = nil, nil, &held, uint8(min(len(tks), math.MaxUint8))
	}
}

// Grouper turns a flat token stream into grouped tokens.
//
// It allocates each [TapeToken] and [TokenGroup] from blocks.
// A stream of N tokens needs about N wrappers, groups and slices.
// With one allocation each, those are the largest allocation sites of a parse by count.
type Grouper struct {
	// The fields below keep the state of each stage between two tokens,
	// so that a stage can stop at the end of one run of tokens and continue on the next one.
	// A group that straddles the two runs is then grouped as one.
	//
	// Ending is true for the last run, when each stage must pass on the tokens it still holds.
	// Between two runs it is false, and the stages keep them.
	Ending bool

	// Only a stage that runs once may keep its state here.
	// groupMapKeysByValue and groupExplicitKeysIn also run nested:
	// groupExplicitKeyBody calls them on this Grouper to group the body of an explicit key.
	// A nested run must not write over the state of the run around it.
	// It uses a state of its own, or saves and restores the field, as groupExplicitKeysIn does with explicit.

	LineComment *TapeToken // the token whose line a comment may close

	blockHeader *TapeToken     // a "|" or ">", waiting for its content
	blockType   TokenGroupType // which of the two it is

	// prop is the state of the properties read before a node: see propState.
	prop propState

	anchor *TapeToken // a "&", waiting for its name
	name   *TapeToken // an anchor name, waiting to see what it names
	alias  *TapeToken // a "*", waiting for its name

	tag *TapeToken // a tag, waiting to see what it tags

	// fedLast and fedBefore are the types of the last token Feed read and of the one before it.
	// propAfterKey records, when properties begin, whether the token fed before them was an explicit key's "?".
	// taggedScalar reads it for "? !!merge <<".
	// Feed tracks the types because a "?" may bypass stageProperties.
	fedLast, fedBefore token.Type
	propAfterKey       bool

	// propFlowDepth counts the flow collections open around the token Feed reads.
	// Inside one, joins lets a property apply to a node on a later line.
	propFlowDepth int

	// explicit is the state of stageExplicitKeys while it reads the body of a '?' key.
	// keys holds the tokens stageMapKeysByValue keeps until it sees whether a ':' follows.
	explicit explicitKey
	keys     keyWindow

	keyed *TapeToken // a map key, waiting to see whether its value follows

	// directive is the state of stageDirectives while it reads a '%' line.
	directive directiveState

	// HeldHigh is the largest number of tokens the key window has held at once.
	// The tape must keep that many tokens ahead of the descent.
	HeldHigh int

	// leaves allocates the tokens the Grouper creates: the key that keyBefore copies, and the token that holds a group.
	// groups allocates the groups.
	// Release reclaims both once nothing reads the tokens they refer to.
	leaves arena.Run[TapeToken]
	groups arena.Run[TokenGroup]
	// grouped is the buffer out returns when nested is 0, reused from one run to the next.
	grouped []*TapeToken
	// nested is the depth of nested grouping, and is 0 outside an explicit key's body.
	nested int
	// Err is the first error a stage reported.
	// A stage that fails stops passing tokens on, so the later stages read a stream that ends early.
	// Check Err before using their output.
	Err error
	// LineComments maps a token to the comment written at the end of its line.
	// It stays nil when the parse drops comments.
	LineComments map[*TapeToken]*token.Token
	// block is the number of cells in one allocation.
	block int
	// sweptAt is the tape's released count at the last call to Release.
	sweptAt int
}

// NewGrouper returns a Grouper for a stream of n tokens.
//
// Grouping turns about one token in four into a group,
// so the block size is n/4, clamped between arena.MinGroupBlock and arena.MaxGroupBlock.
// A long document then allocates several blocks instead of one huge block,
// and a short document does not allocate a block it uses a tenth of.
func NewGrouper(n int) Grouper {
	block := min(max(n/4, arena.MinGroupBlock), arena.MaxGroupBlock)

	return Grouper{
		block:  block,
		leaves: arena.Run[TapeToken]{Size: block},
		groups: arena.Run[TokenGroup]{Size: block},
	}
}

// Reset empties the Grouper for another stream, and keeps its cells, its output buffer and its LineComments map.
//
// Every token and group the Grouper returned before Reset is invalid afterwards.
func (g *Grouper) Reset() {
	g.leaves.ResetWithPoison(poisonLeaves)
	g.groups.ResetWithPoison(poisonGroups)
	clear(g.grouped[:cap(g.grouped)])
	clear(g.LineComments)
	clear(g.keys.held[:cap(g.keys.held)])
	*g = Grouper{
		block:        g.block,
		leaves:       g.leaves,
		groups:       g.groups,
		grouped:      g.grouped[:0],
		LineComments: g.LineComments,
		keys: keyWindow{
			held:    g.keys.held[:0],
			openers: g.keys.openers[:0], seq: g.keys.seq[:0], canKey: g.keys.canKey[:0], exempt: g.keys.exempt[:0],
		},
	}
}

// Release reclaims every cell that nothing reads any more.
// dead reports whether the parse has finished with the token at index seq.
//
// Only a walk may call it.
// A parse that builds a tree keeps every node, and a key node built through keyBefore points into a leaf.
func (g *Grouper) Release(released int, dead func(seq int) bool) {
	if released == g.sweptAt {
		// The tape has released nothing since the last sweep, so no cell here can have died either.
		// This saves a useless sweep on every node of a document that the grouping holds whole,
		// such as a JSON document, which is one flow collection.
		return
	}
	g.sweptAt = released

	// poisonLeaves and poisonGroups exist in both builds.
	// probe.go, built with !yamlprobe, defines them empty, so a normal build calls a func with no body once per chunk.
	// probe_on.go stamps each released cell, and checkLive reads that stamp.
	g.leaves.Release(dead, poisonLeaves)
	g.groups.Release(dead, poisonGroups)
}

// setLineComment records comment as the one that ends the line of tk.
func (g *Grouper) setLineComment(tk *TapeToken, comment *token.Token) {
	if probe.Enabled {
		probe.Count("comment.staged", 1)
		if _, already := g.LineComments[tk]; already {
			// The second write for a token drops the first, so the count of calls is not the count of comments held.
			probe.Count("comment.staged.overwrote", 1)
		}
	}
	if g.LineComments == nil {
		g.LineComments = make(map[*TapeToken]*token.Token)
	}
	g.LineComments[tk] = comment
}

// fail records err, unless an earlier error is recorded.
// The first error describes the fault.
// After it the later stages read a stream that ends early, and their errors only describe that.
func (g *Grouper) fail(err error) {
	if g.Err == nil {
		g.Err = err
	}
}

// out returns an empty output buffer with room for n tokens.
//
// A nested run, over an explicit key's body, gets a new buffer on each call,
// because each of its passes reads the output of the pass before it.
func (g *Grouper) out(n int) []*TapeToken {
	if g.nested > 0 {
		return make([]*TapeToken, 0, n)
	}

	if cap(g.grouped) < n {
		g.grouped = make([]*TapeToken, 0, n)
	}

	return g.grouped[:0]
}

// token allocates a cell for the token at index seq of the stream.
func (g *Grouper) token(seq int) *TapeToken {
	tk := g.leaves.Take(seq)
	reviveLeaf(tk)

	return tk
}

// newGroup1 and newGroup2 allocate a group over one and two tokens, without building a slice.
func (g *Grouper) newGroup1(typ TokenGroupType, a *TapeToken) *TokenGroup {
	grp := g.nextGroup(a.Seq())
	grp.Type, grp.a, grp.b, grp.more, grp.n = typ, a, nil, nil, 1

	return grp
}

func (g *Grouper) newGroup2(typ TokenGroupType, a, b *TapeToken) *TokenGroup {
	grp := g.nextGroup(a.Seq())
	grp.Type, grp.a, grp.b, grp.more, grp.n = typ, a, b, nil, 2

	return grp
}

// nextGroup allocates a cell for a group that begins at index seq of the stream.
func (g *Grouper) nextGroup(seq int) *TokenGroup {
	grp := g.groups.Take(seq)
	reviveGroup(grp)

	return grp
}

// newGroup allocates a group of typ over tks.
func (g *Grouper) newGroup(typ TokenGroupType, tks []*TapeToken) *TokenGroup {
	grp := g.nextGroup(firstSeq(tks))
	grp.set(typ, tks)

	return grp
}

// firstSeq returns the index in the stream of the first token of tks.
//
// A cell is keyed on the beginning of its construct, not on its end.
// parseMapEntry reads its key's group again once the value below it is parsed,
// and holdRun keeps the chunk where the construct began until then.
// Keyed on the end, a group is released before that read: the probe reports 598 such reads over the corpus.
func firstSeq(tks []*TapeToken) int {
	if len(tks) == 0 {
		return 0
	}

	return tks[0].Seq()
}

func (g *Grouper) group(typ TokenGroupType, tks []*TapeToken) *TapeToken {
	tk := g.token(firstSeq(tks))
	tk.Group = g.newGroup(typ, tks)

	return tk
}

// group1 and group2 return a token holding a group over one and two tokens, which covers most groups.
// The group stores its members inline, so neither builds a slice.
func (g *Grouper) group1(typ TokenGroupType, a *TapeToken) *TapeToken {
	tk := g.token(a.Seq())
	tk.Group = g.newGroup1(typ, a)

	return tk
}

func (g *Grouper) group2(typ TokenGroupType, a, b *TapeToken) *TapeToken {
	tk := g.token(a.Seq())
	tk.Group = g.newGroup2(typ, a, b)

	return tk
}

// taggedScalar returns the group joining tag with next, or nil when the tag does not apply to next.
// It returns false when the document is invalid.
//
// A tag applies to a node on a later line only inside a flow collection (see joins).
// It never joins an anchor name: the anchor holds the tag, and anchorNamesTagged joins those.
//
// explicitKey is true when the tag comes right after an explicit key's "?".
// A plain "<<" under "!!merge" is then the merge key, though the scanner typed it a string:
// the scanner types "<<" a merge key only where a ':' follows on its line,
// and a block "? !!merge <<" puts the ':' on the next line.
// Elsewhere, "!!merge" over such a "<<" is an error.
func (g *Grouper) taggedScalar(tag, next *TapeToken, explicitKey bool) (*TapeToken, bool) {
	if !g.joins(tag, next) || next.GroupType() == TokenGroupAnchorName {
		return nil, true
	}

	value := tag.RawToken().Value
	if next.Type() == token.MergeKeyType && token.ReservedTagKeyword(value) != token.MergeTag {
		// Only "!!merge" makes "<<" the merge key.
		// Under any other tag it is a plain string:
		// write "!!str <<" for a key named "<<" where the merge key is in force.
		// The scanner typed it MergeKeyType because a ':' follows it.
		next.RawToken().Type = token.StringType
	}
	if !strings.HasPrefix(value, "!!") {
		// This tag is not a "!!" one, and applies to a scalar.
		// Neither a flow indicator nor a ':' is a scalar:
		// in "! : x" the tag is on the empty key, and the ':' belongs to that key.
		if isFlowType(next) || next.Type() == token.MappingValueType {
			return nil, true
		}

		return g.group2(TokenGroupScalarTag, tag, next), true
	}

	switch token.ReservedTagKeyword(value) {
	case token.IntegerTag, token.FloatTag, token.StringTag,
		token.BinaryTag, token.TimestampTag, token.BooleanTag, token.NullTag:
		if !isScalarType(next) {
			return nil, true
		}

		return g.group2(TokenGroupScalarTag, tag, next), true
	case token.MergeTag:
		if explicitKey {
			typeMergeKey(next)
		}
		if next.Type() != token.MergeKeyType && !anchoredMergeKey(next) {
			g.fail(yamlerrors.NewSyntax("a !!merge tag must stand on '<<'", next.RawToken()))

			return nil, false
		}

		return g.group2(TokenGroupScalarTag, tag, next), true
	default:
		// This is a reserved tag for a collection, or one this library does not read.
		// Before a scalar on its line it tags the scalar, as any tag does:
		// "!!se q: 1" tags the key q, as yaml.v3 and YAML 1.2 read it.
		// Passed on alone, it would apply to the mapping that the key opens.
		//
		// Before any other node it is passed on alone, and the parser reads the node it tags:
		// an alias, as in "!!omap *a", or a block scalar, which cannot be a key.
		//
		// An anchor between the tag and the scalar names the scalar, so the tag applies to it too:
		// "!!seq &a k: 1" tags the key k, as "!!seq k: 1" does.
		// If the tag went to the mapping instead,
		// an entry inserted in front of the key would be written between the tag and the anchor.
		named := next
		if next.GroupType() == TokenGroupAnchor {
			named = next.Group.Last()
		}
		if !isInlineScalar(named) {
			return nil, true
		}

		return g.group2(TokenGroupScalarTag, tag, next), true
	}
}

// directiveState is the state of stageDirectives while it reads a '%' line:
// the '%' itself, the group it forms with its name, and the values that follow on that line.
type directiveState struct {
	head     *TapeToken // a '%', while its name and values are read
	name     *TapeToken // the '%' joined with its name
	values   []*TapeToken
	comments []*TapeToken
	// opened is true from a "---" to the next "...", where a directive is not allowed.
	opened bool
}

// explicitKey is the state of stageExplicitKeys between two tokens:
// the '?', the body read so far, and the depths used to find the end of the body.
type explicitKey struct {
	flowDepth int
	key       *TapeToken // a '?', while the body naming its key is read
	keyColumn int
	// comments holds the comment lines read since the last body token.
	// A comment is not a node, so it does not belong in the key's body.
	// If more of the body follows, the comments go back into it.
	// If the key ends first, they are passed on after the key.
	// See stageExplicitKeys.
	comments  []*TapeToken
	keyInFlow bool
	bodyDepth int
	body      []*TapeToken
}

// opensZeroIndentedSeq reports whether a '-' at the '?'s own column continues the body of an explicit key.
// This holds when the body is a block sequence written at that column, or is still empty and could become one.
//
// After content of any other shape,
// a '-' at the '?'s column belongs to the collection around the entry, not to the key.
//
// The sequence's anchor and tag come before it, on the '?'s line or on a line of their own:
// s-l+block-collection opens with the node's properties.
// A body that holds only properties therefore counts as empty.
// Without this, "?" over " !!seq" over "- a" ends the key at the '-',
// and the parser rejects the sequence with "a line at the column of a mapping must open an entry: a key and its ':'".
func opensZeroIndentedSeq(body []*TapeToken, keyColumn int) bool {
	for len(body) > 0 && isProperty(body[0]) {
		body = body[1:]
	}
	if len(body) == 0 {
		return true
	}

	return body[0].Type() == token.SequenceEntryType && body[0].Column() == keyColumn
}

// endsExplicitKeyBody reports whether tk comes after the body of the explicit key whose '?' is at keyColumn.
// It counts in depth the flow collections opened inside that body.
//
// In block context the body holds every token indented deeper than the '?', and a ':' on the same line does not end it.
// "? []: x" has the mapping {[]: x} for its key and no value, as the test suite records.
//
// A block sequence is the exception.
// Section 8.2.2 defines an explicit key's body as s-l+block-indented(n, block-out), which admits seq-space:
// a block sequence written at its parent's own column.
// So a '-' at the '?'s column opens the key's content, where any other token would end it.
// This applies only while the body is empty or already such a sequence: see opensZeroIndentedSeq.
//
// Without the exception, "?" over "- a" over "- b" over ":" over "- c" ends the body at the first '-'.
// The '?' then names the empty node, and the document reads as two entries keyed null,
// which the decoder rejects as a repeated key.
// The test suite covers it in zero-indented-sequences-in-explicit-mapping-keys.
//
// Inside a flow collection indentation does not count.
// The body ends at its ':', at a ',', or at the bracket closing the collection around it.
func endsExplicitKeyBody(tk *TapeToken, keyColumn int, inFlow bool, body []*TapeToken, depth *int) bool {
	if !inFlow {
		if opensZeroIndentedSeq(body, keyColumn) &&
			tk.Type() == token.SequenceEntryType && tk.Column() == keyColumn {
			return false
		}

		return tk.Column() <= keyColumn
	}

	switch tk.Type() {
	case token.MappingStartType, token.SequenceStartType:
		*depth++
	case token.MappingEndType, token.SequenceEndType:
		if *depth == 0 {
			return true
		}
		*depth--
	case token.MappingValueType, token.CollectEntryType:
		if *depth == 0 {
			return true
		}
	default:
		// nothing to do
	}

	return false
}

// keyWindow holds the tokens that may still become a map key.
// Every token before them has been passed on.
//
// The window usually holds one token, the scalar in front of a ':'.
// It grows while a flow collection is open, because the key of "[a, b]: v" is the whole collection.
type keyWindow struct {
	held []*TapeToken
	// openers holds the index of each flow collection still open,
	// outermost first, counted from the start of the document.
	// seq records which of them are sequences.
	// A pair written directly inside a sequence is an implicit key, and must fit on one line with its ':'.
	// Inside a mapping the same pair may span lines.
	openers []int
	seq     []bool
	// canKey records, for each open collection, whether it can still become a mapping key.
	// The window passes on the tokens of a collection that cannot.
	canKey []bool
	// exempt records which open collections are keys whatever follows them,
	// so the limits on an implicit key do not apply to them.
	//
	// There are two cases.
	// A '?' announces the key, so no lookahead is needed to tell it from a value.
	// An entry of a flow mapping is a key with or without a ':': "{a, b}" holds two keys with null values.
	// The reference parser accepts "{[a," over " b]: v}" and "{[a," over " b]}",
	// and rejects both inside a flow sequence.
	exempt []bool
	// letGo records why the window released a collection that a later ':' may claim as its key.
	// The tokens are gone by then, so keyBefore uses letGo to report the rule that was broken.
	letGo letGoReason
	// base is the number of tokens the window has passed on.
	// The indices in openers count from the start of the document, so a release does not have to update them.
	// Updating them on every token would move 650 million elements for a document of 25,000 nested brackets.
	base int
	// dropped is the number of elements left unused in front of held since it was last copied back to the front.
	dropped int

	// valueNext is true when the next token begins the value of an entry whose key is known,
	// and valueLine is the line of its ':'.
	// A collection opening on that line is the value, and can never be a key.
	valueNext bool
	valueLine int
}

// insideAFlowMapping reports whether a collection opening now is directly inside a flow mapping,
// where every entry is a key.
func (w *keyWindow) insideAFlowMapping() bool {
	return len(w.seq) > 0 && !w.seq[len(w.seq)-1]
}

// open records that the flow collection tk opens, and holds tk.
func (w *keyWindow) open(tk *TapeToken) {
	w.spanALine(tk)

	exempt := w.insideAFlowMapping()
	if last := lastContentIndex(w.held); !exempt && last >= 0 {
		exempt = w.held[last].Type() == token.MappingKeyType
	}

	w.openers = append(w.openers, w.base+len(w.held))
	w.seq = append(w.seq, tk.Type() == token.SequenceStartType)
	w.canKey = append(w.canKey, !w.opensAValue(tk))
	w.exempt = append(w.exempt, exempt)
	w.valueNext = false
	w.held = append(w.held, tk)
}

// letGoReason is the reason why the key window released a flow collection.
type letGoReason uint8

const (
	// heldOn: no collection has been released under a rule that a later ':' could break.
	heldOn letGoReason = iota
	// spanningLines: the collection spans several lines, and an implicit key must fit on one.
	spanningLines
	// pastTheBound: the collection ran past implicitKeyLimit.
	pastTheBound
)

// implicitKeyLimit is the largest distance, in characters, from the start of a key to its ':'.
//
// Section 7.4.2 sets it: "the ':' indicator must appear at most 1024 Unicode characters beyond the start of the key".
// A parser then needs no more lookahead than that to tell a key from a value.
// Column counts characters and an implicit key fits on one line, so the distance is a difference of two columns.
//
// The limit applies to collections only.
// A scalar of any length is one token, so the window holds one pointer for it and needs no limit.
// Applying it to scalars would reject documents that cost nothing to read.
const implicitKeyLimit = 1024

// spanALine marks each open collection that can no longer be an implicit key once tk is read:
// one that started on an earlier line, or more than implicitKeyLimit characters before tk.
//
// Section 7.4.2 restricts an implicit key to a single line.
// keyBefore also rejects a key that spans lines, but only at the ':':
// marking it here lets the window release the tokens much earlier.
// A '?' announces the key, so its key is exempt: "? [a," over "  b]" over ": v" is a key, whatever its number of lines.
func (w *keyWindow) spanALine(tk *TapeToken) {
	line, column := tk.Line(), tk.Column()
	for i, at := range w.openers {
		if !w.canKey[i] || w.exempt[i] {
			continue
		}
		open := w.held[at-w.base]
		if open.Line() != line {
			w.canKey[i], w.letGo = false, spanningLines

			continue
		}
		if column-open.Column() > implicitKeyLimit {
			// This is past the lookahead section 7.4.2 allows.
			// The collection is released as a value, and keyBefore rejects a later ':' that claims it.
			w.canKey[i], w.letGo = false, pastTheBound
		}
	}
}

// close records that tk closes the innermost open collection, and holds tk.
func (w *keyWindow) close(tk *TapeToken) {
	w.spanALine(tk)
	if len(w.openers) > 0 {
		w.openers = w.openers[:len(w.openers)-1]
		w.seq = w.seq[:len(w.seq)-1]
		w.canKey = w.canKey[:len(w.canKey)-1]
		w.exempt = w.exempt[:len(w.exempt)-1]
	}
	w.valueNext = false
	w.held = append(w.held, tk)
}

// hold adds to the window a token that may become a key, or part of one.
func (w *keyWindow) hold(tk *TapeToken) {
	w.spanALine(tk)
	if tk.Type() != token.CommentType {
		// A comment may stand between a ':' and its value,
		// as between a key and its ':', so it does not clear valueNext.
		w.valueNext = false
	}
	w.held = append(w.held, tk)
}

// keyed records that the ':' tk has its key, so the value comes next.
func (w *keyWindow) keyed(tk *TapeToken) {
	w.valueNext, w.valueLine, w.letGo = true, tk.Line(), heldOn
}

// opensAValue reports whether tk begins the value of an entry: it follows a ':' that has its key, on the same line.
//
// After a line break, the token may still open a key:
// "k:" over "  [a, b]: v" is a nested block mapping whose key is the sequence,
// and the reference parser reads it that way too.
func (w *keyWindow) opensAValue(tk *TapeToken) bool {
	return w.valueNext && tk.Line() == w.valueLine
}

// keepFrom returns the index of the first token the window must keep, in case a ':' comes next.
// Every token before it can be passed on.
func (w *keyWindow) keepFrom() int {
	// The outermost collection that can still become a key keeps everything from its opener on,
	// because every token inside it would belong to that key.
	// A collection that opened as a value cannot be a key, so the loop skips it and looks at the ones inside it.
	for i, at := range w.openers {
		if w.canKey[i] {
			// An opener preceded by another one is inside a flow collection.
			return withKeyProperties(w.held, at-w.base, i > 0)
		}
	}

	last := lastContentIndex(w.held)
	if last < 0 {
		return len(w.held)
	}
	if closesFlowCollection(w.held[last]) {
		start := flowCollectionStart(w.held[:last+1])
		if start < 0 {
			return last
		}

		return withKeyProperties(w.held, start, len(w.openers) > 0)
	}
	if isProperty(w.held[last]) {
		// If a ':' comes next, the key is the empty node, and every property in front of the ':' belongs to it.
		return withKeyProperties(w.held, last, len(w.openers) > 0)
	}

	return last
}

// compactFloor is the window size up to which shiftOut always copies held to the front of its allocation.
//
// Re-slicing held forward is free, but only a copy reuses the room left in front.
// Copying on every release would move the whole window once per token:
// 1,024 elements a token on a document of nested brackets, where the window holds the lookahead section 7.4.2 allows.
// Above this floor, shiftOut copies only when the unused room is larger than the live window.
// That costs about one element a token.
const compactFloor = 256

// shiftOut removes the first keep tokens from the window, once they are passed on.
//
// It copies a small window to the front of its allocation, which costs nothing when the window empties:
// a block document passes on every token and keeps two.
// It re-slices a large one forward, and copies it back only once the unused room in front is larger than the window.
// See compactFloor.
func (w *keyWindow) shiftOut(keep int) {
	w.base += keep

	if live := len(w.held) - keep; live > compactFloor {
		w.held = w.held[keep:]
		w.dropped += keep
		if w.dropped <= live {
			return
		}
		if probe.Enabled {
			// This counts the elements a copy moves.
			// The early return in releasable and the threshold here keep that count low.
			// It does not depend on the machine, and TestWindowShiftStaysLinear bounds it by the document's length.
			probe.Count("grouper.keyWindow.shifted", int64(live))
		}
		w.held = append(make([]*TapeToken, 0, 2*live), w.held...)
		w.dropped = 0

		return
	}

	if probe.Enabled {
		probe.Count("grouper.keyWindow.shifted", int64(len(w.held)-keep))
	}
	w.held = append(w.held[:0], w.held[keep:]...)
	w.dropped = 0
}

// releasable returns the number of tokens the window can pass on, and 0 when it must keep them all.
func (w *keyWindow) releasable() int {
	keep := w.keepFrom()
	if keep == 0 {
		// An open flow collection may still become a key, so nothing can be passed on.
		// The caller must not copy the window onto itself here:
		// once per token, that makes a document of nothing but "[" quadratic in its length.
		return 0
	}

	return keep
}

// release appends to out the tokens the window no longer needs, and removes them from the window.
func (w *keyWindow) release(out []*TapeToken) []*TapeToken {
	keep := w.releasable()
	if keep == 0 {
		return out
	}
	out = append(out, w.held[:keep]...)
	w.shiftOut(keep)

	return out
}

// lastContentIndex returns the index of the last token of held that is not a comment, or -1.
// A comment may stand between a key and its ':'.
func lastContentIndex(held []*TapeToken) int {
	for i, h := range slices.Backward(held) {
		if h.Type() != token.CommentType {
			return i
		}
	}

	return -1
}

// groupMapKeysByValue joins a key with the ':' that follows it.
//
// It holds the key until the next tokens show whether a ':' follows, because a key already passed on cannot be grouped.
func (g *Grouper) groupMapKeysByValue(in []*TapeToken) []*TapeToken {
	out := g.out(len(in))

	// An outer run keeps its window on the Grouper, so the window survives from one run of tokens to the next.
	// A nested run, which groupExplicitKeyBody starts on the whole body of an explicit key, uses its own window,
	// or it would write over the outer one.
	w := &g.keys
	if g.nested > 0 {
		w = new(keyWindow)
	}

	for _, tk := range in {
		switch tk.Type() {
		case token.MappingStartType, token.SequenceStartType:
			w.open(tk)
		case token.MappingEndType, token.SequenceEndType:
			w.close(tk)
		case token.MappingValueType:
			if !g.keyBefore(w, tk) {
				return out
			}
			w.keyed(tk)
		default:
			w.hold(tk)
		}

		if len(w.held) > g.HeldHigh {
			g.HeldHigh = len(w.held)
		}
		out = w.release(out)
	}

	// The window holds the tokens that a later ':' may need.
	// Between two runs that ':' may still come, so an outer window empties only at the end of the stream.
	// A nested run always ends with its body.
	if !g.Ending && g.nested == 0 {
		return out
	}

	out = append(out, w.held...)
	w.base += len(w.held)
	w.held, w.dropped = w.held[:0], 0

	return out
}

// keyBefore groups the ':' tk with its key, taken from the window, and puts the group back in the window.
// It returns false when the document is invalid.
func (g *Grouper) keyBefore(w *keyWindow, tk *TapeToken) bool {
	inFlow := len(w.openers) > 0
	last := lastContentIndex(w.held)

	if w.hasNoKey(last, tk, inFlow) {
		// The key is absent: ": value", "- :", "{ : }", "{a: 1, : 2}".
		// YAML 1.2 allows it and reads the absent key as the null node, so supply that node.
		w.held = append(w.held, g.group2(TokenGroupMapKey, g.implicitNullKeyToken(tk), tk))

		return true
	}

	key := w.held[last]
	if closesFlowCollection(key) {
		// The key is the whole flow collection that just closed: in "[a, b]: v" it is the sequence, not the ']'.
		start := flowCollectionStart(w.held[:last+1])
		if start < 0 {
			g.fail(w.noKeyError(key, tk))

			return false
		}
		start = withKeyProperties(w.held, start, inFlow)
		if !w.insideAFlowMapping() && w.held[start].Line() != key.Line() {
			// An implicit key must fit on one line, so a collection spanning lines cannot be one.
			// An entry of a flow mapping is always a key, needs no lookahead, and is not limited to one line:
			// the reference parser reads "{[a," over " b]: v}".
			g.fail(yamlerrors.NewSyntax("an implicit key must stand on one line", tk.RawToken()))

			return false
		}
		if inFlow && w.seq[len(w.seq)-1] && key.Line() != tk.Line() {
			// Directly inside a sequence, the ':' must be on that line too.
			// Inside a mapping it may follow on the next line.
			g.fail(yamlerrors.NewSyntax("an implicit key must stand on one line", tk.RawToken()))

			return false
		}

		keyTokens := append(append([]*TapeToken{}, w.held[start:]...), tk)
		w.held = append(w.held[:start], g.group(TokenGroupMapKey, keyTokens))

		return true
	}

	if isProperty(key) {
		// The key is the empty node, and key is the last of its properties.
		// When no scalar follows an anchor and a tag, stageProperties passes them on separately,
		// so take the earlier ones here: "&a !t : 1" and "!t &a : 1" put both on the key, as "&a !t k: 1" does.
		// Otherwise the first property would apply to the mapping at the top of a document,
		// and would be rejected below another entry, as in "a: 1" over "&a !t : 2".
		if start := withKeyProperties(w.held, last, inFlow); start < last {
			keyTokens := append(append([]*TapeToken{}, w.held[start:]...), tk)
			w.held = append(w.held[:start], g.group(TokenGroupMapKey, keyTokens))

			return true
		}
	}

	// The key's token becomes the group, in the same place in the window.
	// Comments written between the key and its ':' then stay after it.
	held := g.token(key.Seq())
	held.raw, held.Group, held.seq = key.raw, key.Group, key.seq
	key.Group = g.newGroup2(TokenGroupMapKey, held, tk)

	return true
}

// noKeyError returns the error for a ':' whose key would be the flow collection that closer ends.
// whyNoKey gives the message.
//
// The error points at closer when the window released nothing, because closer has no opener.
// Otherwise it points at the ':'.
func (w *keyWindow) noKeyError(closer, colon *TapeToken) error {
	at := colon
	if w.letGo == heldOn {
		at = closer
	}

	return yamlerrors.NewSyntax(w.whyNoKey(closer), at.RawToken())
}

// whyNoKey returns the message for a ':' whose key the window no longer holds.
// closer is the ']' or '}' that ends that key.
//
// The window passes a collection on once it cannot be an implicit key,
// so the message names the rule that ruled it out, and not only that the key is missing.
//
// When the window released nothing, no collection opened before closer: "]: 1" holds a ']' with no '['.
func (w *keyWindow) whyNoKey(closer *TapeToken) string {
	switch w.letGo {
	case spanningLines:
		return "an implicit key must stand on one line"
	case pastTheBound:
		return fmt.Sprintf(
			"a non-scalar key written without %q is limited to %d characters -- announce it with %q if it must be longer",
			"?", implicitKeyLimit, "?")
	default:
		if closer.Type() == token.MappingEndType {
			return "found '}' with no '{' to close"
		}

		return "found ']' with no '[' to close"
	}
}

// hasNoKey reports whether the ':' has no key in front of it.
//
// There are three cases.
// No token comes before the ':'.
// The token before it is punctuation that cannot be a key.
// Or, in block context only, the candidate is on an earlier line, and an implicit key must share its line with its ':'.
//
// The last rule does not apply inside a flow collection,
// where lines do not count, nor to an explicit "?" key, which is checked by column.
func (w *keyWindow) hasNoKey(last int, tk *TapeToken, inFlow bool) bool {
	if last < 0 {
		return true
	}

	candidate := w.held[last]
	if precedesAbsentKey(candidate) {
		return true
	}
	if inFlow {
		// Inside a flow collection a ':' may stand on a line of its own, so the token before it is its key.
		return false
	}
	if candidate.Type() != token.MappingKeyType {
		// A candidate other than a "?" is an implicit key and must end on the ':'s own line,
		// even when it is already a group.
		// Without the test on groups, "a:" over ": 2" takes the first entry's key group as the second entry's key,
		// and "k: &a1 x" over ": 1" takes the anchor group.
		// Both then fail with an error that names the line above the empty key.
		return keyEndLine(candidate) != tk.Line()
	}
	if candidate.Group != nil && candidate.Group.Last().Type() == token.MappingValueType {
		// The "?" key already has its ':', and nothing separates that ':' from this one, so this ':' has no key:
		// "? a" over ":" over ": v" is {a: null, null: v}, and "? a" over ": : v" is {a: {null: v}}.
		// Otherwise the key would be wrapped a second time, and its first ':' read as a value.
		return true
	}

	// Section 8.1 puts an explicit key's "?" and its ':' on two lines, so the line rule above does not apply.
	// Section 8.2.2 requires the ':' at the '?'s own column.
	// Without this check, " ? a" over ": b" reads as {a: b}, which every other parser we compare with rejects.
	return tk.Column() != candidate.Column()
}

// groupMapKeyValues joins a map key with the value written on its line.
//
// It holds the key until the next token shows whether that is its value.
// A key whose value is on a later line keeps its own group, and the parser reads the value from the stream:
// "a:\n  b" is a key and a mapping, not a pair.
func (g *Grouper) groupMapKeyValues(in []*TapeToken) []*TapeToken {
	out := g.out(len(in))
	{
		// As in groupMapKeysByValue, an outer run keeps its held key on the Grouper
		// so that it survives the end of a run, and a nested run uses its own.
		held := &g.keyed
		if g.nested > 0 {
			held = new(*TapeToken)
		}

		for _, tk := range in {
			if key := *held; key != nil {
				if pair := g.keyedValue(key, tk); pair != nil {
					out = append(out, pair)
					*held = nil

					continue
				}
				out = append(out, key)
				*held = nil
			}

			if tk.GroupType() == TokenGroupMapKey {
				*held = tk

				continue
			}
			out = append(out, tk)
		}

		if (g.Ending || g.nested > 0) && *held != nil {
			out = append(out, *held)
			*held = nil
		}
	}

	return out
}

// keyedValue returns the group joining key with value, or nil when value is not the key's value.
//
// A value must be on the key's line.
// An anchor name holds a value and is not one, and neither is a tag not yet joined to a scalar.
// Both leave the key on its own.
func (g *Grouper) keyedValue(key, value *TapeToken) *TapeToken {
	if key.Line() != value.Line() || value.GroupType() == TokenGroupAnchorName {
		return nil
	}
	if value.Type() == token.TagType && value.GroupType() != TokenGroupScalarTag {
		return nil
	}
	if !isScalarType(value) && value.Type() != token.TagType {
		return nil
	}

	return g.group2(TokenGroupMapKeyValue, key, value)
}

// typeMergeKey sets the type of a plain "<<" to the merge key.
// tk is the "<<" or an anchor joined to it, as in "? !!merge <<" and "? !!merge &a <<".
// A quoted "<<" is a string under any tag, and is left alone.
func typeMergeKey(tk *TapeToken) {
	if tk.GroupType() == TokenGroupAnchor && tk.Group.Len() == 2 {
		tk = tk.Group.At(1)
	}
	if IsPlainMergeSpelling(tk) {
		tk.RawToken().Type = token.MergeKeyType
	}
}

// IsPlainMergeSpelling reports whether tk is an ungrouped plain "<<" that the scanner typed as a string.
func IsPlainMergeSpelling(tk *TapeToken) bool {
	return tk.Group == nil && tk.Type() == token.StringType && tk.RawToken().Value == "<<"
}

// anchoredMergeKey reports whether tk is an anchor joined to a "<<", as in "!!merge &a <<".
func anchoredMergeKey(tk *TapeToken) bool {
	return tk.GroupType() == TokenGroupAnchor && tk.Group.Len() == 2 && tk.Group.At(1).Type() == token.MergeKeyType
}

// isInlineScalar reports whether tk is a plain or quoted scalar, which can be an implicit key.
func isInlineScalar(tk *TapeToken) bool {
	switch tk.Type() {
	case token.AnchorType, token.AliasType, token.LiteralType, token.FoldedType, token.ImplicitNullType:
		return false
	default:
		return isScalarType(tk)
	}
}

func isScalarType(tk *TapeToken) bool {
	switch tk.GroupType() {
	case TokenGroupMapKey, TokenGroupMapKeyValue:
		return false
	default:
		// nothing to do
	}
	typ := tk.Type()
	return typ == token.AnchorType ||
		typ == token.AliasType ||
		typ == token.LiteralType ||
		typ == token.FoldedType ||
		typ == token.NullType ||
		typ == token.ImplicitNullType ||
		typ == token.BoolType ||
		typ == token.IntegerType ||
		typ == token.BinaryIntegerType ||
		typ == token.OctetIntegerType ||
		typ == token.HexIntegerType ||
		typ == token.FloatType ||
		typ == token.InfinityType ||
		typ == token.NanType ||
		typ == token.StringType ||
		typ == token.SingleQuoteType ||
		typ == token.DoubleQuoteType
}

// groupExplicitKeyBody groups the explicit keys, the mapping keys and the values inside an explicit key's body.
//
// The body is held inside the key's own group, so the stages after stageExplicitKeys never see it.
// "? []: x" has a mapping for its key, and the ':' of that mapping would be dropped if it were not paired here.
// The stages before stageExplicitKeys (block scalars, anchors, tags) have already read these tokens,
// so only the mapping ones must run.
func (g *Grouper) groupExplicitKeyBody(body []*TapeToken) ([]*TapeToken, error) {
	// While nested is not 0, out allocates a new buffer on each call.
	// Each pass below needs its own, because it reads the output of the pass before it.
	g.nested++
	defer func() { g.nested-- }()

	// A '?' inside the body is not grouped yet: stageExplicitKeys was holding the outer '?' when it read these tokens.
	nested := g.groupExplicitKeysIn(body)
	if g.Err != nil {
		return nil, g.Err
	}

	grouped := g.groupMapKeysByValue(nested)
	if g.Err != nil {
		return nil, g.Err
	}

	return g.groupMapKeyValues(grouped), nil
}
