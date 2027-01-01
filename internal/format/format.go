// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package format

import (
	"github.com/go-openapi/go-yaml/ast"
)

// NodeWithResolvedAlias writes n as YAML, and replaces every alias with the node its anchor names.
// Pass the anchors collected so far as anchorNodeMap.
//
// The decoder calls it to build the bytes that a custom UnmarshalYAML or UnmarshalText receives.
// The unmarshaler parses those bytes again, so they must read back as the same node.
// They do not match the source:
// an unmarshaler has no anchor map to look up "*a1" in, so the function writes an alias as its value.
//
// The layout is the renderer's and not the document's.
// A block sequence under a key is at the key's own indentation, whatever the source has,
// and the text is indented from the node and not from its column in the document.
// Reproducing the source byte for byte would need the source kept alongside the tree.
func NodeWithResolvedAlias(n ast.Node, anchorNodeMap map[string]ast.Node) string {
	text := ast.NewRenderer(ast.WithAliasTargets(anchorNodeMap)).String(n)

	// The renderer does not write the break that ends a node, because a nested node is followed by other text.
	// A caller that uses the text alone must add it, as ast.File does between documents.
	// Without it a block scalar loses its last line break: "|" then "  a" reads back as "a" where the node holds "a\n".
	//
	// Add the break whatever the text already ends with, because "|+" keeps every break.
	// "a\n\n\n" renders as "|+", "  a" and one blank line, and would read back one break short without this one.
	//
	// Add it to a block scalar only.
	// On every node, it would pass "9\n" to an unmarshaler that calls strconv.Atoi,
	// and "\"bar\"\n" to one that compares the text with an expected value.
	if _, block := n.(*ast.LiteralNode); block && text != "" {
		text += "\n"
	}

	return text
}
