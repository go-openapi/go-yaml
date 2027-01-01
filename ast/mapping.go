// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"iter"
	"slices"

	"github.com/go-openapi/go-yaml/token"
)

// MapNode is a node holding mapping entries: a [MappingNode], a [MappingValueNode] or a [SequenceMergeValueNode].
type MapNode interface {
	// MapRange yields the key and the value of each entry, in order.
	MapRange() iter.Seq2[MapKeyNode, Node]
	// Entries yields each entry, in order. Use it where the entry's comments or its ':' token matter.
	Entries() iter.Seq[*MappingValueNode]
	// Len returns the number of entries.
	Len() int
}

// entriesOf returns the entries of n, in order, for a loop inside this package.
//
// Go cannot inline an iterator called through the [MapNode] interface,
// so the loop body moves to the heap with every variable it captures: three allocations for each call of [LookupIn].
// entriesOf returns the Values of a [MappingNode] as they are, and builds a slice only for the other types.
// astutils.EntriesOf does the same for the codec.
func entriesOf(n MapNode) []*MappingValueNode {
	switch n := n.(type) {
	case *MappingNode:
		return n.Values
	case *MappingValueNode:
		return []*MappingValueNode{n}
	default:
		return slices.Collect(n.Entries())
	}
}

// keysAndValues yields the key and the value of each entry that entries yields.
func keysAndValues(entries iter.Seq[*MappingValueNode]) iter.Seq2[MapKeyNode, Node] {
	return func(yield func(MapKeyNode, Node) bool) {
		for entry := range entries {
			if !yield(entry.Key, entry.Value) {
				return
			}
		}
	}
}

// DuplicateKey is one entry of a mapping whose key the mapping already held.
//
// By YAML 1.2.2 section 3.2.1.1, two keys are equal when they resolve to the same node,
// so "7" and "007" are one key written twice while "1" and "1.0" are two.
// The parser records repeats and rejects none, so a linter can read a document that a decoder rejects.
type DuplicateKey struct {
	// Name is the key's name as token.KeyName gives it, with an integer in decimal whatever base the document used.
	// Two keys with one Name are the same key.
	Name string
	// At is the position of the repeat and FirstAt the position where the key
	// was first written, so an error can name both.
	At, FirstAt token.Position
	// NameOnly marks two keys that YAML holds distinct but that share a name:
	// "1" and "\"1\"" are an integer and a string, and both are named "1".
	// A reader that keys its entries by value, such as an any or a MapSlice, keeps both.
	// A reader that keys them by name, such as a struct, a map[string]T or JSON, has room for one.
	// Every parse records such a pair.
	// See [DuplicateKey.Repeats].
	NameOnly bool
	// JSONNameOnly marks a NameOnly repeat recorded by a parse under
	// parser.WithJSONCompatible, which requires a document JSON can hold.
	// Every reader rejects it, with ErrNotJSON.
	JSONNameOnly bool
	// Allowed marks a repeat the parse was told to allow, with
	// parser.WithAllowDuplicateMapKey. A load keeps one of the entries instead
	// of rejecting the document: a decoder filling a map keeps the last, a
	// converter writing JSON keeps the first.
	Allowed bool
	// Index is the position in the sequence of the "!!omap" entry that repeats
	// the key, for a repeat recorded on [SequenceNode.Duplicates]. It is 0 on a
	// mapping's record.
	Index int
}

// Repeats reports whether d repeats a key for a reader that keys its entries by name, byName, or by value.
// A NameOnly repeat counts only for a reader that keys by name, or when the parse ran under parser.WithJSONCompatible.
func (d DuplicateKey) Repeats(byName bool) bool {
	return byName || !d.NameOnly || d.JSONNameOnly
}

// FirstRefused returns the first of dups that a reader must reject:
// a repeat, as [DuplicateKey.Repeats] reports with byName, that the parse did not allow.
func FirstRefused(dups []DuplicateKey, byName bool) (DuplicateKey, bool) {
	for _, d := range dups {
		if d.Repeats(byName) && !d.Allowed {
			return d, true
		}
	}

	return DuplicateKey{}, false
}

