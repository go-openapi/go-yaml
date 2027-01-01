// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"unsafe"

	"github.com/go-openapi/go-yaml/codec/internal/codecutils"

	"github.com/go-openapi/go-yaml/codec/internal/astutils"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/internal/limits"
	"github.com/go-openapi/go-yaml/internal/merges"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// valueBuilder builds the Go values of a document during the parse, without building a tree.
//
// Like jsonTokener, it implements Enter and Leave over the nodes of the walk,
// but it builds Go values and not JSON tokens.
// Four values differ from those of the JSON:
//
//   - a number too wide for a machine word stays a *big.Int or *big.Float;
//   - a "!!timestamp" becomes a time.Time;
//   - "!!binary" becomes a [Base64];
//   - an infinity or a NaN stays a float64, where the JSON has null.
type valueBuilder struct {
	// docs holds the value of each document body, in stream order.
	docs []any
	// stack holds the open frames, innermost last: a mapping, a sequence, or a property around its node.
	stack []buildFrame
	// named holds the value of each anchor of the document, for a later alias.
	// Enter empties it for each document, because an anchor belongs to one document.
	// placed holds, by anchor, the type of the anchored node and a copy of its token.
	// The error of a "<<" on an alias to a node that is not a mapping uses them,
	// because the walk has recycled the node by then.
	named  map[string]any
	placed map[string]nodePlace
	// declared holds the anchors of parser.WithAnchors, whose nodes the walk never passes.
	// declaredValues holds the value of each one, built for the first alias to it.
	// Both apply to every document of the stream.
	declared       map[string]ast.Node
	declaredValues map[string]any
	// strs holds the text of every string built here, copied out of the
	// document so that the values outlive it.
	strs codecutils.Arena
	// text counts the bytes copied for an alias.
	text *aliasText
	// open holds the names of the anchors whose node is being read, innermost last.
	// An alias to one of them is inside its own anchor.
	open []string
	// share gives every alias of one anchor the same value. See
	// codec.ShareAliases.
	share bool
	// stringKeys names every key by its text, as a string, whatever it resolves to. See codec.UseStringKeys.
	stringKeys bool
	// ordered builds every mapping as a MapSlice. See codec.UseOrderedMap.
	ordered bool
	// allowRepeats keeps the last of two float keys that decode to one float64. See codec.AllowDuplicateMapKey.
	allowRepeats bool
	// floatSources holds, by the address of the built map,
	// the key names of each mapping of this document with a float key that has more digits than its float64 keeps.
	// A "<<" reads them to name the keys it brings in.
	// copyValue gives a copy the names of its original.
	floatSources map[unsafe.Pointer]codecutils.FloatNames
	// built counts the values copied for an alias, and budget is their limit.
	// A chain of aliases multiplies the copies, which a malicious document can use to exhaust memory.
	built  int
	budget int
	// merged counts the entries read by the "<<" keys, and mergeBudget is their limit when it is positive.
	// Merging maps already built costs little here, but a typed destination and ToJSON read the sources again,
	// and a document must decode or fail whatever its destination.
	// typedBuilder counts for itself, and sets no limit here.
	merged      int
	mergeBudget int
	// source holds the Source cost of the last value delivered.
	// costs holds the cost of each anchor of the document, except a cost of zero,
	// and meter measures the declared anchors.
	// See astutils.MergeCost.
	source int
	costs  map[string]astutils.MergeCost
	meter  *astutils.AliasMeter
	// aliasTk holds a copy of the last alias's token, for the error of a merge past its budget.
	aliasTk token.Token
	err     error
}

type frameKind uint8

const (
	// frameMapping and frameSequence mark collections being filled.
	frameMapping frameKind = iota
	frameSequence
	// frameProperty marks an anchor, a tag or a "?" around one node.
	// It receives the node's value, and delivers the value closeProperty returns for it.
	frameProperty
)

type buildFrame struct {
	kind frameKind
	// asKey records whether the node of this frame is a mapping key.
	// Leave needs it to deliver the value, and the cursor no longer gives it then.
	asKey bool

	// mapping
	//
	// m holds a mapping whose keys are all strings, as in nearly every mapping.
	// anyKeyed replaces it at the first key that resolves to another type:
	// an integer, a float, a null, a Base64, a time.Time.
	// Such a key keeps its resolved value, and not its text, so two keys with the same text stay two entries.
	m        map[string]any
	anyKeyed map[any]any
	// ordered marks a mapping built as a MapSlice, under UseOrderedMap.
	// own holds its own entries in document order, and brought the entries of its "<<" keys, earlier sources first.
	// entries counts the entries written, "<<" included:
	// as on the tree, a mapping with entries gives a non-nil MapSlice, even an empty one.
	ordered bool
	own     orderedBuilder
	brought orderedBuilder
	entries int
	// key holds the arena's copy of the entry's name, and keyValue the resolved value of the key.
	// A widened mapping uses key when keyIsString is set, and keyValue otherwise.
	key         string
	keyValue    any
	keyIsString bool
	hasKey      bool
	merging     bool
	// source holds the value of the first "<<" until the mapping closes,
	// and sources the values of the others, in document order.
	// Few mappings have a second one, and the first needs no allocation.
	// See applySources.
	source  heldSource
	sources []heldSource
	// floatKeys maps the float64 of each float key to the name of the key.
	// Two YAML keys may decode to one float64: "1.0" and "1.00000000000000000001".
	// The parse records no repeat for them, so sameFloat checks here.
	// keyTk holds the token of the key being written, for the error.
	floatKeys codecutils.FloatNames
	keyTk     *token.Token
	// keyErr holds the error for a key that this destination cannot hold, until the mapping closes.
	// The parser records a mapping's repeated keys when it closes, and a repeat takes precedence:
	// "{[a]: 1, [ a ]: 2}" is a repeat first and an unusable key second.
	keyErr error

	// sequence
	seq []any
	// mergeSource records that the sequence is the value of a "<<", so every element must be a mapping.
	// deliver checks each one as it is built, while its node is still available for the error.
	mergeSource bool
	// holdsSources records that the sequence is the value of a "<<", directly or under an anchor or a tag, so that
	// its mappings stay unmerged. See heldMapping.
	holdsSources bool
	// sourceCost adds up the Source costs of the elements.
	sourceCost int

	// property
	//
	// mergedAt holds valueBuilder.merged as the property opened.
	mergedAt int
	node     ast.Node
	received any
	// mergeKey records that the property is on a "<<" key, and names no entry.
	// See markMerge.
	mergeKey bool
	got      bool
	// place records, for an anchor, the type and the token of the node under it, from that node's Enter.
	// See valueBuilder.placed.
	place nodePlace
}

