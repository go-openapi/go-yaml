// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"fmt"
	"iter"
	"slices"

	"github.com/go-openapi/go-yaml/token"
)

// String renders the entry as a block sequence of one: "- " and its value, with the comment above the entry and the
// one on its "-" line.
func (n *SequenceEntryNode) String() string {
	return defaultRenderer.String(&SequenceNode{
		Start:             n.Start,
		Values:            []Node{n.Value},
		Entries:           []*SequenceEntryNode{n},
		ValueHeadComments: []*CommentGroupNode{n.HeadComment},
	})
}

// SequenceNode is a sequence, block or flow ("[a, b]").
type SequenceNode struct {
	BaseNode

	Start             *token.Token
	End               *token.Token
	IsFlowStyle       bool
	Values            []Node
	ValueHeadComments []*CommentGroupNode
	Entries           []*SequenceEntryNode
	// Commas holds, for a flow sequence, the ',' written before each value, read by index as Values is: nil for the
	// first value and for a value a caller put in, and short of Values where values were appended. The parse fills
	// it with or without [github.com/go-openapi/go-yaml/parser.WithComments], which Entries needs.
	Commas []*token.Token
	// TrailingComma is the ',' after the last value of a flow sequence, as in "[a, ]", or nil.
	TrailingComma *token.Token
	FootComment   *CommentGroupNode
	// StartComment is the comment on the line of the '[', as in "[ # why\n a ]".
	// Comment holds the one after the ']', so a flow sequence written with both keeps both.
	//
	// It is always nil on a block sequence, where a comment after the first '-' belongs to that entry.
	StartComment *CommentGroupNode
	// Duplicates holds the entries of an "!!omap" sequence whose key an earlier entry already wrote, in document order.
	// [DuplicateKey.Index] gives the position of the entry.
	// It is nil for every other sequence.
	//
	// The keys of an ordered map must be unique, as the keys of a mapping must.
	// Each entry is a mapping of its own, so no [MappingNode.Duplicates] records a repeat across entries.
	Duplicates []DuplicateKey
}

// Replace sets the value at idx to value, and returns an error where idx is outside the sequence.
//
// The entry and the head comment above it stay, so the document keeps its layout and its comments.
// Use [Clone] for a value taken from elsewhere in the same document:
// [Renderer.Verbatim] returns [ErrMove] for the value itself.
func (n *SequenceNode) Replace(idx int, value Node) error {
	if idx < 0 || idx >= len(n.Values) {
		return fmt.Errorf(
			"invalid index for sequence: sequence length is %d, but specified %d index",
			len(n.Values), idx,
		)
	}

	n.Values[idx] = value

	return nil
}

// Insert puts values into the sequence before the value at idx, and appends them where idx is len(Values).
// It returns an error where idx is outside [0, len(Values)], and does nothing where no value is passed.
//
// A parsed sequence holds Entries and ValueHeadComments beside Values, with one element per value.
// Insert grows them too, with a nil for each new value, and [Renderer] lays the new values out from the tree.
// Where the parse left them empty, as they are for a sequence built with [Seq], they stay empty.
//
// Pass a [Clone] of a node taken from elsewhere in the document:
// [Renderer.Verbatim] returns [ErrMove] for the node itself.
func (n *SequenceNode) Insert(idx int, values ...Node) error {
	if idx < 0 || idx > len(n.Values) {
		return fmt.Errorf(
			"invalid index for sequence: sequence length is %d, but specified %d index",
			len(n.Values), idx,
		)
	}
	if len(values) == 0 {
		return nil
	}

	n.Values = slices.Insert(n.Values, idx, values...)
	n.Entries = insertBeside(n.Entries, idx, len(values))
	n.Commas = insertBeside(n.Commas, idx, len(values))
	n.ValueHeadComments = insertBeside(n.ValueHeadComments, idx, len(values))

	return nil
}

// Remove removes the value at idx from the sequence, and returns an error where idx is outside it.
//
// Its entry and the head comment above it go too.
// To splice, put the new values in at idx with [SequenceNode.Insert], then remove the old one from idx+len(values).
func (n *SequenceNode) Remove(idx int) error {
	if idx < 0 || idx >= len(n.Values) {
		return fmt.Errorf(
			"invalid index for sequence: sequence length is %d, but specified %d index",
			len(n.Values), idx,
		)
	}

	n.Values = slices.Delete(n.Values, idx, idx+1)
	n.Entries = removeBeside(n.Entries, idx)
	n.Commas = removeBeside(n.Commas, idx)
	n.ValueHeadComments = removeBeside(n.ValueHeadComments, idx)

	return nil
}

