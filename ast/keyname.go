// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"strconv"
	"time"

	"github.com/go-openapi/go-yaml/token"
)

// KeyName returns the name that identifies a mapping key, and the type the key resolved to.
//
// Use it to tell whether two keys are the same key.
// Two keys with one name are one key, which YAML 1.2.2 section 3.2.1.1 makes an error.
// The name is not the text a key is written with:
// for that, call the node's String, or build a [Renderer] with [NewRenderer].
//
// Its callers use the name in different ways:
//
//   - the parser's duplicate check reads [ComparedKeyName], which passes this name through [CanonicalKeyName].
//     The two differ only for a timestamp, which compares as its instant in UTC;
//   - codec names a Go map entry or a JSON member by this name, so a timestamp key keeps the zone the document wrote;
//   - [KeyIdentity] names the collections, which KeyName leaves unnamed.
//
// [token.KeyName] names a scalar from its text and type:
// "7" and "007" are one integer, "1" and "1.0" an integer and a float.
// This function goes from the key's node to that scalar, then applies the rule.
//
// An explicit "?" and an anchor carry no type, so KeyName skips them.
// A tag sets the type, so KeyName resolves it: "!!float 1" is the float 1.0 and is named "1.0".
// A block scalar is a string, named by its content and not by its "|-" header.
// An alias takes the name of the node [AliasNode.Target] points to.
//
// KeyName returns "" and [token.KeyOther] for a key with no name, such as a sequence or a mapping.
// Compare those with [KeyIdentity].
//
// Call KeyName instead of reading the key's token.
// A reader that skips the tag names "!!float 1.0" as "1", like the integer key,
// and one of the two entries replaces the other.
func KeyName(n Node) (string, token.KeyKind) {
	name, kind, named := ScalarKeyName(n, aliasTarget)
	if !named {
		return "", token.KeyOther
	}

	return name, kind
}

// aliasTarget names an alias as the node [AliasNode.Target] points to (YAML 1.2.2 section 3.2.2.2).
// Reading Target is safe on a walk as on a tree,
// because [Arena.Commit] keeps the cells of an anchored node until the end of the document.
// Without Commit, Target would read another part of the document.
//
// It names a scalar target in constant time and returns false for a collection,
// so an alias graph cannot make it expand.
// It passes no alias function for the target, because an anchored node is never an alias.
func aliasTarget(a *AliasNode) (string, token.KeyKind, bool) {
	return scalarKeyNameAt(a.Target, 1, nil)
}

// KeyAlias returns the name and the type of the key an alias refers to, and false when it cannot resolve the alias.
//
// Each reader resolves an alias its own way.
// [KeyName] reads [AliasNode.Target].
// The parser reads the identities its anchors recorded, which outlive the anchored node in a walk.
type KeyAlias func(*AliasNode) (string, token.KeyKind, bool)

// ScalarKeyName returns the name and the type of a scalar mapping key.
//
// [KeyName], [KeyIdentity] and the parser's duplicate check all call it, so they name a scalar key alike.
//
// The name identifies the key, and is not the text to write it with.
// See [KeyName].
//
// It skips an explicit "?", an anchor, and a tag that names no type.
// A tag that names a type sets the key's type, through [TaggedKeyName].
// It names a quoted key by its text with the escapes resolved, a block scalar by its content,
// and an alias with the alias function, which may be nil.
//
// It reports false for a collection, which [KeyIdentity] names from what it
// holds, and for an alias that the alias function does not resolve.
func ScalarKeyName(n Node, alias KeyAlias) (string, token.KeyKind, bool) {
	return scalarKeyNameAt(n, 0, alias)
}

// ComparedKeyName returns the name [ScalarKeyName] gives a key, in the form of [CanonicalKeyName].
//
// Use it to compare two keys. [KeyName] gives the same string except for a
// timestamp, which this one writes as its instant in UTC.
func ComparedKeyName(n Node, alias KeyAlias) (string, token.KeyKind, bool) {
	name, kind, named := ScalarKeyName(n, alias)
	if !named {
		return "", token.KeyOther, false
	}

	return CanonicalKeyName(name, kind), kind, true
}

// scalarKeyNameAt does the work of [ScalarKeyName] down to maxKeyNameDepth,
// since a tag may cover a node that carries another tag.
func scalarKeyNameAt(n Node, depth int, alias KeyAlias) (string, token.KeyKind, bool) {
	if n == nil || depth > maxKeyNameDepth {
		return "", token.KeyOther, false
	}

	switch nn := n.(type) {
	case *MappingKeyNode:
		return scalarKeyNameAt(nn.Value, depth+1, alias)
	case *AnchorNode:
		return scalarKeyNameAt(nn.Value, depth+1, alias)
	case *TagNode:
		if name, kind, tagged := TaggedKeyName(nn); tagged {
			return name, kind, true
		}

		return scalarKeyNameAt(nn.Value, depth+1, alias)
	case *StringNode:
		// Take the text from the node and the kind KeyString, and not the token's.
		// Value holds a double-quoted key with its escapes resolved.
		// A "<<" that the core schema reads as an ordinary key still has a token of type MergeKey,
		// to which token.KeyName gives the kind KeyOther.
		return nn.Value, token.KeyString, true
	case *LiteralNode:
		if nn.Value == nil {
			return "", token.KeyString, true
		}

		return nn.Value.Value, token.KeyString, true
	case *AliasNode:
		if alias == nil {
			return "", token.KeyOther, false
		}

		return alias(nn)
	case *SequenceNode, *MappingNode, *MappingValueNode:
		return "", token.KeyOther, false
	}

	tk := n.GetToken()
	if tk == nil {
		return "", token.KeyOther, false
	}
	name, kind := token.KeyName(tk.Value, tk.Type)

	return name, kind, true
}