// nodePlace records the type of a node and a copy of its token, which stay valid after the walk recycles the node.
type nodePlace struct {
	typ ast.NodeType
	tk  *token.Token
}

// placeOf returns the place of node, the token copied.
func placeOf(node ast.Node) nodePlace {
	var tk *token.Token
	if t := node.GetToken(); t != nil {
		c := *t
		tk = &c
	}

	return nodePlace{typ: node.Type(), tk: tk}
}

// Enter opens a frame for a collection or a property, and delivers the value of a scalar or an alias.
// The walk calls it before it passes the node's content.
func (b *valueBuilder) Enter(node ast.Node, at parser.Cursor) error {
	if at.IsRoot() {
		if _, isDirective := node.(*ast.DirectiveNode); isDirective {
			// A directive opens a document of its own and holds no value.
			return parser.ErrSkipNode
		}
		b.named, b.placed, b.costs = nil, nil, nil
		b.floatSources = nil
	}

	switch node.(type) {
	case *ast.AnchorNode, *ast.TagNode, *ast.MappingKeyNode, *ast.CommentGroupNode:
	default:
		b.placeAnchors(node)
	}

	if key, isKey := node.(ast.MapKeyNode); isKey && b.standsForAKey(at) && key.IsMergeKey() {
		// "<<" names no entry.
		// holdSource keeps its value for the mapping, once that value is built.
		//
		// Check that the node is a key.
		// A TagNode is always a MapKeyNode, and its IsMergeKey returns true for any "!!merge" tag.
		// Without the check, the value of "a: !!merge" would be read as a "<<",
		// with no frame pushed, and its Leave would empty the stack.
		b.markMerge()

		return parser.ErrSkipNode
	}

	switch n := node.(type) {
	case *ast.MappingNode:
		if b.ordered {
			b.stack = append(b.stack, buildFrame{kind: frameMapping, asKey: at.IsKey(), ordered: true})

			break
		}
		b.stack = append(b.stack, buildFrame{kind: frameMapping, asKey: at.IsKey(), m: map[string]any{}})
	case *ast.SequenceNode:
		// An empty sequence decodes to an empty slice and not a nil one,
		// as in the tree decoder, so that it compares equal to "[]any{}".
		b.stack = append(b.stack,
			buildFrame{
				kind: frameSequence, asKey: at.IsKey(), seq: []any{},
				mergeSource: b.mergingValue(at.IsKey()), holdsSources: !at.IsKey() && b.standsAsSource(false),
			})
	case *ast.AnchorNode:
		b.open = append(b.open, astutils.AnchorName(n.Name))
		b.stack = append(b.stack, buildFrame{kind: frameProperty, asKey: at.IsKey(), node: node, mergedAt: b.merged})
	case *ast.TagNode, *ast.MappingKeyNode:
		b.stack = append(b.stack, buildFrame{kind: frameProperty, asKey: at.IsKey(), node: node})
	case *ast.AliasNode:
		b.countAliasMerges(n)
		b.deliver(b.aliasValue(n), node, at.IsKey())
	case *ast.CommentGroupNode:
		return parser.ErrSkipNode
	default:
		v, err := b.scalarValue(node)
		if err != nil {
			return b.fail(err)
		}
		b.source = 0
		b.deliver(v, node, at.IsKey())
	}

	// aliasValue and copyValue record their own errors in b.err, and Enter returns it here.
	return b.err
}

// Leave closes the frame of a collection or a property, and delivers its value.
// The walk calls it after it passes the node's content.
func (b *valueBuilder) Leave(node ast.Node, _ parser.Closing) error {
	if b.err != nil {
		// After a visitor fails, the walk passes no more nodes, but still leaves the nodes it had open.
		// Leave the frames below as they are, because nothing reads them again.
		// After a repeat, unwind has already delivered their values.
		return b.err
	}

	switch node.(type) {
	case *ast.MappingNode, *ast.SequenceNode, *ast.AnchorNode, *ast.TagNode, *ast.MappingKeyNode:
	default:
		return nil
	}

	frame := b.stack[len(b.stack)-1]
	// Clear the slot, so that its value does not live as long as the stack.
	b.stack[len(b.stack)-1] = buildFrame{}
	b.stack = b.stack[:len(b.stack)-1]

	switch frame.kind {
	case frameMapping:
		// The parser records the repeated keys on the mapping when it closes, so check them here.
		// Under UseStringKeys, two keys of one name are one entry, as on the tree.
		// A repeat stops the document after its mapping.
		// unwind keeps the mapping, with the last value of the repeated key, and everything decoded before it.
		if err := astutils.RefuseRepeats(node, b.stringKeys); err != nil {
			b.stack = append(b.stack, frame)

			return b.fail(err)
		}
		// A source with no "<<" of its own is delivered like any mapping.
		held := frame.source.value != nil && !frame.asKey && b.standsAsSource(true)
		if !held && frame.source.value != nil {
			frame = b.applySources(frame)
		}
		if frame.keyErr != nil {
			if errors.Is(frame.keyErr, yamlerrors.ErrDuplicateKey) {
				b.stack = append(b.stack, frame) // keep the decoded mapping, as for a repeat the parse records
			}

			return b.fail(frame.keyErr)
		}
		b.source = 1 + frame.entries
		if held {
			b.deliver(&heldMapping{frame: frame}, node, false)

			break
		}
		built := frame.value()
		b.keepFloatNames(built, frame.floatKeys)
		b.deliver(built, node, frame.asKey)
	case frameSequence:
		b.source = frame.sourceCost
		b.deliver(frame.seq, node, frame.asKey)
	case frameProperty:
		if frame.mergeKey {
			// The property is on a "<<", which names no entry.
			// Deliver nothing to the mapping, and record no value for an anchor.
			if _, anchored := frame.node.(*ast.AnchorNode); anchored && len(b.open) > 0 {
				b.open = b.open[:len(b.open)-1]
			}

			return b.err
		}
		v, err := b.closeProperty(frame)
		if err != nil {
			return b.fail(err)
		}
		b.deliver(v, node, frame.asKey)
	default:
		panic(fmt.Sprintf("codec: unknown frame kind %d", frame.kind))
	}

	return b.err
}

