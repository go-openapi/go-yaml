// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast

import "slices"

// Visitor receives each node [Walk] reaches.
//
// Visit returns the visitor for the node's children: Walk visits each child with it, or skips the children where it is
// nil. Walk makes no call after a node's children, so a visitor learns that a node is done only from the next call.
type Visitor interface {
	Visit(node Node) Visitor
}

// Walk traverses an AST in depth-first order: it calls v.Visit(node), and where the visitor it returns is not
// nil, walks each child of node with that visitor.
//
// Walk skips a nil node and a nil child, so it makes no call for the body of an empty document.
//
// The children include every comment group the node holds:
// the head comment, the line comment, a mapping's or a sequence's foot and start comment,
// a document's start and end comment.
// Walk visits each once, in document order.
// It does not look inside a comment group, and it does not follow [AliasNode.Target].
func Walk(v Visitor, node Node) {
	if node == nil {
		return
	}
	if v = v.Visit(node); v == nil {
		return
	}

	switch n := node.(type) {
	case *CommentGroupNode, *CommentNode:
	case *NullNode:
		walkBase(v, &n.BaseNode)
	case *IntegerNode:
		walkBase(v, &n.BaseNode)
	case *FloatNode:
		walkBase(v, &n.BaseNode)
	case *StringNode:
		walkBase(v, &n.BaseNode)
	case *MergeKeyNode:
		walkBase(v, &n.BaseNode)
	case *BoolNode:
		walkBase(v, &n.BaseNode)
	case *InfinityNode:
		walkBase(v, &n.BaseNode)
	case *NanNode:
		walkBase(v, &n.BaseNode)
	case *LiteralNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Value)
	case *DirectiveNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Name)
		for _, value := range n.Values {
			walkChild(v, value)
		}
	case *TagNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Value)
	case *DocumentNode:
		walkGroups(v, n.StartComment)
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Body)
		walkGroups(v, n.FootComment)
		walkGroups(v, n.EndComment)
	case *MappingNode:
		walkBase(v, &n.BaseNode)
		walkGroups(v, n.StartComment)
		for _, value := range n.Values {
			walkChild(v, value)
		}
		walkGroups(v, n.FootComment)
	case *MappingKeyNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Value)
	case *MappingValueNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Key)
		walkGroups(v, n.LineComment)
		walkChild(v, n.Value)
		walkGroups(v, n.FootComment)
	case *SequenceNode:
		walkBase(v, &n.BaseNode)
		walkGroups(v, n.StartComment)
		for i, value := range n.Values {
			walkSequenceEntry(v, n, i)
			walkChild(v, value)
		}
		walkGroups(v, n.FootComment)
	case *AnchorNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Name)
		walkChild(v, n.Value)
	case *AliasNode:
		walkBase(v, &n.BaseNode)
		walkChild(v, n.Value)
	}
}

// walkChild walks a child the node may leave nil.
func walkChild(v Visitor, child Node) {
	if child == nil {
		return
	}
	Walk(v, child)
}

// walkBase walks the comments every node carries, the one above it first.
func walkBase(v Visitor, base *BaseNode) {
	if base == nil {
		return
	}
	walkGroups(v, base.HeadComment, base.Comment)
}

// walkSequenceEntry walks the comments standing on entry i of a sequence, ahead of its value.
//
// The entry's own node holds its head comment a second time, since the parser hands the one group to both.
func walkSequenceEntry(v Visitor, n *SequenceNode, i int) {
	var head *CommentGroupNode
	if i < len(n.ValueHeadComments) {
		head = n.ValueHeadComments[i]
	}
	var entry *SequenceEntryNode
	if i < len(n.Entries) {
		entry = n.Entries[i]
	}
	if entry == nil {
		walkGroups(v, head)

		return
	}
	walkGroups(v, head, entry.HeadComment, entry.BaseNode.HeadComment, entry.Comment, entry.LineComment)
}

// walkGroups walks each comment group that is set, once, in order.
func walkGroups(v Visitor, groups ...*CommentGroupNode) {
	for i, group := range groups {
		if group == nil || slices.Contains(groups[:i], group) {
			continue
		}
		Walk(v, group)
	}
}

type filterWalker struct {
	typ     NodeType
	results []Node
}

func (v *filterWalker) Visit(n Node) Visitor {
	if v.typ == n.Type() {
		v.results = append(v.results, n)
	}
	return v
}

type parentFinder struct {
	target Node
}

func (f *parentFinder) walk(parent, node Node) Node {
	if f.target == node {
		return parent
	}
	switch n := node.(type) {
	case *CommentNode, *NullNode, *IntegerNode, *FloatNode, *StringNode,
		*MergeKeyNode, *BoolNode, *InfinityNode, *NanNode:
		return nil
	case *LiteralNode:
		return f.walk(node, n.Value)
	case *DirectiveNode:
		if found := f.walk(node, n.Name); found != nil {
			return found
		}
		for _, value := range n.Values {
			if found := f.walk(node, value); found != nil {
				return found
			}
		}
	case *TagNode:
		return f.walk(node, n.Value)
	case *DocumentNode:
		return f.walk(node, n.Body)
	case *MappingNode:
		for _, value := range n.Values {
			if found := f.walk(node, value); found != nil {
				return found
			}
		}
	case *MappingKeyNode:
		return f.walk(node, n.Value)
	case *MappingValueNode:
		if found := f.walk(node, n.Key); found != nil {
			return found
		}
		return f.walk(node, n.Value)
	case *SequenceNode:
		for _, value := range n.Values {
			if found := f.walk(node, value); found != nil {
				return found
			}
		}
	case *AnchorNode:
		if found := f.walk(node, n.Name); found != nil {
			return found
		}
		return f.walk(node, n.Value)
	case *AliasNode:
		return f.walk(node, n.Value)
	}
	return nil
}

// Parent returns the node under root that holds child, and nil where no node
// under root holds it.
//
// Parent compares pointers, so pass the node itself and not a copy.
// Parent(root, root) returns root.
//
// Use Parent to replace a node found anywhere in the document, such as GitLab CI's "!reference",
// which this package's examples resolve.
// Splicing the referenced part in requires the sequence or the mapping that holds the reference.
//
// Parent searches the tree from root on every call, so resolving N references costs N searches.
// It needs the whole tree, so parse the document with parser.ParseBytes.
// A visitor driven by parser.Walk has no root to search from, because the parse reuses the nodes behind it.
//
// Parent does not search comments, and it searches a [SequenceNode] by its Values and not its Entries.
func Parent(root, child Node) Node {
	finder := &parentFinder{target: child}
	return finder.walk(root, root)
}

// Filter returns a list of nodes that match the given type.
func Filter(typ NodeType, node Node) []Node {
	walker := &filterWalker{typ: typ}
	Walk(walker, node)
	return walker.results
}

// FilterFile returns a list of nodes that match the given type.
func FilterFile(typ NodeType, file *File) []Node {
	walker := &filterWalker{typ: typ, results: []Node{}}
	for _, doc := range file.Docs {
		Walk(walker, doc)
	}

	return walker.results
}