// MappingNode is a mapping, block or flow ("{a: 1}"), holding its entries in document order.
type MappingNode struct {
	BaseNode

	// Start is the '{' of a flow mapping, and the first entry's ':' of a block mapping: "a: 1" starts at column 2.
	// A block mapping whose first entry has no ':', as "? a", starts at its key's first token.
	//
	// A walk passes a block mapping to [github.com/go-openapi/go-yaml/parser.Visitor] Enter
	// before it reads the first entry.
	// Start then holds the first token of that entry: the key, or the '?' of an explicit one.
	// The parse sets the ':' once it has read the entry, so Leave sees the ':'.
	// Record the position at Enter to keep the start of the mapping.
	Start       *token.Token
	End         *token.Token
	IsFlowStyle bool
	// Duplicates holds the entries whose key the mapping already held, in the order they were written,
	// and those whose key it held by name alone, marked [DuplicateKey.NameOnly].
	// It is nil for a mapping that repeats none.
	//
	// Under [github.com/go-openapi/go-yaml/parser.WithAllowDuplicateMapKey] the parser still records the repeats,
	// each marked [DuplicateKey.Allowed], so that a load can find the repeated entry and keep one.
	Duplicates []DuplicateKey
	Values     []*MappingValueNode
	// TrailingComma is the ',' after the last entry of a flow mapping, as in "{a: 1, }", or nil. The ',' before
	// every other entry is its [MappingValueNode.CollectEntry].
	TrailingComma *token.Token
	FootComment   *CommentGroupNode
	// StartComment is the comment on the line of the '{', as in "{ # why\n  a: 1 }".
	// Comment holds the one after the '}', so a flow mapping written with both keeps both.
	//
	// It is always nil on a block mapping.
	StartComment *CommentGroupNode
}

// Merge adds the entries of target to n. An entry whose key String matches one of n takes that entry's value
// instead.
func (n *MappingNode) Merge(target *MappingNode) {
	keyToMapValueMap := map[string]*MappingValueNode{}
	for _, value := range n.Values {
		key := value.Key.String()
		keyToMapValueMap[key] = value
	}
	for _, value := range target.Values {
		mapValue, exists := keyToMapValueMap[value.Key.String()]
		if exists {
			mapValue.Value = value.Value
		} else {
			n.Values = append(n.Values, value)
		}
	}
}

// SetIsFlowStyle sets IsFlowStyle on n and on every entry under it.
func (n *MappingNode) SetIsFlowStyle(isFlow bool) {
	n.IsFlowStyle = isFlow
	for _, value := range n.Values {
		value.SetIsFlowStyle(isFlow)
	}
}

// Type returns [MappingType].
func (n *MappingNode) Type() NodeType { return MappingType }

// GetToken returns n.Start: "{" for a flow mapping, the first key's token for a block one.
func (n *MappingNode) GetToken() *token.Token {
	return n.Start
}

// IsMergeKey returns false: "<<" is a scalar, and a collection is never a merge key.
func (n *MappingNode) IsMergeKey() bool { return false }

// String renders the mapping values to text.
func (n *MappingNode) String() string {
	return defaultRenderer.String(n)
}

// MapRange yields the key and the value of each entry of n, in order.
func (n *MappingNode) MapRange() iter.Seq2[MapKeyNode, Node] {
	return keysAndValues(n.Entries())
}

// Entries yields each entry of n, in order.
func (n *MappingNode) Entries() iter.Seq[*MappingValueNode] {
	return slices.Values(n.Values)
}

// Len returns the number of entries of n.
func (n *MappingNode) Len() int {
	return len(n.Values)
}

// stringWithoutComment renders the mapping for use as a key, where comments
// would be noise -- a key's identity is its content.
func (n *MappingNode) stringWithoutComment() string {
	return bareRenderer.String(n)
}

