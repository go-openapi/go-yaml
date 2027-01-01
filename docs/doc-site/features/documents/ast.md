---
title: The syntax tree
weight: 20
description: |
  Node types, walking a tree, finding a node, changing one, and writing the
  document back.
---

## Editing a document, end to end

Parse, find the node, replace it, write it out:

```go
src := []byte("# service\nname: pet-store\nversion: 1.2.3   # bump me\nports:\n  - 80\n  - 443\n")

f, err := parser.ParseBytes(src, parser.WithComments())
if err != nil {
	// ...
}

p, err := expressions.PathString("$.version")
if err != nil {
	// ...
}
n, err := p.FilterNode(f.Docs[0].Body)   // "1.2.3 # bump me", String, at 3:10

newVal := ast.String(token.New("2.0.0", "2.0.0", n.GetToken().Position))
if err := p.ReplaceWithNode(f, newVal); err != nil {
	// ...
}

fmt.Print(f)
```

```yaml
# service
name: pet-store
version: 2.0.0
ports:
- 80
- 443
```

{{% callout style="warning" title="The layout is the renderer's, not the document's" %}}
Compare that output with the input. Three things changed besides the value:

- `ports:` had its entries indented two spaces; they are now at column 0
- `version: 1.2.3   # bump me` had three spaces before its comment
- `# bump me` is gone, because it belonged to the node that was replaced

The renderer computes the indentation from the depth of each node in the tree. It
does not use the positions in the source, because an edit makes them wrong. So it
lays out the whole document again, and not only the line you changed.

To keep the rest of the file as it was written, render it with
[`VerbatimFile`](#writing-a-document-back-as-it-was).
{{% /callout %}}

## The node types

Every node implements `ast.Node`, with `String`, `GetToken`, `Type`, `GetComment`
and `GetPath`. The types fall into five families:

| family | types |
|---|---|
| scalars | `StringNode`, `IntegerNode`, `FloatNode`, `BoolNode`, `NullNode`, `InfinityNode`, `NanNode`, `LiteralNode` |
| collections | `MappingNode`, `MappingValueNode`, `SequenceNode`, `SequenceEntryNode` |
| keys | `MappingKeyNode` (an explicit `?` key), `MergeKeyNode` |
| references | `AnchorNode`, `AliasNode` |
| structure | `DocumentNode`, `DirectiveNode`, `TagNode`, `CommentNode`, `CommentGroupNode` |

Three interfaces group some of these types: `ScalarNode`, `MapNode` and `MapKeyNode`.
A `MappingNode` holds `Values []*MappingValueNode`, in document
order, each with a `Key` and a `Value`.

A `MapNode` ranges over its entries with `MapRange` (key and value) or
`Entries` (each `*MappingValueNode`), and `Len` counts them. A `SequenceNode`
does the same with `ArrayRange` and `Len`:

```go
for key, value := range mapping.MapRange() { ... }
for value := range sequence.ArrayRange() { ... }
```

## Walking

```go
ast.Walk(visitor, node)     // visitor.Visit(n) returns the visitor for the children
ast.Filter(typ, node)       // every node of one type, under node
ast.FilterFile(typ, file)   // the same, over every document
ast.Parent(root, child)     // the node that holds child
```

{{% callout style="warning" title="Do not keep a node pointer after a walk" %}}
`parser.Parser.Walk` reuses the memory of its nodes. A pointer you keep after the
visitor has left the node, `AliasNode.Target` included, can point to another part
of the document. Copy what you need, or copy the node with `ast.Clone`.
{{% /callout %}}

## Rendering

`Node.String()` and `File.String()` render with the defaults.
`ast.NewRenderer` configures it:

```go
var buf bytes.Buffer
r := ast.NewRenderer(ast.WithComments(true), ast.WithIndent(4))
if err := r.Render(&buf, f.Docs[0].Body); err != nil {
	// ...
}
```

The options are `WithComments`, `WithIndent`, `WithIndentSequence`,
`WithAliasTargets` and `WithLayout`. The encoder uses the same renderer, so
encoding a value and rendering its tree give the same text.

`WithLayout` rewrites the punctuation and indentation of every node:

| layout | output |
|---|---|
| `LayoutDefault` | each collection in the style it was parsed or built in |
| `LayoutBlock` | every non-empty collection in block style; see [Turn flow collections into blocks](../../../examples/documents/block-layout/) |
| `LayoutKYAML` | KYAML, the subset of YAML that `kubectl get -o kyaml` writes; see [Write KYAML](../../../examples/encoding/kyaml/) |
| `LayoutKYAMLCompact` | KYAML on one line, without comments |

A layout applies to `Render` and `RenderFile`. The KYAML layouts return
`ast.ErrKYAML` for a tree KYAML cannot hold. `Verbatim` and `VerbatimFile` copy
the source, and return `ast.ErrVerbatimLayout` under any layout but
`LayoutDefault`.

## Sorting and expanding

Three functions edit a tree in place, before it is rendered. Call them on a
`Clone` to keep the parsed tree as it was.

| function | edit |
|---|---|
| `SortKeys(n)` | sorts every mapping under `n` by key; comments move with their entries, and an alias that sorts above its anchor changes places with it. See [Sort a document's keys](../../../examples/documents/sort-keys/). |
| `ExpandAliases(n)` | replaces every alias with a copy of the node it names, and removes the anchors. |
| `FoldMerges(n)` | replaces each `<<` entry that merges with the entries it brings in, after the mapping's own. |

`ExpandAliases` returns `ErrAliasBudget` when the aliases of a document copy too
much, and `FoldMerges` when its merges do. Both return `ErrAliasCycle` for a node
that holds an alias to itself. See [Expand aliases and merges](../../../examples/documents/expand/).

## Writing a document back as it was

Give the renderer the source with `ast.WithSource`, and `Renderer.VerbatimFile`
copies every byte the tree did not change. `Renderer.Verbatim` does the same for
one node. On the edit above:

```go
r := ast.NewRenderer(ast.WithSource(src))
if err := r.VerbatimFile(os.Stdout, f); err != nil {
	// ...
}
```

```yaml
# service
name: pet-store
version: 2.0.0
ports:
  - 80
  - 443
```

The `ports:` entries keep their indentation. `# bump me` and the three spaces in
front of it are still lost, because they belonged to the replaced node. To keep
the comment, set it on the new node.

The copy runs forward once, in the document's order. A tree whose nodes
are in another order returns `ast.ErrMove`, and removing an entry of a flow
collection returns `ast.ErrRemove`. On an error, part of the document may already
be written, so render into a buffer if you need all or nothing.

## Merging

`ast.Merge` merges one node into another. `ast.MergeOf` reads a
`*MappingValueNode` and reports whether it is a merge and what it merges, as an
`ast.MergeEntry` and an `ast.Verdict`. See
[merge keys](../../values/anchors-and-aliases/) for the rules of each YAML version.

## The size of this package

`ast` exports over 300 functions, methods and types, because each kind of node has
its own type with a full method set. Most programs need `Node`, `MappingNode`, `MappingValueNode`, `SequenceNode`, the scalars, `Walk`
and the renderer. The parser and the encoder use the rest.
