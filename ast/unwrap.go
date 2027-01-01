// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

// Unwrap follows n through anchors, tags, the "?" of an explicit key and aliases, and returns the node it reaches.
// It returns nil when the chain ends with no node: "&a" alone, "? " alone, or an alias with no target.
//
// Use it to ask what kind of node a property names: "&a !!map {k: v}" unwraps to the mapping.
// Unwrap drops the tag, so call [TagNode.Resolve] first if you need its type.
//
// A chain longer than 64 properties and aliases returns nil. An alias is followed, so a chain can be a cycle:
// "&a *a" names itself.
func Unwrap(n Node) Node {
	for range maxUnwrapDepth {
		switch nn := n.(type) {
		case *AnchorNode:
			n = nn.Value
		case *TagNode:
			n = nn.Value
		case *MappingKeyNode:
			n = nn.Value
		case *AliasNode:
			n = nn.Target
		case nil:
			return nil
		default:
			return n
		}
	}

	return nil
}

// maxUnwrapDepth bounds Unwrap.
const maxUnwrapDepth = 64