// standsForAKey reports whether the node at the cursor is a mapping key,
// or is inside the "?", the anchor or the tag of one.
// The walk sets IsKey only on the outermost node of a key.
// For "? &k <<", it enters the anchor with IsKey false, and the "?" has pushed a property frame with asKey set.
func (b *valueBuilder) standsForAKey(at parser.Cursor) bool {
	if at.IsKey() {
		return true
	}

	n := len(b.stack)

	return n > 0 && b.stack[n-1].kind == frameProperty && b.stack[n-1].asKey
}

// placeAnchors records node on the anchors around it, innermost first, that have recorded no node yet.
func (b *valueBuilder) placeAnchors(node ast.Node) {
	for i := len(b.stack) - 1; i >= 0 && b.stack[i].kind == frameProperty; i-- {
		frame := &b.stack[i]
		if _, anchor := frame.node.(*ast.AnchorNode); anchor && frame.place.typ == ast.UnknownNodeType {
			frame.place = placeOf(node)
		}
	}
}

// markMerge records that a "<<" opens the next entry of the mapping being built.
//
// A "<<" may have an anchor, as in "&a <<: *b".
// The walk passes the anchor first, so the anchor's frame is on top of the stack at the "<<",
// and the mapping is in the frame below the key's properties.
// markMerge marks those properties, so that they deliver no key when they close.
func (b *valueBuilder) markMerge() {
	i := len(b.stack) - 1
	for i >= 0 && b.stack[i].kind == frameProperty && b.stack[i].asKey {
		i--
	}
	if i < 0 || b.stack[i].kind != frameMapping {
		return
	}
	b.stack[i].merging = true
	for j := i + 1; j < len(b.stack); j++ {
		b.stack[j].mergeKey = true
	}
}

// closeProperty applies a property to the value of its node, and returns the result.
func (b *valueBuilder) closeProperty(frame buildFrame) (any, error) {
	value := frame.received
	if !frame.got {
		// The walk passes no node for a tagged scalar, because parseScalarValue builds it without calling parseToken.
		// Read the scalar from the property's node, as jsonTokener.closeTag does.
		// This also covers an anchor between a tag and its scalar.
		// A property with no node gives the empty node.
		v, err := b.propertyValue(frame.node)
		if err != nil {
			return nil, err
		}
		value = v
		b.source = 0
	}

	switch n := frame.node.(type) {
	case *ast.AnchorNode:
		if n := len(b.open); n > 0 {
			b.open = b.open[:n-1]
		}
		if frame.place.typ == ast.UnknownNodeType && n.Value != nil {
			// The walk passed no node under the anchor, so read it from the anchor, which is still whole here.
			frame.place = placeOf(underProperties(n.Value))
		}
		if name := astutils.AnchorName(n.Name); name != "" {
			if b.named == nil {
				b.named = map[string]any{}
			}
			b.named[name] = value
			b.recordCost(name, astutils.MergeCost{Source: b.source, Held: b.merged - frame.mergedAt})
			if b.placed == nil {
				b.placed = map[string]nodePlace{}
			}
			b.placed[name] = frame.place
		}

		return value, nil
	case *ast.TagNode:
		tagged, err := b.taggedWalkValue(n, value)
		if err != nil {
			return nil, err
		}
		if !frame.got && n.Value != nil {
			// The walk passed no node under the tag, so the anchors around it have recorded none.
			b.placeAnchors(underProperties(n.Value))
		}
		if anchor, anchored := n.Value.(*ast.AnchorNode); anchored {
			// The anchor closed before the tag was applied, and recorded the untagged value.
			// Section 6.9 gives the node both properties, so record the tagged value:
			// for "a: !!int &a1 \"5\"", a reads 5, and an alias to a1 reads 5 and not "5".
			//
			// For a flow key with no value, "{!!null &a1 null, k: *a1}",
			// the walk passes the tag without the node under it,
			// so the anchor never opened, and only this call records it.
			b.nameTagged(astutils.AnchorName(anchor.Name), tagged, frame.got)
		}

		return tagged, nil
	default:
		// A "?" does not change the value of its node.
		return value, nil
	}
}

// propertyValue returns the value of the node under a property, for a scalar that the parse does not pass to the walk.
func (b *valueBuilder) propertyValue(n ast.Node) (any, error) {
	var inner ast.Node
	switch t := n.(type) {
	case *ast.AnchorNode:
		inner = t.Value
	case *ast.TagNode:
		inner = t.Value
	case *ast.MappingKeyNode:
		inner = t.Value
	}
	if inner == nil {
		return nil, nil
	}
	if _, scalar := inner.(ast.ScalarNode); !scalar {
		return nil, nil
	}

	return b.scalarValue(inner)
}

// nameTagged records tagged as the value of an anchor written under its tag.
// opened is false when the walk passed the tag without the anchor under it:
// the anchored node is then a scalar, whose merges cost nothing.
func (b *valueBuilder) nameTagged(name string, tagged any, opened bool) {
	if name == "" {
		return
	}
	if b.named == nil {
		b.named = map[string]any{}
	}
	b.named[name] = tagged
	if !opened {
		b.recordCost(name, astutils.MergeCost{})
	}
}

// recordCost records the cost of the node anchored as name.
// It allocates no map while every cost is zero.
func (b *valueBuilder) recordCost(name string, cost astutils.MergeCost) {
	if cost == (astutils.MergeCost{}) {
		delete(b.costs, name)

		return
	}
	if b.costs == nil {
		b.costs = map[string]astutils.MergeCost{}
	}
	b.costs[name] = cost
}

