---
title: Sort a document's keys
weight: 70
description: |
  Sort every mapping of a parsed document by key with ast.SortKeys, keeping
  the comments and the anchors in place.
---

The task: put the keys of a configuration file in order, so that two files
compare line by line and a reviewer finds a key where they expect it. The
comments go with their entries, and every alias still reads the node it named.

## The file

{{< code file="documents/sortkeys/example_test.go" lang="go" region="source" >}}

## Sort it

{{< code file="documents/sortkeys/example_test.go" lang="go" region="sort" >}}

{{< code file="documents/sortkeys/example_test.go" lang="yaml" output="Example" >}}

`ast.SortKeys` sorts every mapping under the node it is given, the flow
mapping `ports` and the nested `limits` included. It edits the tree in place:
sort a `Clone` to keep the parsed tree as it was.

- **Comments go with their entries.** `# shown in the dashboard` stays on
  `name`, and `# The schema version` moves with `version`.
- **A comment above the first entry, over a blank line, stays at the top.**
  `# Service settings` heads the file before and after.
- **An anchor still comes before its aliases.** `backup: *d` sorts above
  `defaults: &d`, so the two change places: `backup` takes the anchored
  mapping and `defaults` becomes the alias. Both read the same value as before.

Keys compare as strings, the order the encoder gives a Go map's keys, so `"10"`
sorts before `"9"`.

## Limits

- **The blank line under a top comment moves.** In the output above, the blank
  line under `# Service settings` now stands above `# The schema version`.
  Read back, `# Service settings` belongs to `backup`, and a second sort after
  adding a key that sorts first carries the comment along.
- **`Verbatim` cannot write a sorted tree.** A sorted tree renders with
  `Render`, `String` or `File`. `Renderer.Verbatim` returns `ast.ErrMove` for a
  block mapping whose entries moved, and `ast.ErrRemove` for a flow one.
- **An anchor declared twice may be renamed.** Where the new order would bind
  an alias to the other anchor of the same name, the second anchor becomes
  `x-2`, and its aliases follow it.
