// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package astutils

import (
	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/token"
)

// RefuseDuplicateKeys returns an error for the first key the parse recorded as repeated on the mapping n.
//
// The parser records repeated keys and rejects none of them,
// so a document that repeats a key can still be read, rendered and linted.
// YAML 1.2.2 section 3.2.1.1 makes a repeat an error, and a loader calls RefuseDuplicateKeys to return it.
//
// parser.WithAllowDuplicateMapKey marks a repeat [ast.DuplicateKey.Allowed].
// RefuseDuplicateKeys returns no error for it, and the loader keeps one of the entries.
//
// A parse under parser.WithJSONCompatible records one more kind of pair:
// two keys that YAML tells apart and JSON does not, such as "1" and "\"1\"".
// The error for such a pair is ErrNotJSON, because the two keys are not a repeat.
func RefuseDuplicateKeys(n ast.Node) error { return RefuseRepeats(n, false) }

// RefuseRepeats returns an error for the first key the parse recorded as repeated on the mapping n.
// Set byName for a reader that keys its entries by name, and clear it for one that keys them by value.
//
// A reader keyed by name is a struct, a map[string]T, an inline map, or an any under UseStringKeys.
// It holds one entry for "1" and "\"1\"", although YAML tells the two keys apart.
// RefuseRepeats therefore treats the pair as a repeat: an error by default,
// and under AllowDuplicateMapKey the last of the two is kept.
// A reader keyed by value holds both keys. See [ast.DuplicateKey.Repeats].
func RefuseRepeats(n ast.Node, byName bool) error {
	m, ok := n.(*ast.MappingNode)
	if !ok {
		return nil
	}
	d, refused := ast.FirstRefused(m.Duplicates, byName)
	if !refused {
		return nil
	}

	return yamlerrors.NewDuplicateKeyOf(d, keyTokenAt(m, d))
}

// NewAllowedRepeat reports whether node recorded a repeat since its reader last looked, and the parser allowed it.
//
// seen holds the count of repeats the reader last saw. NewAllowedRepeat updates it to node's current count.
//
// A converter writing JSON calls it when an entry's value begins.
// The parser records a key before it passes the key's value, so a repeat is already recorded at that point.
// This holds even for a key under an anchor, a tag or a "?", which the parser passes before it names the key.
//
// A collection key is the exception: the parser names it only once the entry is built, after the value.
// Its repeat would show at the next entry, and the converter would drop that entry instead.
// This does not happen here:
// both converters parse under parser.WithJSONCompatible, which rejects a sequence or a mapping as a key.
func NewAllowedRepeat(node *ast.MappingNode, seen *int) bool {
	if node == nil {
		return false
	}
	n := len(node.Duplicates)
	if n == *seen {
		return false
	}
	*seen = n

	return node.Duplicates[n-1].Allowed
}

// RefuseOrderedMapDuplicates returns an error for the first key the parse recorded
// as repeated across the entries of an "!!omap", as [RefuseDuplicateKeys] does for a mapping.
// seq is the sequence under the tag, and may be nil.
//
// Each entry is a mapping of its own, so the parse records a repeat across entries on the sequence.
//
// Two keys that share only a name, such as 1 and "1", are not a repeat, whatever the parser options.
// JSON writes an "!!omap" as an array of one-member objects, so the two names are never in one JSON object.
func RefuseOrderedMapDuplicates(seq *ast.SequenceNode) error {
	if seq == nil {
		return nil
	}
	for _, d := range seq.Duplicates {
		if d.NameOnly || d.Allowed {
			continue
		}

		// A walk passes the sequence without its entries, so the key's token is not available.
		// See keyTokenAt.
		return yamlerrors.NewDuplicateKeyOf(d, token.New(d.Name, d.Name, d.At))
	}

	return nil
}

// keyTokenAt returns the token of the repeated key d in the mapping m, for the error to point at.
// It builds a token from the recorded position when m does not hold its entries.
//
// The parse records the position and not the token, because a recorded token would outlive its entry:
// a mapping of 5,000 keys would hold 5,000 tokens spread over the whole document.
func keyTokenAt(m *ast.MappingNode, d ast.DuplicateKey) *token.Token {
	pos := d.At

	for _, v := range m.Values {
		if v == nil || v.Key == nil {
			continue
		}
		if tk := v.Key.GetToken(); tk != nil && tk.Position.Line == pos.Line && tk.Position.Column == pos.Column {
			return tk
		}
	}

	// A walk passes the mapping without its entries, so the key's token is not available.
	// Build one with token.New at the recorded position.
	// A token built as a struct literal has no spans, so its EndLine is 0, and excerpt.Source then prints nothing.
	return token.New(d.Name, d.Name, pos)
}