// countAliasMerges counts the merges under the anchored node of n,
// which a typed destination reads again for each alias.
func (b *valueBuilder) countAliasMerges(n *ast.AliasNode) {
	b.text.follow(n.GetToken())
	name := astutils.AnchorName(n.Value)
	cost := b.costs[name]
	if _, named := b.named[name]; !named {
		if node := b.declared[name]; node != nil {
			if b.meter == nil {
				b.meter = astutils.NewAliasMeter(func(a *ast.AliasNode) ast.Node { return a.Target })
			}
			cost = b.meter.MergeCost(node)
		}
	}
	b.source = cost.Source
	if tk := n.GetToken(); tk != nil {
		b.aliasTk = *tk
	}
	b.countMerged(cost.Held)
}

// countMerged adds read to the count of entries read by "<<" keys, and records an error past the budget.
//
// The error names the last alias. A document without an alias never goes past the budget,
// because its "<<" keys read entries written in place.
func (b *valueBuilder) countMerged(read int) {
	b.merged = limits.Add(b.merged, read)
	if b.mergeBudget > 0 && b.merged > b.mergeBudget {
		tk := b.aliasTk
		_ = b.fail(yamlerrors.NewExcessiveMerging(b.merged, b.mergeBudget, &tk))
	}
}

// aliasValue returns the value of an alias:
// the recorded value of the document's anchor, or else that of an anchor declared by parser.WithAnchors.
func (b *valueBuilder) aliasValue(n *ast.AliasNode) any {
	name := astutils.AnchorName(n.Value)
	if v, named := b.named[name]; named {
		v = b.settle(v)
		b.named[name] = v
		if b.share {
			return v
		}

		// Two aliases of one anchor must give two values, so that writing through one does not change the other.
		// The walk has passed the anchored nodes and cannot read them again, so copy the built value.
		// See codec.ShareAliases.
		return b.copyValue(v, n)
	}

	if slices.Contains(b.open, name) {
		// The anchor is still open, so the alias is inside its own anchor.
		// A decoded Go value cannot hold that cycle.
		// Do not use AliasNode.Target to detect it during a walk:
		// the parser sets it at the document's end, after the walk has passed the alias.
		_ = b.fail(yamlerrors.NewRecursiveAlias(name, n.GetToken()))

		return nil
	}

	if node, declared := b.declared[name]; declared {
		v, err := b.declaredValue(name, node, n)
		if err != nil {
			// Enter returns b.err once this returns.
			_ = b.fail(err)

			return nil
		}
		if b.share {
			return v
		}

		return b.copyValue(v, n)
	}

	_ = b.fail(yamlerrors.NewUnknownAnchor(name, n.GetToken()))

	return nil
}

// declaredValue returns the value of a declared anchor, built once from the caller's tree.
//
// The tree comes from another parse and is whole, so the tree decoder reads it.
// Under ShareAliases, every alias of the anchor then gets the same value, as for an anchor of the document.
func (b *valueBuilder) declaredValue(name string, node ast.Node, alias *ast.AliasNode) (any, error) {
	if v, built := b.declaredValues[name]; built {
		return v, nil
	}
	if node == nil {
		// The parser accepts an anchor declared with a nil node.
		// Reject it here, as ToJSON does.
		return nil, yamlerrors.NewUnknownAnchor(name, alias.GetToken())
	}

	dec := NewDecoder(nil)
	dec.shareAliases = b.share
	dec.useStringKeys = b.stringKeys
	dec.useOrderedMap = b.ordered
	// Count the aliases inside the declared tree against the budget of this stream.
	dec.built, dec.budget, dec.text = b.built, b.budget, b.text
	v, err := dec.nodeToValue(node)
	b.built = dec.built
	if errors.Is(err, yamlerrors.ErrExcessiveAliasing) {
		return nil, yamlerrors.NewExcessiveAliasing(dec.built, dec.budget, alias.GetToken())
	}
	if err != nil {
		return nil, err
	}
	if b.declaredValues == nil {
		b.declaredValues = map[string]any{}
	}
	b.declaredValues[name] = v

	return v, nil
}

// copyValue returns a copy of v that shares no map or slice with it.
// It copies a map or a slice, and its elements in turn.
// It returns any other value as it is, because a caller cannot write through it.
func (b *valueBuilder) copyValue(v any, at ast.Node) any {
	if b.err != nil {
		return nil
	}
	b.built++
	if b.budget > 0 && b.built > b.budget {
		_ = b.fail(yamlerrors.NewExcessiveAliasing(b.built, b.budget, at.GetToken()))

		return nil
	}

	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = b.copyValue(e, at)
		}

		return out
	case map[any]any:
		out := make(map[any]any, len(t))
		for k, e := range t {
			out[k] = b.copyValue(e, at)
		}
		b.copyFloatNames(t, out)

		return out
	case MapSlice:
		out := b.copyItems(t, at)
		b.copyFloatNames(t, out)

		return out
	case MapSliceSeq:
		out := MapSliceSeq(b.copyItems(MapSlice(t), at))
		b.copyFloatNames(t, out)

		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = b.copyValue(e, at)
		}

		return out
	case []byte:
		return bytes.Clone(t)
	case *big.Int:
		if err := b.text.add(t.BitLen() / bitsPerByte); err != nil {
			_ = b.fail(err)
		}

		return new(big.Int).Set(t)
	case *big.Float:
		return new(big.Float).Set(t)
	default:
		// v is a string, a number, a bool, a time.Time or nil.
		// Writing to one copy of these does not change the other.
		return v
	}
}

const bitsPerByte = 8

// copyItems returns a copy of m.
// It copies the values with copyValue, and keeps the keys, which are scalars.
func (b *valueBuilder) copyItems(m MapSlice, at ast.Node) MapSlice {
	if m.items == nil {
		return m
	}
	out := MapSlice{items: make([]MapItem, len(m.items))}
	for i, item := range m.items {
		out.items[i] = MapItem{Key: item.Key, Value: b.copyValue(item.Value, at)}
	}

	return out
}

