// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import "fmt"

// Verdict classifies a mapping entry whose key is "<<".
//
// Switch on it to handle the three cases apart.
// [MapKeyNode.IsMergeKey] does not separate them: it also returns true for a "<<" whose value is not a mapping.
type Verdict int

const (
	// NotAMerge marks an entry with an ordinary key.
	//
	// The parser decides whether a "<<" merges when it builds the node:
	// a [MergeKeyNode] where the merge resolves, an ordinary key where it does not.
	// The scanner cannot decide it, because a "!!merge" tag may precede the "<<",
	// and a "%TAG" line can redefine the "!!" handle.
	// [MergeOf] reads the type of the node.
	NotAMerge Verdict = iota
	// Folds marks an entry that brings in the mappings of [MergeEntry.Sources], earliest
	// first, and contributes no key of its own.
	Folds
	// Refused marks an entry whose value is neither a mapping nor a sequence of mappings, so it cannot merge.
	// [MergeEntry.Offender] holds the value.
	Refused
)

// MergeEntry records what one "<<" entry contributes to the mapping holding it.
//
// [Merge] is another operation: it merges one tree into another.
type MergeEntry struct {
	// Verdict is one of [NotAMerge], [Folds] and [Refused].
	Verdict Verdict
	// Sources lists the mappings to merge, highest precedence first:
	// an earlier mapping of a "<<" sequence beats a later one.
	// It is nil unless Verdict is [Folds].
	Sources []MapNode
	// Offender is the value a "<<" cannot merge, and is nil unless Verdict is [Refused].
	//
	// It is a node and not an error because each caller writes its own message:
	// the parser gives a position, and the decoder names the Go type it cannot fill.
	// The errors package imports ast, so ast cannot import it.
	Offender Node
}

// MergeOf returns the contribution of a mapping entry to the mapping that holds it.
//
// It accepts every entry, and returns [NotAMerge] for an ordinary key.
// Call it once per entry and switch on the verdict.
//
// It takes no schema, because the parser has already decided which spellings of "<<" merge,
// and built a [MergeKeyNode] or an ordinary key.
//
// MergeOf does not apply precedence.
// A mapping's own keys win over merged ones, so read those first, and add a merged key only where the mapping has none.
// [MergeEntry.Sources] lists the winning mappings first, so keep the first value you read for a key.
func MergeOf(entry *MappingValueNode) MergeEntry {
	if entry == nil || entry.Key == nil || !entry.Key.IsMergeKey() {
		return MergeEntry{Verdict: NotAMerge}
	}

	sources, offender := mergeSources(entry.Value)
	if offender != nil {
		return MergeEntry{Verdict: Refused, Offender: offender}
	}

	return MergeEntry{Verdict: Folds, Sources: sources}
}

// mergeSources are the mappings a "<<" names, earliest first.
//
// The value is a mapping, an alias or an anchor naming one, or a sequence of
// those. mergeSources returns anything else as the offender, as
// go.yaml.in/yaml/v3 v3.0.5 does -- "map merge requires map or sequence of
// maps as the value". libfyaml 1.0.0b1 is inconsistent: in 1.1 mode it accepts
// an empty merge where the mapping ends and rejects the same one where the
// mapping continues.
func mergeSources(value Node) (sources []MapNode, offender Node) {
	switch n := Unwrap(value).(type) {
	case MapNode:
		return []MapNode{n}, nil
	case *SequenceNode:
		out := make([]MapNode, 0, len(n.Values))
		for _, item := range n.Values {
			m, ok := Unwrap(item).(MapNode)
			if !ok {
				return nil, item
			}
			out = append(out, m)
		}

		return out, nil
	default:
		return nil, value
	}
}

type InvalidMergeTypeError struct {
	dst Node
	src Node
}

func (e *InvalidMergeTypeError) Error() string {
	return fmt.Sprintf("cannot merge %s into %s", e.src.Type(), e.dst.Type())
}

// Merge merge document, map, sequence node.
func Merge(dst Node, src Node) error {
	if doc, ok := src.(*DocumentNode); ok {
		src = doc.Body
	}
	err := &InvalidMergeTypeError{dst: dst, src: src}
	switch dst.Type() {
	case DocumentType:
		node, _ := dst.(*DocumentNode)
		return Merge(node.Body, src)
	case MappingType:
		node, _ := dst.(*MappingNode)
		target, ok := src.(*MappingNode)
		if !ok {
			return err
		}
		node.Merge(target)
		return nil
	case SequenceType:
		node, _ := dst.(*SequenceNode)
		target, ok := src.(*SequenceNode)
		if !ok {
			return err
		}
		node.Merge(target)
		return nil
	default:
		// nothing to do
	}
	return err
}