// MappingKeyNode is an explicit key: "?" and the key written after it.
type MappingKeyNode struct {
	BaseNode

	Start *token.Token
	Value Node
}

// Type returns [MappingKeyType].
func (n *MappingKeyNode) Type() NodeType { return MappingKeyType }

// GetToken returns n.Start, the "?".
func (n *MappingKeyNode) GetToken() *token.Token {
	return n.Start
}

// String renders "? " and the key.
func (n *MappingKeyNode) String() string {
	return defaultRenderer.String(n)
}

// IsMergeKey returns whether the key after the "?" is a merge key.
func (n *MappingKeyNode) IsMergeKey() bool {
	if n.Value == nil {
		return false
	}
	key, ok := n.Value.(MapKeyNode)
	if !ok {
		return false
	}
	return key.IsMergeKey()
}

func (n *MappingKeyNode) stringWithoutComment() string {
	return bareRenderer.String(n)
}

// MappingValueNode is one entry of a mapping: a key, its ":" and its value.
type MappingValueNode struct {
	BaseNode

	// Start is the ':' token. An entry written with no ':', a flow key alone as in "{a}" or an explicit key with
	// nothing after it, holds its key's first token instead, so that the entry still has a position.
	Start        *token.Token
	CollectEntry *token.Token // collect entry token ','.
	Key          MapKeyNode
	Value        Node
	// LineComment is the comment written on the entry's own ':' line, where
	// that line carries nothing else: "? k" over ": # c".
	//
	// In the short form, "a: # c" over "  v", the comment is on the key's line and the value node holds it.
	// In the long form, the ':' has a line of its own.
	// A comment there cannot go on the value,
	// where it would become a head comment and collide with one written under the ':'.
	// It cannot go on BaseNode.Comment either, where it would collide with one written above the '?'.
	//
	// [SequenceEntryNode] does the reverse:
	// it names HeadComment and reads its line comment through the inherited accessor.
	// This type names LineComment and reads its head comment through BaseNode.Comment.
	LineComment *CommentGroupNode
	FootComment *CommentGroupNode
	IsFlowStyle bool
}

// Replace sets value as the entry's value. It returns nil.
func (n *MappingValueNode) Replace(value Node) error {
	n.Value = value
	return nil
}

// Type returns [MappingValueType].
func (n *MappingValueNode) Type() NodeType { return MappingValueType }

// GetToken returns n.Start, the ":".
func (n *MappingValueNode) GetToken() *token.Token {
	return n.Start
}

// SetIsFlowStyle sets IsFlowStyle on n and on every collection in its value, under an anchor or a tag too.
func (n *MappingValueNode) SetIsFlowStyle(isFlow bool) {
	n.IsFlowStyle = isFlow
	setFlowStyle(n.Value, isFlow)
}

// setFlowStyle sets the flow style of the collection n, or of the collection under n's anchor and tag.
func setFlowStyle(n Node, isFlow bool) {
	switch node := n.(type) {
	case *MappingNode:
		node.SetIsFlowStyle(isFlow)
	case *MappingValueNode:
		node.SetIsFlowStyle(isFlow)
	case *SequenceNode:
		node.SetIsFlowStyle(isFlow)
	case *AnchorNode:
		setFlowStyle(node.Value, isFlow)
	case *TagNode:
		setFlowStyle(node.Value, isFlow)
	}
}

// String returns the entry as text: key, ":" and value.
func (n *MappingValueNode) String() string {
	return defaultRenderer.String(n)
}

// MapRange yields the key and the value of n, as its only entry.
func (n *MappingValueNode) MapRange() iter.Seq2[MapKeyNode, Node] {
	return func(yield func(MapKeyNode, Node) bool) {
		yield(n.Key, n.Value)
	}
}

// Entries yields n, as its only entry.
func (n *MappingValueNode) Entries() iter.Seq[*MappingValueNode] {
	return func(yield func(*MappingValueNode) bool) {
		yield(n)
	}
}

// Len returns 1: n is a single entry.
func (n *MappingValueNode) Len() int {
	return 1
}