// deliver adds v to the frame around node, or to docs at the top level.
func (b *valueBuilder) deliver(v any, node ast.Node, key bool) {
	n := len(b.stack)
	if n == 0 {
		b.docs = append(b.docs, v)

		return
	}

	top := &b.stack[n-1]
	switch top.kind {
	case frameProperty:
		top.received, top.got = v, true
	case frameMapping:
		b.deliverToMapping(top, v, node, key)
	case frameSequence:
		if top.mergeSource && !isMappingValue(v) {
			// A "<<" takes a mapping or a sequence of them, and not a null or a sequence inside the sequence.
			// mergeSource is set only on a sequence written as the value of the "<<",
			// so the merging mapping is just below it on the stack.
			b.stack[n-2].refuseMerge(b.notAMapping(node))

			return
		}
		top.seq = append(top.seq, v)
		top.sourceCost = limits.Add(top.sourceCost, b.source)
	default:
		panic(fmt.Sprintf("codec: unknown frame kind %d", top.kind))
	}
}

// deliverToMapping adds v to the mapping of top:
// as the key of the next entry when key is set, and as the value of the current entry otherwise.
func (b *valueBuilder) deliverToMapping(top *buildFrame, v any, node ast.Node, key bool) {
	if key {
		// Name the key from its node, and not from the value:
		// astutils.MapKeyString writes an integer in decimal and a float with a decimal point.
		name, err := astutils.MapKeyString(node, v)
		if err != nil {
			if top.keyErr == nil {
				top.keyErr = err
			}
			top.key, top.hasKey = "", false

			return
		}
		name = b.strs.Clone(name)
		top.keyTk = node.GetToken()
		if b.stringKeys {
			// Under UseStringKeys, the key is the name itself, as in mapKeyNodeToValue on the tree.
			top.keyed(name, name)

			return
		}
		top.keyed(name, v)

		return
	}
	if top.merging {
		top.entries++
		b.countMerged(b.source)
		b.holdSource(top, v, node)
		top.merging = false

		return
	}
	if err := b.sameFloat(top); err != nil && top.keyErr == nil {
		top.keyErr = err
	}
	top.put(v)
	top.key, top.hasKey = "", false
}

// sameFloat returns an error when the key of the entry being written decodes to the float64 of an earlier key of
// the mapping, under another name. The second value would otherwise replace the first with no error. A
// map[float64]T destination rejects the pair in validateDuplicateKey.
func (b *valueBuilder) sameFloat(top *buildFrame) error {
	if top.keyIsString || b.allowRepeats || b.stringKeys {
		return nil
	}
	held, collides := top.floatKeys.Collision(top.keyValue, top.key)
	if !collides {
		return nil
	}

	return yamlerrors.NewDuplicateKey(codecutils.FloatCollision(held, top.key), top.keyTk)
}

// keyed records the key of the next entry, and whether it is a string.
//
// For a string key, it keeps the name, so that the map holds the arena's copy.
// For any other type, it also keeps the resolved value in keyValue, which the widened mapping uses as its key.
func (f *buildFrame) keyed(name string, value any) {
	f.key, f.hasKey = name, true
	_, f.keyIsString = value.(string)
	f.keyValue = value
}

// put writes value under the frame's current key.
// It widens the mapping when the key is not a string.
func (f *buildFrame) put(value any) {
	f.entries++
	if f.ordered {
		// set replaces the value of a repeated key in place, as setToOrderedMapValue does.
		// deliverToMapping has already rejected a key Go cannot hash.
		_ = f.own.set(f.mapKey(), value)

		return
	}
	if f.keyIsString && f.anyKeyed == nil {
		f.m[f.key] = value

		return
	}
	if f.anyKeyed == nil {
		f.widen()
	}
	key := f.mapKey()
	f.anyKeyed[key] = value
}

// mapKey returns the key for a widened mapping:
// the arena's copy of the name for a string, and the resolved value for any other key.
func (f *buildFrame) mapKey() any {
	if f.keyIsString {
		return f.key
	}

	return f.keyValue
}

// widen moves a mapping from map[string]any to map[any]any, on the first key
// that is not a string.
//
// The keys already written are strings, and widen copies them unchanged.
// A document whose keys are all strings never calls widen, and keeps the map[string]any that callers expect.
func (f *buildFrame) widen() {
	f.anyKeyed = make(map[any]any, len(f.m)+1)
	for key, value := range f.m {
		f.anyKeyed[key] = value
	}
	f.m = nil
}

// value returns the mapping built by the frame: a MapSlice, a map[string]any, or a map[any]any once widened.
func (f *buildFrame) value() any {
	if f.ordered {
		return f.orderedValue()
	}
	if f.anyKeyed != nil {
		return f.anyKeyed
	}

	return f.m
}

// orderedValue returns the MapSlice of an ordered frame:
// its own entries in document order, then each "<<" entry whose key the mapping does not write itself.
// The tree decoder gets the same order from EachEntryOwnFirst.
func (f *buildFrame) orderedValue() MapSlice {
	items := f.own.items
	if items == nil && f.entries > 0 {
		items = make([]MapItem, 0, len(f.brought.items))
	}
	for _, item := range f.brought.items {
		// brought holds each key once, so check it only against the mapping's own keys.
		if !f.own.holds(item.Key) {
			items = append(items, item)
		}
	}

	return MapSlice{items: items}
}

// bringOrdered records a "<<" entry in an ordered frame, unless an earlier source brought in the same key.
func (f *buildFrame) bringOrdered(item MapItem) {
	if !f.brought.holds(item.Key) {
		f.brought.items = append(f.brought.items, item)
	}
}

// holds reports whether the mapping already has an entry for key.
// bringItem calls it before it adds a merged key.
func (f *buildFrame) holds(key any) bool {
	if f.anyKeyed != nil {
		if _, held := f.anyKeyed[key]; held {
			return true
		}
		_, held := codecutils.SameKeyIn(f.anyKeyed, key)

		return held
	}
	name, isString := key.(string)
	if !isString {
		return false
	}
	_, held := f.m[name]

	return held
}

// bring writes value, from a "<<", under key.
// The caller has checked that the mapping has no entry for key.
func (f *buildFrame) bring(key any, value any) {
	if name, isString := key.(string); isString && f.anyKeyed == nil {
		f.m[name] = value

		return
	}
	if f.anyKeyed == nil {
		f.widen()
	}
	f.anyKeyed[key] = value
}