// insertBeside opens count nil cells at idx in a slice held index-parallel with
// [SequenceNode.Values], so that an insert does not move the entries and head
// comments of the values standing after it.
//
// A slice the parse left empty stays empty: a sequence written without comments
// has no ValueHeadComments, and one built by [Seq] has no Entries either.
func insertBeside[T any](beside []T, idx, count int) []T {
	if len(beside) == 0 {
		return beside
	}

	return slices.Insert(beside, min(idx, len(beside)), make([]T, count)...)
}

// removeBeside closes the cell at idx in a slice held index-parallel with
// [SequenceNode.Values], so that a removal does not move the entries and head
// comments of the values standing after it.
func removeBeside[T any](beside []T, idx int) []T {
	if idx >= len(beside) {
		return beside
	}

	return slices.Delete(beside, idx, idx+1)
}

// Merge appends the values of target to n.
//
// The head comments of target go with its values.
// When only one side has head comments, the other side's values get none.
func (n *SequenceNode) Merge(target *SequenceNode) {
	if len(n.ValueHeadComments) != 0 || len(target.ValueHeadComments) != 0 {
		n.ValueHeadComments = withLength(n.ValueHeadComments, len(n.Values))
		n.ValueHeadComments = append(n.ValueHeadComments, withLength(target.ValueHeadComments, len(target.Values))...)
	}
	n.Values = append(n.Values, target.Values...)
}

// withLength returns comments cut or padded with nil to hold one cell per value.
func withLength(comments []*CommentGroupNode, values int) []*CommentGroupNode {
	if len(comments) >= values {
		return comments[:values:values]
	}

	return append(slices.Clip(comments), make([]*CommentGroupNode, values-len(comments))...)
}

// SetIsFlowStyle sets IsFlowStyle on n and on every collection under it, under an anchor or a tag too.
func (n *SequenceNode) SetIsFlowStyle(isFlow bool) {
	n.IsFlowStyle = isFlow
	for _, value := range n.Values {
		setFlowStyle(value, isFlow)
	}
}

// Type returns [SequenceType].
func (n *SequenceNode) Type() NodeType { return SequenceType }

// GetToken returns n.Start: "[" for a flow sequence, the first "-" for a block one.
func (n *SequenceNode) GetToken() *token.Token {
	return n.Start
}

// IsMergeKey returns false: "<<" is a scalar, and a collection is never a merge key.
func (n *SequenceNode) IsMergeKey() bool { return false }

// String renders the sequence to text.
func (n *SequenceNode) String() string {
	return defaultRenderer.String(n)
}

// ArrayRange yields each value of n, in order.
func (n *SequenceNode) ArrayRange() iter.Seq[Node] {
	return slices.Values(n.Values)
}

// Len returns the number of values of n.
func (n *SequenceNode) Len() int {
	return len(n.Values)
}

// stringWithoutComment renders the sequence for use as a key. SequenceNode
// renders without comments already, so this is String.
func (n *SequenceNode) stringWithoutComment() string {
	return bareRenderer.String(n)
}

// SequenceEntryNode is one entry of a block sequence: its "-" and the value after it.
type SequenceEntryNode struct {
	BaseNode

	HeadComment *CommentGroupNode // head comment.
	LineComment *CommentGroupNode // line comment e.g.) - # comment.
	Start       *token.Token      // entry token.
	Value       Node              // value node.
}

// GetToken returns n.Start, the "-".
func (n *SequenceEntryNode) GetToken() *token.Token {
	return n.Start
}

// Type returns [SequenceEntryType].
func (n *SequenceEntryNode) Type() NodeType {
	return SequenceEntryType
}

// SetComment sets the comment on the "-" line. It returns nil.
func (n *SequenceEntryNode) SetComment(cm *CommentGroupNode) error {
	n.LineComment = cm
	return nil
}

// GetComment returns the comment on the "-" line.
func (n *SequenceEntryNode) GetComment() *CommentGroupNode {
	return n.LineComment
}

func (n *SequenceEntryNode) clearComment() { n.LineComment = nil }

// SequenceMergeValueNode ranges over the mappings of a merge sequence ("<<: [*a, *b]") as one [MapNode].
type SequenceMergeValueNode struct {
	values []MapNode
}

// MapRange yields the key and the value of each entry of every mapping, in order.
func (n *SequenceMergeValueNode) MapRange() iter.Seq2[MapKeyNode, Node] {
	return keysAndValues(n.Entries())
}

// Entries yields each entry of every mapping, in order.
func (n *SequenceMergeValueNode) Entries() iter.Seq[*MappingValueNode] {
	return func(yield func(*MappingValueNode) bool) {
		for _, value := range n.values {
			for entry := range value.Entries() {
				if !yield(entry) {
					return
				}
			}
		}
	}
}

// Len returns the number of entries of every mapping.
func (n *SequenceMergeValueNode) Len() int {
	total := 0
	for _, value := range n.values {
		total += value.Len()
	}

	return total
}
