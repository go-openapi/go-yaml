// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import "github.com/go-openapi/go-yaml/token"

// AnchorNode is an anchor, "&name", on the node it names.
type AnchorNode struct {
	BaseNode

	Start *token.Token
	Name  Node
	Value Node
}

func (n *AnchorNode) SetName(name string) error {
	if n.Name == nil {
		return ErrInvalidAnchorName
	}
	s, ok := n.Name.(*StringNode)
	if !ok {
		return ErrInvalidAnchorName
	}
	s.Value = name
	return nil
}

// Type returns [AnchorType].
func (n *AnchorNode) Type() NodeType { return AnchorType }

// GetToken returns n.Start, the "&name".
func (n *AnchorNode) GetToken() *token.Token {
	return n.Start
}

func (n *AnchorNode) GetValue() any {
	return n.Value.GetToken().Value
}

// String renders "&name" and the anchored node.
func (n *AnchorNode) String() string {
	return defaultRenderer.String(n)
}

// IsMergeKey returns whether the anchored node is a merge key.
func (n *AnchorNode) IsMergeKey() bool {
	if n.Value == nil {
		return false
	}
	key, ok := n.Value.(MapKeyNode)
	if !ok {
		return false
	}
	return key.IsMergeKey()
}

func (n *AnchorNode) stringWithoutComment() string {
	return bareRenderer.String(n)
}

// AliasNode is an alias, "*name", to an anchored node.
type AliasNode struct {
	BaseNode

	Start *token.Token
	Value Node
	// Target is the node the alias names.
	// The parser sets it as it reads the alias, to the last node declared under that name so far,
	// so two aliases of one name on either side of a redefined anchor have different targets.
	//
	// It is nil for an alias built by hand or by the encoder.
	//
	// Target may point to a node that holds the alias, as in "&x [ *x ]", so guard against cycles when you follow it.
	// [github.com/go-openapi/go-yaml/codec.Decoder] returns an error for a cycle,
	// because it cannot build a Go value from one.
	//
	// [Walk] does not follow Target.
	// The renderer does not either by default, and writes the alias as "*name".
	Target Node
}

func (n *AliasNode) SetName(name string) error {
	if n.Value == nil {
		return ErrInvalidAliasName
	}
	s, ok := n.Value.(*StringNode)
	if !ok {
		return ErrInvalidAliasName
	}
	s.Value = name
	return nil
}

// Type returns [AliasType].
func (n *AliasNode) Type() NodeType { return AliasType }

// GetToken returns n.Start, the "*name".
func (n *AliasNode) GetToken() *token.Token {
	return n.Start
}

func (n *AliasNode) GetValue() any {
	return n.Value.GetToken().Value
}

// String returns "*name".
func (n *AliasNode) String() string {
	return "*" + n.Value.String()
}

// IsMergeKey returns false.
func (n *AliasNode) IsMergeKey() bool {
	return false
}

func (n *AliasNode) stringWithoutComment() string {
	// An alias carries no comment of its own, and it is the '*' that makes it
	// one: dropping it here would write the name as a plain scalar.
	return n.String()
}

// TagNode is a tag, such as "!!str", on the node it types.
type TagNode struct {
	BaseNode

	Start *token.Token
	Value Node
	// URI is the tag this node carries, expanded from the shorthand the
	// document wrote: "!!int" and "!<tag:yaml.org,2002:int>" both give
	// tag:yaml.org,2002:int, and "!thing" gives "!thing", since the primary
	// handle expands to "!". A "%TAG" directive changes what a handle expands
	// to, so read this instead of Start to find which tag the node carries.
	URI string
	// Schema is the document's scalar schema, which sets the spellings the tag's type accepts:
	// "017" is octal under 1.1 and decimal under 1.2, and "0b101" is an integer under 1.1 and no number under 1.2.
	//
	// The scanner has already typed a plain scalar under this schema.
	// It does not type a quoted or a block scalar, so the text of one under a tag is read under Schema.
	// The nodes !!int "017" and !!int 017 then resolve alike, as YAML 1.2.2 section 3.3.2 requires.
	//
	// Each tag carries its schema, so that a subtree can be read without its document.
	Schema token.Schema
	// LaxTags records that the document was read with [github.com/go-openapi/go-yaml/parser.WithLaxTags].
	// A consumer should then read a scalar as text when its tag does not apply to it, instead of returning an error.
	// [TagNode.Resolve] reports it as [Resolution.Lax].
	//
	// Each tag carries the policy, so that a node passed on its own,
	// as to DecodeFromNode or expressions.Path.Read, keeps it.
	LaxTags bool
	// Implicit records that the parse built this tag and the document did not write it.
	//
	// YAML 1.1 resolves a plain scalar to types that the 1.2 core schema leaves out, such as a timestamp.
	// Under a "%YAML 1.1" directive,
	// or [github.com/go-openapi/go-yaml/parser.WithYAMLVersion] at 1.1,
	// "a: 2001-12-14" resolves to tag:yaml.org,2002:timestamp, and the parser adds the tag to record it.
	// Under 1.2 it is a string.
	//
	// A renderer that writes the document back leaves an implicit tag out, and one that writes explicit tags adds it.
	// A consumer that reads types, such as the decoder or ToJSON, reads URI and treats both kinds of tag alike.
	Implicit bool
}

func (n *TagNode) GetValue() any {
	scalar, ok := n.Value.(ScalarNode)
	if !ok {
		return nil
	}
	return scalar.GetValue()
}

// Type returns [TagType].
func (n *TagNode) Type() NodeType { return TagType }

// GetToken returns n.Start, the tag as written.
func (n *TagNode) GetToken() *token.Token {
	return n.Start
}

// String renders the tag and the tagged node.
func (n *TagNode) String() string {
	return defaultRenderer.String(n)
}

// IsMergeKey returns true for "!!merge", and otherwise whether the tagged node is a merge key.
func (n *TagNode) IsMergeKey() bool {
	if name, known := token.ReservedTagOf(n.URI); known && name == token.MergeTag {
		// The tag names the type, and a written tag is not tied to a spec
		// version: "!!merge << : *a" folds under the core schema, where a bare
		// "<<" is an ordinary key. Reading through to the value would ask the
		// wrong question there, since the parser builds a string for the "<<"
		// it did not resolve.
		return true
	}
	if n.Value == nil {
		return false
	}
	key, ok := n.Value.(MapKeyNode)
	if !ok {
		return false
	}
	return key.IsMergeKey()
}

func (n *TagNode) stringWithoutComment() string {
	return bareRenderer.String(n)
}