// heldSource holds the value of a "<<", or an element of its sequence.
// at holds a copy of its node's token, for the error of a float key, and is nil for a mapping with no float key.
type heldSource struct {
	value any
	at    *token.Token
}

// heldMapping holds a mapping written in place as the source of a "<<", when it has a "<<" of its own.
// It keeps its sources beside its own entries.
//
// The mapping it merges into reads both. Merging the sources here would copy them again at each closing brace.
// An alias of the mapping needs it whole: see settle.
type heldMapping struct {
	frame buildFrame
	// built holds the merged mapping, once settle has built it.
	built any
}

// holdSource keeps v, the value of a "<<".
// applySources merges it once the mapping closes.
//
// It records an error for any value but a mapping or a sequence of them.
// That includes a null, such as "<<:" with no value, which the tree decoder rejects too.
func (b *valueBuilder) holdSource(top *buildFrame, v any, node ast.Node) {
	valid := isMappingValue(v)
	switch t := v.(type) {
	case MapSliceSeq:
		// An "!!omap" is a sequence of one-entry mappings.
		valid = true
	case []any:
		// The sequence comes from an anchor or an alias, and the nodes of its elements are no longer available.
		// For a sequence written in place, deliver has already checked each element.
		valid = !slices.ContainsFunc(t, func(one any) bool { return !isMappingValue(one) })
	}
	if !valid {
		top.refuseMerge(b.notAMapping(node))

		return
	}

	held := heldSource{value: v}
	if mayHoldFloatKeys(v) {
		if tk := node.GetToken(); tk != nil {
			c := *tk
			held.at = &c
		}
	}
	if top.source.value == nil {
		top.source = held

		return
	}
	top.sources = append(top.sources, held)
}

// mayHoldFloatKeys reports whether v, the value of a "<<", may bring in a float key.
func mayHoldFloatKeys(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		return false
	case MapSlice:
		return slices.ContainsFunc(t.items, func(item MapItem) bool {
			_, isFloat := item.Key.(float64)

			return isFloat
		})
	default:
		return true
	}
}

// applySources merges the sources of f, whose own entries are written. It returns f with the merged entries added.
func (b *valueBuilder) applySources(f buildFrame) buildFrame {
	top := &f
	first, others := [1]heldSource{top.source}, top.sources
	top.source, top.sources = heldSource{}, nil

	// read returns no error: bringFloat records its errors on the mapping.
	read := func(src heldSource) ([]heldSource, error) {
		value := src.value
		var nested []heldSource
		if held, isHeld := value.(*heldMapping); isHeld {
			value = held.built
			if value == nil {
				value, nested = held.frame.value(), append([]heldSource{held.frame.source}, held.frame.sources...)
				b.bringAll(top, value, held.frame.floatKeys, src.at)

				return nested, nil
			}
		}
		if seq, isSeq := value.([]any); isSeq {
			for _, one := range seq {
				nested = append(nested, heldSource{value: one, at: src.at})
			}

			return nested, nil
		}
		b.bringAll(top, value, b.floatNamesOf(value), src.at)

		return nil, nil
	}
	_ = merges.Fold(first[:], read)
	_ = merges.Fold(others, read)

	return f
}

// bringAll adds the entries of source, a built mapping, to top.
// names holds the names of its float keys.
func (b *valueBuilder) bringAll(top *buildFrame, source any, names codecutils.FloatNames, at *token.Token) {
	switch t := source.(type) {
	case MapSlice:
		// Under UseOrderedMap every mapping the walk builds is a MapSlice, and so is every frame.
		for _, item := range t.items {
			b.bringFloat(top, item.Key, names, at)
			b.bringItem(top, item)
		}
	case MapSliceSeq:
		// An "!!omap" merges entry by entry.
		// Its keys are unique, so the order of the entries does not matter.
		for _, item := range t.items {
			b.bringFloat(top, item.Key, names, at)
			b.bringItem(top, item)
		}
	case map[string]any:
		for key, value := range t {
			if !top.holds(key) {
				top.bring(key, value)
			}
		}
	case map[any]any:
		for key, value := range t {
			b.bringFloat(top, key, names, at)
			if !top.holds(key) {
				top.bring(key, value)
			}
		}
	}
}

// settle returns v with the sources of every heldMapping in it merged, for an alias.
// It merges each one only once.
func (b *valueBuilder) settle(v any) any {
	switch t := v.(type) {
	case *heldMapping:
		if t.built == nil {
			frame := t.frame
			// Clone the entries, because the mapping this one merges into still reads them unmerged.
			frame.m, frame.anyKeyed = maps.Clone(frame.m), maps.Clone(frame.anyKeyed)
			frame.own.items = slices.Clip(frame.own.items)
			frame = b.applySources(frame)
			t.built = frame.value()
			b.keepFloatNames(t.built, frame.floatKeys)
			t.frame = buildFrame{}
		}

		return t.built
	case []any:
		for i, one := range t {
			if _, isHeld := one.(*heldMapping); isHeld {
				t[i] = b.settle(one)
			}
		}
	}

	return v
}

// standsAsSource reports whether the node on top of the stack is the value of a "<<", directly or under anchors and
// tags. With elements, it also reports true for an element of a sequence that is.
//
// It reports false under an "!!omap", which reads its mappings whole to count their entries.
func (b *valueBuilder) standsAsSource(elements bool) bool {
	for i := len(b.stack) - 1; i >= 0; i-- {
		frame := &b.stack[i]
		switch frame.kind {
		case frameMapping:
			return frame.merging
		case frameSequence:
			return elements && frame.holdsSources
		case frameProperty:
			if tag, isTag := frame.node.(*ast.TagNode); frame.asKey || isTag && codecutils.NamesOrderedMap(tag.URI) {
				return false
			}
		default:
			return false
		}
	}

	return false
}

