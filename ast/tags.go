// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"encoding/base64"
	"strings"

	"github.com/go-openapi/go-yaml/token"
)

// TagVerdict records whether a tag applies to the node under it.
//
// YAML 1.2.2 section 3.1.2 gives no representation to a node whose tag does not apply,
// and leaves open what a processor returns for it.
// [TagNode.Resolve] gives the verdict and every consumer reads it,
// so the decoder and the JSON converter agree on "!!int abc".
type TagVerdict uint8

const (
	// TagResolved marks a tag naming a type that its node has.
	TagResolved TagVerdict = iota
	// TagUnresolved marks a tag this library does not resolve:
	// a local tag such as "!Ref", a foreign one written "!<tag:example.com,2000:x>",
	// or a "tag:yaml.org,2002:" name the type repository does not define.
	// The node is read by its kind alone, and the application interprets the tag.
	//
	// It is not an error: YAML 1.2.2 section 6.9.1 leaves a local tag to the application.
	TagUnresolved
	// TagValueMismatch marks a tag naming a scalar type, on a scalar whose text does not fit it:
	// "!!bool 7", "!!int abc", "!!timestamp not-a-date".
	TagValueMismatch
	// TagKindMismatch marks a tag naming another kind than the node's:
	// "!!seq 5" tags a scalar as a sequence, "!!str [1, 2]" tags a sequence as a scalar.
	TagKindMismatch
)

func (v TagVerdict) String() string {
	switch v {
	case TagUnresolved:
		return "unresolved"
	case TagValueMismatch:
		return "value mismatch"
	case TagKindMismatch:
		return "kind mismatch"
	default:
		return "resolved"
	}
}

// Resolution holds the result of [TagNode.Resolve] for a tag and the node under it.
type Resolution struct {
	// Tag is the type the tag names. It is "" where Verdict is TagUnresolved.
	Tag token.ReservedTagKeyword
	// Verdict records whether the node under the tag has the type the tag names.
	Verdict TagVerdict
	// Text holds the characters of the scalar under the tag, unconverted: "!!str 0x10" carries "0x10" and not "16".
	// It is "" where the node is not a scalar.
	Text string
	// Schema is the document's scalar schema, from [TagNode.Schema].
	// Read it with [github.com/go-openapi/go-yaml/token.IntegerBase] or [github.com/go-openapi/go-yaml/token.FloatBase]
	// to take Text's digits in the base the document wrote them in:
	// "017" is octal under %YAML 1.1 and decimal without it.
	//
	// Do not read Text under one fixed schema: "!!int 0b101" is 5 under 1.1, and its text is no integer under 1.2.
	Schema token.Schema
	// Lax reports whether the document was read with [github.com/go-openapi/go-yaml/parser.WithLaxTags].
	// On a TagValueMismatch, a consumer can then read Text as a string instead of rejecting the document.
	// A TagKindMismatch is an error either way.
	Lax bool
	// Empty reports whether the tag has no text under it: the document left the
	// node out as in "k: !!str", or wrote an empty scalar. "!!str" and
	// "!!binary" read it as no characters and "!!null" as a null. Under
	// "!!int", "!!float", "!!bool" and "!!timestamp" Verdict is
	// TagValueMismatch, as for "!!int ''".
	//
	// The parser builds a missing node in two ways:
	// handNull builds a null where the document ends,
	// and newTagDefaultScalarValueNode builds an empty scalar or an implicit null elsewhere.
	// Empty covers both.
	Empty bool
}

// Resolve checks the tag against the node under it and returns the result.
//
// Use it to decide whether a tagged node can be loaded, and read [Resolution.Text] for the characters of the scalar.
// Resolve converts nothing.
// The decoder builds a time.Time from the text where the JSON converter writes the text itself,
// and both use the same verdict.
//
// Resolve reads only the node, so it also works on a tree built by hand.
func (n *TagNode) Resolve() Resolution {
	tag, reserved := token.ReservedTagOf(n.URI)
	text, scalar, empty := taggedScalarText(n.Value)
	_, isNull := unwrapAnchor(n.Value).(*NullNode)

	if !reserved {
		return Resolution{Verdict: TagUnresolved, Text: text, Schema: n.Schema, Empty: empty, Lax: n.LaxTags}
	}

	res := Resolution{Tag: tag, Text: text, Schema: n.Schema, Empty: empty, Lax: n.LaxTags}

	if collectionTag(tag) {
		// A collection tag on a scalar does not apply.
		// n.Value is nil when the document wrote no node after the tag, which every tag allows.
		if scalar && !empty && text != "" {
			res.Verdict = TagKindMismatch

			return res
		}
		if !standsOnItsKind(tag, unwrapAnchor(n.Value)) {
			// The tag names one collection kind and the node is the other: "!!map" on a sequence, "!!seq" on a mapping.
			// The check above tests only for a scalar, so without this one "a: !!map [1]" would read as a sequence.
			res.Verdict = TagKindMismatch
		}

		return res
	}

	if !scalar && n.Value != nil {
		res.Verdict = TagKindMismatch

		return res
	}
	if empty || n.Value == nil || text == "" || (isNull && !readsTheText(tag)) {
		// The tag has no value: the document left the node out, wrote an empty scalar, or wrote a null.
		//
		// "!!str" and "!!null" are the exceptions.
		// Every scalar is a string, the four characters of a null included, so "!!str Null" is "Null" and not "".
		// Under "!!null", a null is the tag's value and not a missing one.
		res.Empty = true
		if !readsTheEmptyNode(tag) {
			// YAML 1.2.2 section 7.2 makes the empty node a scalar with no characters,
			// and section 10.3.2 resolves it to a null only under the non-specific "?" tag.
			// An explicit tag skips that resolution, so "k: !!int" is not 0:
			// it is "k: !!int ''", and '' is not an integer.
			res.Verdict = TagValueMismatch
		}

		return res
	}
	if !readsAs(tag, text, n.Schema) {
		res.Verdict = TagValueMismatch
	}

	return res
}

