---
title: Encode options
weight: 40
description: |
  The nineteen `EncodeOption`s: layout, quoting, what is left out, anchors
  and comments.
---

Options go to `codec.Marshal` for one call, or to `codec.NewEncoder`
for an encoder you keep.

## Layout

| option | effect |
|---|---|
| `Indent(n)` | spaces per level of mapping nesting; `DefaultIndentSpaces` is 2 |
| `IndentSequence(bool)` | indents sequence entries under their key |
| `Flow(bool)` | flow style throughout |
| `UseLiteralStyleIfMultiline(bool)` | a multiline string is written as a literal block, unless it holds a carriage return or a byte order mark, or its first line of text starts with a space |
| `UseSingleQuote(bool)` | prefers `'` over `"` where a string needs quoting |
| `JSON()` | writes JSON |
| `KYAML()` | writes KYAML, the subset of YAML that `kubectl get -o kyaml` writes; see [Write KYAML](../../../examples/encoding/kyaml/) |
| `KYAMLCompact()` | writes KYAML on one line |

Encoding `{"name": "x", "ports": [80, 443]}`:

```yaml
# default                # IndentSequence(true)
name: x                  name: x
ports:                   ports:
- 80                       - 80
- 443                      - 443
```

```
Flow(true)   {name: x, ports: [80, 443]}
JSON()       {"name": "x", "ports": [80, 443]}
```

**`Indent` does not move sequence entries.** They stay at their key's column
unless `IndentSequence(true)` is also set, so `Indent(4)` alone changes nothing
in a document whose only nesting is a sequence. With both:

```yaml
a:
    ports:
        - 80
```

## Leaving fields out

| option | effect |
|---|---|
| `OmitEmpty()` | as if every field carried `,omitempty` |
| `OmitZero()` | as if every field carried `,omitzero` |

Use them for a type whose tags you do not control. Otherwise, prefer the tag.

## Repeated keys

A Go map can hold two keys that YAML reads as one: `int(1)` and `uint64(1)` in a
`map[any]any`, two NaN in a `map[float64]T`, or one instant in two zones in a
`map[time.Time]T`. By default the encoder returns an error wrapping
`errors.ErrDuplicateKey` for such a map, as the decoder does for a document that
writes one key twice.

`SkipDuplicateMapKey()` writes the first of those keys and drops the rest. The
encoder orders a map's keys by their text and then by their Go type, so the same
key comes first whatever order the map iterates in.

## Numbers

`AutoInt()` writes a float whose fractional part is zero as an integer.
`map[string]float64{"a": 1.0}` gives `a: 1.0` by default and `a: 1` with the
option.

{{% callout style="note" %}}
There is no decode counterpart, so `AutoInt` breaks the round trip on purpose: a
`float64(1.0)` written as `1` reads back as an integer.
{{% /callout %}}

## Anchors

| option | effect |
|---|---|
| `WithSmartAnchor()` | two map values sharing a pointer get an anchor on the first and aliases after; the key name becomes the anchor name, with a suffix on collision |
| `MarshalAnchor(fn)` | calls `fn` with each `*ast.AnchorNode` as it is written |

Both find an anchor **by the address of its value**. To keep the anchors of a
document through a decode and an encode, decode it with `ShareAliases`, so that an
alias and its anchor hold the same value. Without it, the encoder writes the shared
subtree twice.

## Naming and custom types

`WriteJSONTags(bool)` and `WriteInferredNames(bool)` mirror the decode pair. See
[Struct tags](../struct-tags/). `UseJSONMarshaler()` calls a type's
`MarshalJSON`. `CustomMarshaler[T]` registers a
function for one type, for this encode only.

## Comments

`WithComment(cm)` writes the comments in a [`CommentMap`](../comments/).