// bringFloat records the name of a float key from a "<<".
// It records an error on the mapping
// when another of its keys, own or merged, decodes to the same float64 under another name.
//
// names holds the names recorded for the source mapping.
// For a key with no recorded name, the float64 holds all the digits, and gives the name.
func (b *valueBuilder) bringFloat(top *buildFrame, key any, names codecutils.FloatNames, at *token.Token) {
	f, isFloat := key.(float64)
	if !isFloat || b.allowRepeats || b.stringKeys {
		return
	}
	name := names.NameOf(f)
	if held, collides := top.floatKeys.Collision(f, name); collides && top.keyErr == nil {
		top.keyErr = yamlerrors.NewDuplicateKey(codecutils.FloatCollision(held, name), at)
	}
}

// keepFloatNames records names for the mapping built,
// when one of its float keys has more digits than its float64 keeps.
// It records nothing for any other mapping.
func (b *valueBuilder) keepFloatNames(built any, names codecutils.FloatNames) {
	if !names.HoldsMoreDigits() {
		return
	}
	at, ok := mappingAddress(built)
	if !ok {
		return
	}
	if b.floatSources == nil {
		b.floatSources = make(map[unsafe.Pointer]codecutils.FloatNames)
	}
	b.floatSources[at] = names
}

// floatNamesOf returns the names kept for a mapping built in this document, or nil.
func (b *valueBuilder) floatNamesOf(built any) codecutils.FloatNames {
	if len(b.floatSources) == 0 {
		return nil
	}
	at, ok := mappingAddress(built)
	if !ok {
		return nil
	}

	return b.floatSources[at]
}

// copyFloatNames gives a copy of a mapping the names kept for its original.
func (b *valueBuilder) copyFloatNames(original, copied any) {
	if names := b.floatNamesOf(original); names != nil {
		if at, ok := mappingAddress(copied); ok {
			b.floatSources[at] = names
		}
	}
}

// mappingAddress returns the address that identifies a mapping the walk built: the map itself, or the first entry
// of a MapSlice. It reports false for anything else, and for a mapping with no entry.
func mappingAddress(built any) (unsafe.Pointer, bool) {
	switch t := built.(type) {
	case map[any]any:
		if len(t) == 0 {
			return nil, false
		}

		return reflect.ValueOf(t).UnsafePointer(), true
	case MapSlice:
		if len(t.items) == 0 {
			return nil, false
		}

		return unsafe.Pointer(unsafe.SliceData(t.items)), true
	case MapSliceSeq:
		if len(t.items) == 0 {
			return nil, false
		}

		return unsafe.Pointer(unsafe.SliceData(t.items)), true
	default:
		return nil, false
	}
}

// bringItem adds item, an entry from a "<<", unless the mapping already has its key.
func (b *valueBuilder) bringItem(top *buildFrame, item MapItem) {
	if top.ordered {
		top.bringOrdered(item)

		return
	}
	if !top.holds(item.Key) {
		top.bring(item.Key, item.Value)
	}
}

// notAMapping returns the error for node, which a "<<" cannot merge.
// The error gives the type and the position of the node under the tags, the anchors and the alias,
// as getMapNode does on the tree.
func (b *valueBuilder) notAMapping(node ast.Node) error {
	under := underProperties(node)
	if alias, isAlias := under.(*ast.AliasNode); isAlias {
		if place, known := b.placed[astutils.AnchorName(alias.Value)]; known && place.typ != ast.UnknownNodeType {
			return yamlerrors.NewUnexpectedNodeType(place.typ, ast.MappingType, place.tk)
		}
	}

	return yamlerrors.NewUnexpectedNodeType(under.Type(), ast.MappingType, under.GetToken())
}

// underProperties returns the node under the tags and anchors of node, as getMapNode does on the tree.
// It stops at an alias: on the walk, AliasNode.Target may point to a node the parser has reused.
func underProperties(node ast.Node) ast.Node {
	for {
		switch n := node.(type) {
		case *ast.TagNode:
			if n.Value == nil {
				return node
			}
			node = n.Value
		case *ast.AnchorNode:
			if n.Value == nil {
				return node
			}
			node = n.Value
		default:
			return node
		}
	}
}

// isMappingValue reports whether v is a mapping built by the walk: a Go map, or a MapSlice under UseOrderedMap.
func isMappingValue(v any) bool {
	switch v.(type) {
	case MapSlice, *heldMapping:
		return true
	}

	return codecutils.IsMapValue(v)
}

// refuseMerge records err on a mapping with a "<<".
// Leave returns it when the mapping closes, after checking the repeats the parse recorded:
// "{<<: {x: 1}, <<: }" repeats a key before it merges a null, and the tree decoder returns the repeat.
func (f *buildFrame) refuseMerge(err error) {
	if f.keyErr == nil {
		f.keyErr = err
	}
}

// mergingValue reports whether the node being entered is the value of a "<<" key.
func (b *valueBuilder) mergingValue(key bool) bool {
	n := len(b.stack)

	return n > 0 && b.stack[n-1].kind == frameMapping && b.stack[n-1].merging && !key
}

// fail keeps the first error and returns it, so a caller can return it to the walk in one line.
func (b *valueBuilder) fail(err error) error {
	if b.err == nil {
		b.err = err
		if errors.Is(err, yamlerrors.ErrDuplicateKey) {
			// A repeat stops the document.
			// Keep the values decoded before it.
			b.unwind()
		}
	}

	return b.err
}

// unwind delivers the value of each open frame to the frame below it, innermost first,
// when a repeated key stops the document.
//
// The decode then keeps the values decoded before the repeat, as for a destination decoded in place:
// "x: 1" then "in: {a: 1, a: 2}" into an any gives {x: 1, in: {a: 2}} and the error of the repeat.
// A frame delivers its value only to a mapping holding a key, a sequence, an anchor or a tag.
// unwind drops a collection used as a key, and the value of a "<<", which it does not merge.
func (b *valueBuilder) unwind() {
	for len(b.stack) > 0 {
		frame := b.stack[len(b.stack)-1]
		b.stack = b.stack[:len(b.stack)-1]

		var v any
		switch frame.kind {
		case frameMapping:
			if frame.merging {
				// Count the "<<" as an entry, as the tree decoder does, although unwind merges nothing.
				frame.entries++
			}
			if frame.source.value != nil {
				frame = b.applySources(frame)
			}
			v = frame.value()
		case frameSequence:
			v = frame.seq
		case frameProperty:
			if frame.mergeKey || !frame.got {
				continue
			}
			v = frame.received
		default:
			panic(fmt.Sprintf("codec: unknown frame kind %d", frame.kind))
		}
		if frame.asKey {
			continue
		}

		if len(b.stack) == 0 {
			b.docs = append(b.docs, v)

			return
		}
		top := &b.stack[len(b.stack)-1]
		switch top.kind {
		case frameMapping:
			// Drop the value of a "<<", because unwind merges nothing.
			if top.hasKey && !top.merging {
				top.put(v)
				top.key, top.hasKey = "", false
			}
		case frameSequence:
			if !top.mergeSource {
				top.seq = append(top.seq, v)
			}
		case frameProperty:
			top.received, top.got = v, true
		default:
			panic(fmt.Sprintf("codec: unknown frame kind %d", top.kind))
		}
	}
}

