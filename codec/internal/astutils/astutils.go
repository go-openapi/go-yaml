// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package astutils

import (
	"fmt"
	"slices"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/token"
)

// CountNodes counts the nodes [ast.Walk] visits under node, comment groups included.
//
// [github.com/go-openapi/go-yaml/codec.Decoder.DecodeFromNode] has no source to measure,
// so it sets its alias budget from this count.
//
// [ast.Walk] visits an alias and its name, and does not follow its target.
// An alias therefore adds the same count, however large the node it names.
func CountNodes(node ast.Node) int {
	var n nodeCount
	ast.Walk(&n, node)

	return int(n)
}

// MapKeyString returns the name of a mapping key, given its node and its decoded value.
//
// It names a scalar with [ast.KeyName], which writes the canonical text of the scalar's type.
// The decoder, UseStringKeys and [github.com/go-openapi/go-yaml/codec.ToJSON] then name an entry the same way.
// Do not use fmt.Sprint on the decoded value:
// it prints a float like an integer, and names "1: a" and "1.0: b" the same.
//
// It names a null key "null", and not the empty string, so "null: a" and "\"\": b" stay two entries.
//
// It returns an error for a collection, as go.yaml.in/yaml/v3 does on every destination.
// Go's printing of the decoded value cannot name one.
// It gives "map[k:v]" for a map and "[{k v}]" for a MapSlice,
// and "? {k: v}" then collides with a literal "map[k:v]" key and loses an entry without an error.
func MapKeyString(node ast.Node, key any) (string, error) {
	if name, kind := ast.KeyName(node); kind != token.KeyOther {
		return name, nil
	}
	if key == nil {
		return "null", nil
	}
	if k, ok := key.(string); ok {
		return k, nil
	}

	return "", yamlerrors.NewUnnamedKey(kindOfKey(node), node.GetToken())
}

// kindOfKey returns the kind of a collection key, for the error message that rejects it.
//
// It reads the node, and not the decoded value.
// A mapping key decodes to a Go map under one option and to a MapSlice under another,
// and a MapSlice would be reported as "a sequence".
func kindOfKey(node ast.Node) string {
	switch ast.Unwrap(node).(type) {
	case *ast.MappingNode, *ast.MappingValueNode:
		return "mapping"
	case *ast.SequenceNode:
		return "sequence"
	default:
		return "collection"
	}
}

// EachEntryOwnFirst calls fn for the mapping's own entries in document order,
// then for each "<<", with merged set to true.
//
// A mapping's own keys take precedence over the merged ones, whether they are written before or after the "<<".
// Reading the own keys first gives them that precedence without a lookup at each key.
// A mapping with no "<<" then never scans a MapSlice.
func EachEntryOwnFirst(n *ast.MappingNode, fn func(value ast.Node, merged bool) error) error {
	for _, pass := range [2]bool{false, true} {
		for _, value := range n.Values {
			if mergeEntry(value) != pass {
				continue
			}
			if err := fn(value, pass); err != nil {
				return err
			}
		}
	}

	return nil
}

// EntriesOf returns the entries of n, in order.
//
// The codec ranges over this slice and not over n's iterators.
// The compiler cannot inline an iterator called through the [ast.MapNode] interface,
// so the loop body would move to the heap with every variable it captures, for each mapping of every document.
// EntriesOf returns the Values of an [ast.MappingNode], and builds a slice only for a merge sequence.
// The ast package has the same function, unexported, for its own loops.
func EntriesOf(n ast.MapNode) []*ast.MappingValueNode {
	switch n := n.(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	default:
		return slices.Collect(n.Entries())
	}
}

// MapEntriesOwnFirst returns the entries of a mapping:
// its own entries, then its "<<" entries, each group in document order.
//
// It gives the order of [EachEntryOwnFirst] for an [ast.MapNode], which it reads through [EntriesOf].
// A reader that sets a field only once then gives an own entry precedence over a merged one.
func MapEntriesOwnFirst(n ast.MapNode) []MapEntry {
	var own, merged []MapEntry

	for _, kv := range EntriesOf(n) {
		entry := MapEntry{Key: kv.Key, Value: kv.Value, KeyValue: kv}
		if key, isKey := entry.Key.(ast.MapKeyNode); isKey && key.IsMergeKey() {
			entry.Merged = true
			merged = append(merged, entry)

			continue
		}
		own = append(own, entry)
	}

	return append(own, merged...)
}

