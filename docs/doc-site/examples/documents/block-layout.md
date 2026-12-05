---
title: Turn flow collections into blocks
weight: 90
description: |
  Render a parsed document with every non-empty collection in block style,
  with ast.LayoutBlock, keeping the comments.
---

The task: a file mixes `[...]` and `{...}` with indented blocks, and a long
flow collection is hard to review. Rewrite every collection in block style,
one entry per line, and keep the comments.

## The file

{{< code file="documents/blocklayout/example_test.go" lang="go" region="source" >}}

## Render it in block style

{{< code file="documents/blocklayout/example_test.go" lang="go" region="block" >}}

{{< code file="documents/blocklayout/example_test.go" lang="yaml" output="Example" >}}

`ast.WithLayout(ast.LayoutBlock)` writes every mapping and sequence with
entries in block style, nested ones included. The tree is not changed: the
layout applies to this render only.

- **An empty collection stays in flow style.** Block style has no way to
  write one, so `tags: []` stays `[]`.
- **A comment after a flow collection goes on its key line.** `# public`
  followed `[80, 443]` and now follows `ports:`. `# the checkout` followed the
  first route, and now stands on its `-` line.
- **A collection used as a key stays in flow style.** `[a, b]: v` written as a
  block would read as another document.

`codec.Marshal` needs no such option: the encoder writes block style unless
`codec.Flow(true)` is passed.

## Limits

- **Comments need `parser.WithComments()`.** Without it the parse drops them.
- **A layout renders from the tree.** `Renderer.Verbatim` and `VerbatimFile`
  copy the source, so they return `ast.ErrVerbatimLayout` under any layout but
  `LayoutDefault`.