// scalarValue returns the Go value of a scalar node.
func (b *valueBuilder) scalarValue(n ast.Node) (any, error) {
	switch t := n.(type) {
	case *ast.NullNode:
		return nil, nil
	case *ast.LiteralNode:
		if t.Value == nil {
			return "", nil
		}

		return b.strs.Value(t.Value.Value), nil
	case *ast.StringNode:
		return b.strs.Value(t.Value), nil
	case ast.ScalarNode:
		return t.GetValue(), nil
	default:
		return nil, yamlerrors.NewUnexpectedNodeType(n.Type(), ast.StringType, n.GetToken())
	}
}

// taggedWalkValue applies the tag n to value, the value of its node.
func (b *valueBuilder) taggedWalkValue(n *ast.TagNode, value any) (any, error) {
	res := n.Resolve()

	switch res.Verdict {
	case ast.TagUnresolved:
		if res.Empty {
			// "k: !a" is the empty string, as Decoder.nodeToValue reads it.
			return b.strs.Value(""), nil
		}

		return value, nil
	case ast.TagKindMismatch:
		return nil, yamlerrors.NewSyntax(
			fmt.Sprintf("%s does not support this kind of node", res.Tag), n.GetToken())
	case ast.TagValueMismatch:
		if res.Lax {
			return b.strs.Value(res.Text), nil
		}

		return nil, yamlerrors.NewSyntax(
			fmt.Sprintf("cannot read %q as %s", res.Text, res.Tag), tagErrorToken(n))
	default:
		// nothing to do
	}

	if res.Empty {
		return tagZero(res.Tag)
	}

	// Unlike the JSON converter, the walk keeps a *big.Int or *big.Float for a number too wide for a machine word,
	// and returns a Base64 for "!!binary" and a time.Time for "!!timestamp".
	switch res.Tag {
	case token.StringTag:
		return b.strs.Value(res.Text), nil
	case token.NullTag:
		return nil, nil
	case token.IntegerTag:
		// Read the text under the document's schema, as Decoder.taggedValue does.
		// Do not convert the walked value: a quoted scalar is a string there, and the walk and the tree would differ.
		// The result has the Go type of the untagged number.
		return taggedInteger(res.Text, res.Schema), nil
	case token.FloatTag:
		return codecutils.CastToFloatValue(taggedFloat(res.Text, res.Schema)), nil
	case token.BooleanTag:
		// Resolve has checked that the text is a boolean, in any case.
		b, _ := token.ParseBool(strings.ToLower(res.Text))

		return b, nil
	case token.BinaryTag:
		// Return a Base64, as Decoder.taggedValue does.
		// The two paths must agree.
		return Base64(res.Text), nil
	case token.TimestampTag:
		t, _ := token.ParseTimestamp(res.Text)

		return t, nil
	case token.OrderedMapTag:
		return orderedMapOfWalked(value, n, b.allowRepeats)
	default:
		// The tag names a kind (!!seq, !!map, !!set, !!merge), and does not change the value.
		return value, nil
	}
}

// oneEntryOf returns the single entry of value, and reports whether value is a mapping with exactly one entry.
//
// The walk builds a map[string]any while all keys are strings,
// and a map[any]any once one is not, so oneEntryOf reads both.
// "!!omap [:]" has a null key, and gives a map[any]any.
func oneEntryOf(value any) (MapItem, bool) {
	switch m := value.(type) {
	case MapSlice:
		if m.Len() != 1 {
			return MapItem{}, false
		}

		return m.items[0], true
	case map[string]any:
		if len(m) != 1 {
			return MapItem{}, false
		}
		for key, v := range m {
			return MapItem{Key: key, Value: v}, true
		}
	case map[any]any:
		if len(m) != 1 {
			return MapItem{}, false
		}
		for key, v := range m {
			return MapItem{Key: key, Value: v}, true
		}
	}

	return MapItem{}, false
}

// orderedMapOfWalked converts the value built for an "!!omap" node to a [MapSliceSeq].
//
// The walk has already built the sequence and its mappings, so orderedMapOfWalked reads the values and not the nodes.
// It checks the same shape as Decoder.orderedMapOf,
// and returns the same error for a value that is not a sequence of one-entry mappings.
// It also rejects a key repeated across entries, from the parser's record on the sequence.
//
// The key keeps its resolved value, as on the tree:
// "!!omap [{1: a}]" gives the key uint64(1), and "!!omap [:]" gives nil.
func orderedMapOfWalked(value any, n *ast.TagNode, allowRepeats bool) (any, error) {
	seq, isSeq := value.([]any)
	if !isSeq {
		return nil, astutils.NotAnOrderedMap(n.Value)
	}
	for _, entry := range seq {
		if _, isMapping := oneEntryOf(entry); !isMapping {
			return nil, astutils.NotAnOrderedMap(n.Value)
		}
	}
	node, _ := ast.Unwrap(n.Value).(*ast.SequenceNode)
	if err := astutils.RefuseOrderedMapDuplicates(node); err != nil {
		return nil, err
	}

	var m orderedBuilder
	for _, entry := range seq {
		one, _ := oneEntryOf(entry)
		if err := m.refuseFloatCollision(one.Key, allowRepeats, n.GetToken()); err != nil {
			return nil, err
		}
		if err := m.set(one.Key, one.Value); err != nil {
			return nil, err
		}
	}

	return MapSliceSeq(m.value()), nil
}
