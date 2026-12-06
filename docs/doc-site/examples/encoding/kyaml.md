---
title: Write KYAML
weight: 30
description: |
  Marshal a Go value as KYAML with codec.KYAML, and reformat a parsed
  document as KYAML with ast.LayoutKYAML.
---

The task: write configuration for Kubernetes tools in
[KYAML](https://kubernetes.io/docs/reference/encodings/kyaml/), the subset of
YAML that `kubectl get -o kyaml` writes. KYAML avoids two traps of YAML: an
indentation that changes the meaning, and a plain word such as `NO` that
YAML 1.1 reads as `false`. Every collection is written with braces and
brackets, and every string value is double-quoted. KYAML is YAML, so any YAML
reader reads it.

## The value

{{< code file="encoding/kyaml/example_test.go" lang="go" region="types" >}}

## Marshal it

{{< code file="encoding/kyaml/example_test.go" lang="go" region="marshal" >}}

{{< code file="encoding/kyaml/example_test.go" lang="yaml" output="Example" >}}

`codec.KYAML()` writes `---` above every document and one entry per line,
each with a trailing comma. `"NO"` and `"8080"` are quoted: they are strings.
A key is quoted only where a reader could take it for another type.

`codec.KYAMLCompact()` writes the same document on one line:

{{< code file="encoding/kyaml/example_test.go" lang="go" region="compact" >}}

{{< code file="encoding/kyaml/example_test.go" lang="yaml" output="Example_compact" >}}

KYAML sets the whole layout, so `Marshal` returns an error when either option
is passed with `Indent`, `IndentSequence`, `Flow`, `JSON`, `UseSingleQuote` or
`UseLiteralStyleIfMultiline`.

## Reformat a file

A file written by hand can be reformatted the same way. Parse it, and render
the tree with `ast.WithLayout(ast.LayoutKYAML)`:

{{< code file="encoding/kyaml/example_test.go" lang="go" region="source" >}}

{{< code file="encoding/kyaml/example_test.go" lang="go" region="reformat" >}}

{{< code file="encoding/kyaml/example_test.go" lang="yaml" output="Example_reformat" >}}

KYAML has no anchors and no tags, so the layout expands them: `base` stays, and
the `<<: *base` merge becomes the entries it brings in. The container's own
keys come first, then the merged `image`, as a reader merges them. The comments
stay where the parser placed them. `ast.LayoutKYAMLCompact` writes the
one-line form, without comments.

## Limits

- **Comments need `parser.WithComments()`.** Without it the parse drops them
  and the layout has none to write.
- **A bare `<<` merges only with `parser.WithMergeKeys()`.** Under YAML 1.2
  without it, `<<` is an ordinary key, and KYAML writes it as `"<<"`.
- **Some trees cannot be written.** A collection used as a key, a tag outside
  the core schema, an alias inside the node it names: `Render` returns
  `ast.ErrKYAML`.
- **The reference writes three things that do not read back.** For a document
  without comments, the output matches `sigs.k8s.io/yaml/kyaml` byte for byte,
  except where that encoder writes text no reader accepts, or text that reads
  back as something else:
  - an empty sequence entry, which go-yaml writes `null`;
  - a string key that reads as a number too large for Go's `int64` or
    `float64`, such as `0xFFFFFFFFFFFFFFFFFF` or `1e400`: the reference leaves
    it bare, so it reads back as a number, and go-yaml quotes it;
  - a cyclic alias or a collection key, for which go-yaml returns
    `ast.ErrKYAML`.
