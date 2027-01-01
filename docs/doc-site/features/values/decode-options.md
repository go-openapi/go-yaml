---
title: Decode options
weight: 30
description: |
  The nineteen `DecodeOption`s, grouped by what they change, and the four
  that do nothing on their own.
---

Options go to `codec.Unmarshal` for one call, or to
`codec.NewDecoder` for a decoder you keep.

## Strictness

| option | effect |
|---|---|
| `DisallowUnknownField()` | a key matching no exported field is an error |
| `AllowFieldPrefixes(p...)` | a key beginning with one of `p` escapes that check |
| `AllowDuplicateMapKey()` | a repeated key is accepted; the last value wins |
| `Validator(fn)` | calls `fn` with each decoded struct, such as go-playground's `validate.Struct` |
| `Strict()` | **only** `DisallowUnknownField` |

{{% callout style="warning" title="A repeated key keeps the last value here, and the first in `ToJSON`" %}}
Under `AllowDuplicateMapKey`, `a: 1` followed by `a: 2` decodes to `a: 2`. A `MapSlice` keeps the
value at the place the key was first written.

`codec.ToJSON` and `codec.ToJSONTokens`, given `parser.WithAllowDuplicateMapKey`, write
`{"a":1}` instead. They return each token as the parse reaches it, so the caller already has
`"a":1` when the repeat is read. To keep the last value, they would have to hold every mapping
until its end.

So a document read both ways under the option can give two values for one key. Do not use
the option if a decode and a conversion must agree.

Two keys YAML tells apart that share one name, such as `1` and `"1"`, are a repeat for a
destination keyed by name: a struct, a `map[string]T`, an inline map, or an `any` under
`UseStringKeys`. An `any` and a `MapSlice` key entries by value and hold both.
{{% /callout %}}

{{% callout style="warning" title="`Strict()` only rejects unknown fields" %}}
`Strict()` enables `DisallowUnknownField` and nothing else. The decoder
rejects duplicate keys with or without it, and it does not change type
conversions.
{{% /callout %}}

## Naming

`UseJSONTags(bool)`, `UseInferredNames(bool)`, and `AllowFieldPrefixes` again.
By default, the decoder does not read `json` tags. See [Struct tags](../struct-tags/).

## What a value decodes to

| option | effect |
|---|---|
| `UseOrderedMap()` | an untyped mapping becomes a `MapSlice`, in document order, instead of a Go map |
| `UseStringKeys()` | every mapping key reads as text, so `1.5: a` into `map[any]any` gives the string `"1.5"` and not `float64(1.5)` |
| `ShareAliases()` | an alias decodes to the same Go value as its anchor, not an independent copy |
| `UseJSONUnmarshaler()` | a type with only `UnmarshalJSON` gets called, with the YAML converted to JSON first |

Use `UseOrderedMap` to keep the order of the keys in a decode. To keep the comments
and the layout as well, work on
[the document](../../documents/) instead.

## Anchors from elsewhere

| option | effect |
|---|---|
| `ReferenceFiles(f...)` | anchors declared in those files |
| `ReferenceDirs(d...)` | anchors declared in the YAML files of those directories |
| `ReferenceReaders(r...)` | the same, from readers |
| `RecursiveDir(bool)` | `ReferenceDirs` walks subdirectories |

See [Anchors and aliases](../anchors-and-aliases/).

## A long stream

`MaxDocumentSize(n)` caps the bytes of one document read by a `Decoder`, its
directives, comments and `---` line included. Past the cap, `Decode` returns
`errors.ErrDocumentTooLarge` and the stream stops. `codec.Unmarshal` ignores the
option: its caller holds the document already. See
[One document in memory](../marshal-unmarshal/#one-document-in-memory).

## The rest

`CustomUnmarshaler[T]` registers a function for
one type, for this decode only. `CommentToMap(cm)` fills a
[`CommentMap`](../comments/). `WithParserOptions(...)` passes
[parser options](../../documents/parser/) to the parser, such as
`WithYAMLVersion`.

## Four options that do nothing alone

These options have no effect alone, and the decoder returns no error if you set
one without what it needs:

| option | needs |
|---|---|
| `RecursiveDir(true)` | `ReferenceDirs` |
| `AllowFieldPrefixes(...)` | `DisallowUnknownField` |
| `UseInferredNames(true)` | a field with no `yaml` tag |
| `ShareAliases()` | a document with aliases |
