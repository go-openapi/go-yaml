// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/token"
)

// recordKeyOnce records tk among the keys of the mapping being parsed, and notes a repeat on the mapping.
//
// A repeated key does not stop the parse. Section 3.2.1.1 makes the repeat an error,
// but the caller chooses which error to return and whether to stop,
// and a document the parser rejects cannot be linted, rendered or colorized either.
// codec rejects the repeat when it loads the tree.
//
// The parser calls it for every key but a merge key, including a flow entry written as a key with no value:
// "{a, a: 1}" repeats a key, as "{a: 1, a: 2}" does.
//
// Under [WithAllowDuplicateMapKey] the repeat is still recorded,
// and marked [ast.DuplicateKey.Allowed], so a load can find the repeated entries and keep one of them.
func (p *Parser) recordKeyOnce(ctx context, tk *token.Token, name string, kind token.KeyKind) {
	if unnamedKey(name, kind) {
		// mapKeyIdentity returned no name: the key is a collection, or an alias whose anchor recorded no scalar.
		// Recording them here would make all such keys the same key.
		// recordBuiltKeyOnce compares them instead.
		// A quoted "" has the kind token.KeyString and the empty node the name "null", so both are recorded.
		return
	}

	p.keys.RecordOnce(ctx.keyBase, name, kind, tk.Position)
}

// recordMergeKeyOnce records a "<<" as recordKeyOnce records a key.
//
// In an "!!omap" entry, the "<<" is not a key of the ordered map: its value is a source of the entry's key.
// See [key.Ledger.RecordMergeOnce].
func (p *Parser) recordMergeKeyOnce(ctx context, tk *token.Token, name string, kind token.KeyKind) {
	if unnamedKey(name, kind) {
		return
	}

	p.keys.RecordMergeOnce(ctx.keyBase, name, kind, tk.Position)
}

// unnamedKey reports whether mapKeyIdentity returned no name for a key: "" under [token.KeyOther].
func unnamedKey(name string, kind token.KeyKind) bool {
	return name == "" && kind == token.KeyOther
}

// recordBuiltKeyOnce records a key that no single token names, such as a collection, and notes a repeat on the mapping.
//
// Section 3.2.1.1 makes two keys equal when they resolve to the same node, so "[a]" and "[ a ]" are one key.
// recordKeyOnce records a scalar key as it is read, from its one token.
// recordBuiltKeyOnce records the other keys, which [ast.KeyIdentityWithAnchors] names from the built node.
//
// [Parser.mappingValue] calls it once the entry and its key are complete.
// Before that, a collection key has no children yet, and a block scalar key has only its header.
//
// The repeat is recorded with its own position and the position of the entry that first wrote the key,
// as for a scalar key.
func (p *Parser) recordBuiltKeyOnce(key ast.MapKeyNode) {
	if !p.keys.InMapping() || key == nil {
		return
	}
	if name, kind := p.mapKeyIdentity(key); !unnamedKey(name, kind) {
		// recordKeyOnce recorded this key as it was read.
		return
	}

	identity := p.builtKeyIdentity(key)
	if ast.Unnamed(identity) {
		// Nothing to compare.
		return
	}
	tk := key.GetToken()
	if tk == nil {
		return
	}

	p.keys.RecordBuilt(identity, func() string { return keyDisplayName(key) }, tk.Position)
}

// keepsNothing reports whether a walk may reuse the cells of the nodes it has just read.
//
// It returns false inside a key and inside an anchor, because the parser reads those nodes a second time:
// a key to name it by its content, and an anchored node for its aliases, through [ast.AliasNode.Target].
// It also returns false inside a node for which the visitor returned [ErrKeepNode],
// since the visitor receives it whole.
//
// Keeping an anchor's nodes keeps no extra tokens:
// closeAnchor already saves the anchor's tokens until the document ends.
func (p *Parser) keepsNothing() bool {
	return !p.descent.readingAKey() && !p.anchors.reading() && (p.walk == nil || !p.walk.keeping)
}

// builtKeyIdentity returns the identity of a key that no single token names.
//
// It names an alias from the identity its anchor recorded, and not through [ast.AliasNode.Target].
// Section 3.2.1.1 makes "&a [1]" and a later "*a" one key,
// because an alias refers to the anchored node and not to a copy.
// On a walk, the anchored node is already cleared when the alias is read.
// It names every other key from the key node itself.
func (p *Parser) builtKeyIdentity(key ast.MapKeyNode) string {
	n := ast.Node(key)
	if explicit, isExplicit := n.(*ast.MappingKeyNode); isExplicit {
		n = explicit.Value
	}
	if alias, isAlias := n.(*ast.AliasNode); isAlias {
		return p.anchors.identity(anchorNameOf(alias.Value)).identity
	}

	return ast.KeyIdentityWithAnchors(key, p.anchors.identityOf)
}