// readsTheText reports whether the tag reads the characters of a null, instead of taking it as a missing value.
//
// "!!str Null" is a string of four characters, and "!!null null" is a null.
// Under any other tag a null is a missing value, and [readsTheEmptyNode] reports whether the tag accepts one:
// "!!binary null" is no bytes and "!!timestamp null" is rejected.
func readsTheText(tag token.ReservedTagKeyword) bool {
	return tag == token.StringTag || tag == token.NullTag
}

// readsTheEmptyNode reports whether the tag reads the empty node into a value.
//
// "!!str" and "!!binary" read it as no characters, and "!!null" as a null.
// "!!int", "!!float", "!!bool" and "!!timestamp" have no value written with no characters,
// so libfyaml, yaml.v3 and HsYAML reject "k: !!int".
// A tag the library does not convert to a value of its own takes the node as it is.
func readsTheEmptyNode(tag token.ReservedTagKeyword) bool {
	switch tag {
	case token.IntegerTag, token.FloatTag, token.BooleanTag, token.TimestampTag:
		return false
	default:
		return true
	}
}

// collectionTag reports whether the tag names a kind, not a scalar type.
func collectionTag(tag token.ReservedTagKeyword) bool {
	switch tag {
	case token.MappingTag, token.SequenceTag, token.SetTag, token.OrderedMapTag, token.MergeTag:
		return true
	default:
		return false
	}
}

// readsAs reports whether text parses as the type tag names.
//
// It checks only that a value parses and returns no value: a consumer that
// needs the value reads it from [Resolution.Text] in whatever shape it needs.
func readsAs(tag token.ReservedTagKeyword, text string, schema token.Schema) bool {
	switch tag {
	case token.StringTag:
		// Every scalar is a string.
		return true
	case token.NullTag:
		return readsAsNull(text)
	case token.BooleanTag:
		return readsAsBool(text)
	case token.IntegerTag:
		return readsAsInteger(text, schema)
	case token.FloatTag:
		return readsAsFloat(text, schema)
	case token.BinaryTag:
		// The binary type allows spaces, tabs and line breaks inside the base64.
		_, err := base64.StdEncoding.DecodeString(token.CanonicalBase64(text))

		return err == nil
	case token.TimestampTag:
		_, ok := token.ParseTimestamp(text)

		return ok
	default:
		// A tag the library names and does not read into a value of its own.
		return true
	}
}

// readsAsNull reports whether text is a null of the core schema.
// "!!null 5" is a mismatch, since a null cannot hold the 5.
func readsAsNull(text string) bool {
	switch text {
	case "", "~", "null", "Null", "NULL":
		return true
	default:
		return false
	}
}

// readsAsBool reports whether either schema reads text as a boolean, in any case.
// The tag already names a boolean, so "!!bool Yes" and "!!bool yEs" both read as true.
func readsAsBool(text string) bool {
	if _, ok := token.ParseBool(text); ok {
		return true
	}
	_, ok := token.ParseBool(strings.ToLower(text))

	return ok
}

// readsAsInteger reports whether schema reads text as an integer, including one too wide for a machine word.
//
// It returns false for a float.
// Truncating "!!int 1.9" to 1 would also accept "!!int .inf" and "!!int .nan", which have no integer to truncate to:
// the Go specification leaves int(v) to the implementation when v is outside the integer range.
// On amd64, int(v) gives -9223372036854775808 for "!!int .inf", "!!int -.inf" and "!!int .nan",
// and zero for "!!int 1e400".
//
// tag:yaml.org,2002:int names the whole numbers, and 1.9 is not one of them, so
// readsAsInteger returns false and the decoder rejects the document. Read such a
// document with parser.WithLaxTags to take the text as a string instead.
func readsAsInteger(text string, schema token.Schema) bool {
	base, ok := token.IntegerBase(text, schema)
	if !ok {
		return false
	}
	return readsAsIntegerAt(text, base)
}