// TaggedKeyName returns the name of a key under a tag that sets its type.
//
// It reports false for any other tag:
// one the schema does not resolve, one naming a kind, such as !!seq or !!map, or one the application declared.
// The caller then names [TagNode.Value].
//
// An empty node is named "" under a tag the schema does not resolve,
// and under a tag that rejects it when parser.WithLaxTags is set:
// "!a : x" and "!!int : x" both name the empty string, as the decoder reads them.
// The parser builds a null for an empty node, so naming [TagNode.Value] there would give "null".
//
// [KeyName], [KeyIdentity] and the parser's duplicate check must agree on a tagged key,
// so all three call TaggedKeyName.
// If one of them named "!!int 0x10" as "0x10"
// where 0x10 alone is named "16", the two keys would pass the duplicate check,
// and the decoder would drop the first value.
func TaggedKeyName(n *TagNode) (string, token.KeyKind, bool) {
	res := n.Resolve()
	if res.Verdict == TagUnresolved && res.Empty {
		return "", token.KeyString, true
	}
	if res.Verdict == TagValueMismatch && res.Lax && res.Empty {
		// parser.WithLaxTags reads "? !!int" as the empty string, the text under the tag. Its node is the null the
		// parser builds, which names "null".
		return res.Text, token.KeyString, true
	}
	if res.Verdict != TagResolved {
		return "", token.KeyOther, false
	}
	switch res.Tag {
	case token.StringTag:
		return res.Text, token.KeyString, true
	case token.NullTag:
		return "null", token.KeyNull, true
	case token.BooleanTag:
		name, kind := token.KeyName(res.Text, token.BoolType)

		return name, kind, true
	case token.IntegerTag:
		name, kind := token.KeyName(res.Text, integerKeyType(res.Text, n.Schema))

		return name, kind, true
	case token.FloatTag:
		if name, ok := wholeFloatKeyName(res.Text, n.Schema); ok {
			return name, token.KeyFloat, true
		}
		name, kind := token.KeyName(res.Text, token.FloatType)

		return name, kind, true
	case token.TimestampTag:
		// The name is in RFC 3339, in the zone the document wrote.
		// ToJSON writes a timestamp the same way, so a string-keyed map and the JSON give the entry the same name.
		// [CanonicalKeyName] converts it to UTC for the comparison.
		stamp, ok := token.ParseTimestamp(res.Text)
		if !ok {
			return "", token.KeyOther, false
		}

		return stamp.Format(time.RFC3339Nano), token.KeyTimestamp, true
	case token.BinaryTag:
		// A binary key has its own kind, so "!!binary AA==" and the string "AA==" are two keys.
		// Naming it as a string would make the pair a repeat, while the decoder keeps a Base64 and a string apart.
		return token.CanonicalBase64(res.Text), token.KeyBinary, true
	default:
		return "", token.KeyOther, false
	}
}

// wholeFloatKeyName names a whole number written under "!!float" by its decimal digits: "!!float 0x10" is 16.0,
// as "16.0" is, and "!!float 017" is 15.0 under YAML 1.1. It reports false for any other text.
//
// Named by its text, "!!float 0x10" beside "16.0" passed the duplicate check, the decoder kept the second value
// alone, and ToJSON wrote the name "16.0" twice in one object. Named through a float64, "!!float 9007199254740993"
// was 9007199254740992.0.
func wholeFloatKeyName(text string, schema token.Schema) (string, bool) {
	base, ok := token.FloatBase(text, schema)
	if !ok || !base.IsInteger() {
		return "", false
	}
	var digits string
	if u, negative, ok := token.ParseWholeNumber(text, base); ok {
		digits = strconv.FormatUint(u, 10)
		if negative {
			digits = "-" + digits
		}
	} else if b, ok := token.ParseBigInteger(text, base); ok {
		digits = b.String()
	} else {
		return "", false
	}

	return token.KeyNameOfDecimal(digits)
}

// CanonicalKeyName returns the name two keys are compared by, given the name
// and kind [KeyName] or [TaggedKeyName] returned.
//
// It differs from the name only for a timestamp, which it writes as its instant
// in UTC: yaml.org/type/timestamp.html gives that as the canonical form, and
// 3.2.1.3 compares scalars by their canonical forms. So "2001-12-14" and
// "2001-12-14 00:00:00" are one key, and so is one instant written at "-05:00"
// and in UTC.
//
// Compared by their text, two spellings of one instant pass the duplicate check,
// and the decoder drops the first value when it decodes both to one time.Time.
// Go's == does not help: it compares a time.Time's *time.Location and not its offset,
// so "+00:00" and "Z" are two keys to a Go map.
func CanonicalKeyName(name string, kind token.KeyKind) string {
	if kind != token.KeyTimestamp {
		return name
	}
	stamp, err := time.Parse(time.RFC3339Nano, name)
	if err != nil {
		return name
	}

	return stamp.UTC().Format(time.RFC3339Nano)
}

// maxKeyNameDepth bounds the descent through the properties written before a key.
const maxKeyNameDepth = 64

// integerKeyType returns the integer type of the digits under an "!!int" tag, which gives their base.
//
// See [token.IntegerBase] for the rule.
// A key that gets here has already resolved as an integer, so IntegerBase always finds a base.
func integerKeyType(text string, schema token.Schema) token.Type {
	typ, _ := token.IntegerBase(text, schema)

	return typ
}
