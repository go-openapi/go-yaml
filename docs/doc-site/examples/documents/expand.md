---
title: Expand aliases and merges
weight: 80
description: |
  Replace every alias with a copy of its anchored node with ast.ExpandAliases,
  and every "<<" merge with the entries it brings in with ast.FoldMerges.
---

The task: hand a file to a tool that does not understand anchors, aliases or
`<<` merges, or show a reviewer the values each section really gets. The
result must read back the same value as the source.

## The file

{{< code file="documents/expand/example_test.go" lang="go" region="source" >}}

`billing` and `search` merge `defaults`, and `billing` overrides `retries`.

## Expand the aliases

{{< code file="documents/expand/example_test.go" lang="go" region="aliases" >}}

{{< code file="documents/expand/example_test.go" lang="yaml" output="Example" >}}

`ast.ExpandAliases` replaces every alias with a copy of the node its anchor
names, and removes the anchors. A copy keeps the comments inside the node, so
`# per request` appears three times. The merges still merge: `<<: *defaults`
became `<<:` over a copy of the mapping.

## Fold the merges

{{< code file="documents/expand/example_test.go" lang="go" region="merges" >}}

{{< code file="documents/expand/example_test.go" lang="yaml" output="Example_merges" >}}

`ast.FoldMerges` replaces each `<<` entry with the entries it brings in, in
the order a reader merges them: the mapping's own entries first, then each
merged key the mapping does not hold yet. `billing` keeps its own
`retries: 5`, and gains only `timeout`. A merged entry is a copy without its
comments, which stay in `defaults`.

Both functions edit the tree in place. Call them on a `Clone` to keep the
parsed tree as it was.

## Limits

- **A bare `<<` merges only with `parser.WithMergeKeys()`.** Under YAML 1.2
  without the option, `<<` is an ordinary key, and `FoldMerges` leaves it.
  `!!merge <<` merges with or without it.
- **The expansion is capped.** A document whose aliases name too much, such as
  a billion-laughs document, returns `ast.ErrAliasBudget`. `FoldMerges` returns
  it too, when the merges read too many entries or copy too many nodes. An alias inside the
  node it names returns `ast.ErrAliasCycle`. The tree may be partly expanded
  when either returns.
- **A merge must name a mapping.** `<<: 1` returns `ast.ErrMergeRefused`.