// readsAsIntegerAt reports whether text is an integer in the given base.
func readsAsIntegerAt(text string, base token.Type) bool {
	if _, _, whole := token.ParseWholeNumber(text, base); whole {
		return true
	}
	_, big := token.ParseBigInteger(text, base)

	return big
}

// readsAsFloat reports whether schema reads the text
// as a real number, an infinity or a NaN.
//
// readsAsFloat does not call strconv.ParseFloat, which reads Go's
// floating-point literals: "0x1p-2" is a hexadecimal float in Go and in no YAML
// schema, and "1_0.5" carries digit separators that 1.1 allows and 1.2 does
// not. Under strconv.ParseFloat both would resolve at either version and decode
// to 0.25 and 10.5, where the same scalars untagged read as the strings they
// are.
//
// The base and the separators come from the document's schema, as for an integer: see [token.IntegerBase].
// token.ParseFloat then reads the digits.
// It converts a base-60 number of YAML 1.1 to decimal before it calls strconv, so "!!float 190:20:30.5" is 685230.5.
// token.ParseBigFloat reads a number too large for a float64, so "!!float 1e400" does not become an infinity.
//
// A whole number is a real number, so an integer type is accepted too:
// "!!float 1" is 1.0, and "!!float 017" is 15.0 under 1.1 and 17.0 under 1.2, in the base each schema gives the digits.
func readsAsFloat(text string, schema token.Schema) bool {
	base, ok := token.FloatBase(text, schema)
	if !ok {
		return false
	}

	switch {
	case base == token.InfinityType || base == token.NanType:
		return true
	case base.IsInteger():
		return readsAsIntegerAt(text, base)
	}

	if _, parsed := token.ParseFloat(text, base); parsed {
		return true
	}
	if _, past := token.FloatPastRange(text, base); past {
		return true
	}
	_, big := token.ParseBigFloat(text, base)

	return big
}

// standsOnItsKind reports whether node is a collection of the kind that tag names.
//
// It returns true when the document left the node out, or wrote it empty or null: the tag then gives its own default.
//
// It does not check "!!merge", because the parser accepts that tag only on a merge key.
func standsOnItsKind(tag token.ReservedTagKeyword, node Node) bool {
	if node == nil {
		return true
	}

	switch node.(type) {
	case *NullNode:
		return true
	case *MappingNode, *MappingValueNode:
		return tag != token.SequenceTag && tag != token.OrderedMapTag
	case *SequenceNode:
		return tag != token.MappingTag && tag != token.SetTag
	default:
		return true
	}
}

// unwrapAnchor skips an anchor between a tag and its node: "!!int &c 4" tags the 4.
func unwrapAnchor(n Node) Node {
	if a, ok := n.(*AnchorNode); ok {
		return unwrapAnchor(a.Value)
	}

	return n
}

// taggedScalarText returns the text of a tagged scalar as written, whether the tag is on a scalar,
// and whether the document left the node out.
//
// It skips an anchor between the tag and the scalar: "!!int &c 4" tags the 4.
// A collection, an alias, or a tag with no node is not a scalar.
func taggedScalarText(n Node) (text string, scalar, empty bool) {
	switch v := n.(type) {
	case nil:
		return "", false, true
	case *AnchorNode:
		return taggedScalarText(v.Value)
	case *LiteralNode:
		if v.Value == nil {
			return "", false, false
		}

		return v.Value.Value, true, false
	case *NullNode:
		if tk := v.GetToken(); tk != nil && tk.Type == token.ImplicitNullType {
			// A tag with nothing after it. The parser puts a token reading
			// "null" there: the node resolves to null, but the document wrote
			// nothing.
			return "", true, true
		}
	}

	if !isScalarNode(n) {
		return "", false, false
	}
	if tk := n.GetToken(); tk != nil {
		return tk.Value, true, false
	}

	return "", false, false
}

// isScalarNode reports whether n holds a single value written as text.
//
// Narrower than the ScalarNode interface, which AnchorNode and AliasNode also
// satisfy: an AliasNode's GetValue returns the alias name, an AnchorNode's the
// anchored node's text.
func isScalarNode(n Node) bool {
	switch n.(type) {
	case *NullNode, *BoolNode, *IntegerNode, *FloatNode, *StringNode, *LiteralNode,
		*InfinityNode, *NanNode:
		return true
	default:
		return false
	}
}
