---
title: Comments
weight: 60
description: |
  Reading a document's comments and writing them back, through a map keyed by
  path.
---

## Round trip

Ask the decoder to fill a `CommentMap`, then pass the same map to the encoder:

```go
cm := codec.CommentMap{}

var v map[string]any
if err := codec.Unmarshal(src, &v, codec.CommentToMap(cm)); err != nil {
	// ...
}

out, err := codec.Marshal(v, codec.WithComment(cm))
```

Given

```yaml
# head of doc
name: x   # line on name
# head of ports
ports:
  - 80
```

the map holds

```
$.name    Head  [" head of doc"]
$.name    Line  [" line on name"]
$.ports   Head  [" head of ports"]
```

and the re-encode writes all three back.

## Keys and entries

A key is a [YAMLPath](../../documents/yamlpath/) string, in the syntax of
`expressions.PathString`. An entry is a slice, so one path can hold several
comments. Each `*codec.Comment` has its own `CommentPosition`:
`CommentHeadPosition`, `CommentLinePosition` or `CommentFootPosition`.

`codec.HeadComment`, `LineComment` and `FootComment` build comments. Use them to
add comments to a document.

{{% callout style="note" title="A leading comment belongs to the first key" %}}
`# head of doc` sits above the whole document, and it comes back as the head
comment of `$.name`. There is no key for the document itself.
{{% /callout %}}

{{% callout style="warning" title="Do not turn the paths off" %}}
The map is keyed by the node paths the parser records. `parser.WithOmitNodePaths`
stops recording them, and the keys of the map are then empty strings, with no
error. See [the parser](../../documents/parser/).
{{% /callout %}}

## Comments on the tree

`parser.WithComments` keeps comments on the [tree](../../documents/ast/), as
`ast.CommentNode` and `ast.CommentGroupNode`, reachable through
`ast.Node.GetComment`. Use the tree when you need the layout as well: a `CommentMap`
keeps only the text, the path and the position of each comment.