// keyDisplayName returns the text an error shows for a key that no single token names.
//
// It renders the node, because "[a]" reads well in an error where the identity "seq(string/a)" does not.
// It drops an explicit "?" and joins the lines with a space, so a key written over three lines fits on one line.
func keyDisplayName(n ast.Node) string {
	if key, explicit := n.(*ast.MappingKeyNode); explicit {
		n = key.Value
	}
	if n == nil {
		return ""
	}

	return strings.Join(strings.Fields(n.String()), " ")
}

// isScalarKeyToken reports whether tk is a key token at the start of its entry.
// The column of the next token can then be compared with its own.
//
// It returns true for a plain or quoted key, and for the implicit null of a key left out:
// implicitNullKeyToken copies the position of the ':', and the entry begins at the ':'.
// Without it ":\n1\n" would read as {null: 1}, although "k:\n1\n",
// the same document with the key written out, is rejected.
func isScalarKeyToken(tk *token.Token) bool {
	switch tk.Type {
	case token.StringType, token.SingleQuoteType, token.DoubleQuoteType, token.ImplicitNullType:
		return true
	default:
		return false
	}
}

// mapKeyText returns the text of the key as written in the document.
//
// A path uses that text: "$.0x10" finds the entry written "0x10:", whatever the number resolves to.
// To compare keys, use mapKeyIdentity.
func (p *Parser) mapKeyText(n ast.Node) string {
	if n == nil {
		return ""
	}

	switch nn := n.(type) {
	case *ast.MappingKeyNode:
		return p.mapKeyText(nn.Value)
	case *ast.TagNode:
		return p.mapKeyText(nn.Value)
	case *ast.AnchorNode:
		return p.mapKeyText(nn.Value)
	case *ast.AliasNode:
		return ""
	}

	return n.GetToken().Value
}

// mapKeyIdentity returns the name and the kind of a key, for the duplicate check.
//
// It calls [ast.ComparedKeyName], so the duplicate check names a key by the same rule as [ast.KeyName].
// aliasKeyIdentity names an alias.
//
// A collection key gets no name here:
// its first token would name every sequence key "[" and every block mapping key ":".
// recordBuiltKeyOnce checks it by its identity once its entry is complete,
// since a collection holds nothing while its entry is being read.
func (p *Parser) mapKeyIdentity(n ast.Node) (string, token.KeyKind) {
	name, kind, named := ast.ComparedKeyName(n, p.aliasKeyIdentity)
	if !named {
		return "", token.KeyOther
	}

	return name, kind
}

// aliasKeyIdentity returns the name of the anchored node for an alias key (section 3.2.2.2).
//
// keepAnchorIdentity recorded that node while it was whole; on a walk AliasNode.Target now points at a reused cell.
// A scalar anchor is named here, so "{&a x: 1, *a : 2}" is one key written twice.
// A collection anchor returns no name, and builtKeyIdentity checks it once its entry is built.
func (p *Parser) aliasKeyIdentity(a *ast.AliasNode) (string, token.KeyKind, bool) {
	at := p.anchors.identity(anchorNameOf(a.Value))

	return at.text, at.kind, true
}

// oneEntryKeyIdentity returns the identity of the key of a one-entry mapping, as mapKeyIdentity gives it.
//
// It skips the tags and anchors on the mapping, and returns no name for any other node.
func (p *Parser) oneEntryKeyIdentity(n ast.Node) (string, token.KeyKind) {
	for {
		switch nn := n.(type) {
		case *ast.TagNode:
			n = nn.Value
		case *ast.AnchorNode:
			n = nn.Value
		case *ast.MappingNode:
			if len(nn.Values) != 1 || nn.Values[0].Key.IsMergeKey() {
				// A "<<" is not a key here: the mapping's key comes from the mapping it merges.
				return "", token.KeyOther
			}

			return p.mapKeyIdentity(nn.Values[0].Key)
		case *ast.MappingValueNode:
			if nn.Key.IsMergeKey() {
				return "", token.KeyOther
			}

			return p.mapKeyIdentity(nn.Key)
		default:
			return "", token.KeyOther
		}
	}
}

// recordAliasEntry records the key of an "!!omap" entry written as an alias to a one-entry mapping.
//
// The entry opens no mapping, so no key is recorded for it as it is read:
// under "m: &m {x: 2}", the entries of "!!omap [{x: 1}, *m]" write x twice.
// keepAnchorIdentity named the key while the anchored mapping was whole; on a walk AliasNode.Target is a reused cell.
func (p *Parser) recordAliasEntry(value ast.Node) {
	alias, isAlias := value.(*ast.AliasNode)
	if !isAlias {
		return
	}
	at := p.anchors.identity(anchorNameOf(alias.Value))
	if unnamedKey(at.entryText, at.entryKind) {
		return
	}
	p.keys.RecordEntry(at.entryText, at.entryKind, alias.GetToken().Position)
}