// mergeEntry reports whether a mapping's entry is a "<<".
func mergeEntry(node ast.Node) bool {
	n, ok := node.(*ast.MappingValueNode)

	return ok && n.Key != nil && n.Key.IsMergeKey()
}

// headCommentPath returns the path that keys a head comment on node.
//
// A mapping's own head comment belongs to its first key, and an entry's to its key, as [EachComment] records them.
func headCommentPath(node ast.Node) string {
	switch n := node.(type) {
	case *ast.MappingNode:
		if len(n.Values) != 0 {
			return n.Values[0].Key.GetPath()
		}
	case *ast.MappingValueNode:
		return n.Key.GetPath()
	}

	return node.GetPath()
}

// NotAnOrderedMap returns the syntax error for a node tagged "!!omap" that is not a sequence of one-entry mappings.
func NotAnOrderedMap(node ast.Node) error {
	return yamlerrors.NewSyntax("!!omap names a sequence of one-entry mappings", node.GetToken())
}

// ValidationErrorToken returns the token at which to report a field that failed validation.
//
// It returns a scalar's own token.
// The message already names the field, so the position points at the value.
//
// For a mapping or a sequence, whose first token is inside the value, it returns key when it is not nil:
// the token of the entry's key.
func ValidationErrorToken(value ast.Node, key *token.Token) *token.Token {
	if value.Type() == ast.MappingType || value.Type() == ast.SequenceType {
		if key != nil {
			return key
		}
	}

	return value.GetToken()
}

// StandsOnNothing reports whether a key's wrappers, such as a "?", an anchor or a tag, have no node under them.
func StandsOnNothing(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.MappingKeyNode:
		return n.Value == nil || StandsOnNothing(n.Value)
	case *ast.AnchorNode:
		return n.Value == nil || StandsOnNothing(n.Value)
	case *ast.TagNode:
		return n.Value == nil
	default:
		return node == nil
	}
}

// NodeAt returns the source position of n, or the zero Position when n has no token.
//
// Read the position from the node, because the walk's Cursor has none.
// The position of a block collection differs between its Enter and its Leave:
// the parse moves its token to the ':' it reads.
func NodeAt(n ast.Node) token.Position {
	if n == nil {
		return token.Position{}
	}
	tk := n.GetToken()
	if tk == nil {
		return token.Position{}
	}

	return tk.Position
}

// KeyText returns the JSON member name of a scalar key.
//
// It returns the canonical name from [ast.KeyName]: 4 is "4" and 4.0 is "4.0", so two YAML keys stay two JSON keys.
// A null key is "null".
func KeyText(node ast.Node) string {
	if name, kind := ast.KeyName(node); kind != token.KeyOther {
		return name
	}

	switch t := JSONScalarOf(node).(type) {
	case nil:
		// An empty key is named "null", as JSON writes it.
		// The value converter keeps the entry under that name too.
		return "null"
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

// AnchorName returns the name in n, the name node of an anchor or an alias:
// [ast.AnchorNode.Name] or [ast.AliasNode.Value].
// It returns "" for a nil node.
func AnchorName(n ast.Node) string {
	if n == nil || n.GetToken() == nil {
		return ""
	}

	return n.GetToken().Value
}

// JSONScalarOf returns the Go value a scalar node holds, and nil for any other node.
func JSONScalarOf(n ast.Node) any {
	if s, ok := n.(ast.ScalarNode); ok {
		return s.GetValue()
	}

	return nil
}

// ScalarNumber returns the value of an integer or a float node, and nil for any other node.
func ScalarNumber(node ast.Node) any {
	switch n := node.(type) {
	case *ast.IntegerNode:
		return n.GetValue()
	case *ast.FloatNode:
		return n.GetValue()
	default:
		return nil
	}
}

// nodeCount counts the nodes [ast.Walk] visits.
type nodeCount int

func (c *nodeCount) Visit(node ast.Node) ast.Visitor {
	if node != nil {
		*c++
	}

	return c
}

// MapEntry describes one entry of a mapping.
//
// It holds the entry's Key and Value, and KeyValue, the node of the pair.
// Merged is set when the key is a "<<".
type MapEntry struct {
	Key, Value, KeyValue ast.Node
	Merged               bool
}
