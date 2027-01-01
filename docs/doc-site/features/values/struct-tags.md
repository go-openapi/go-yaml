---
title: Struct tags
weight: 20
description: |
  What `yaml:"..."` means, what `json:"..."` means, and the two options that
  decide whether the second one is read at all.
---

## The default is `go.yaml.in/yaml/v3`, exactly

A field with no `yaml` tag is named after its Go field, lowercased. A `json` tag
is **not** read.

{{% callout style="warning" title="A json tag alone does nothing" %}}
```go
type J struct {
	A int `json:"foo"`
}

var j J
codec.Unmarshal([]byte("foo: 1\n"), &j)  // err == nil, j.A == 0
```
The document has the key `foo` and the field is named `a`, so nothing matches. The
decode succeeds, with no error. The same struct marshals to
`a: 7`, not `foo: 7`.
{{% /callout %}}

v3 names fields the same way. To name them as `encoding/json` does, set the options
below.

## Two options to change it

| option | effect |
|---|---|
| *(default)* | the `yaml` tag, or the lowercased Go name, as in v3 |
| `UseJSONTags(true)` | the `json` tag is read, the way `encoding/json` reads it |
| `UseInferredNames(true)` | an untagged field takes its Go name verbatim, the way `encoding/json` does |

When a field carries both tags, `yaml` wins:

```go
type Both struct {
	A int `yaml:"ya" json:"ja"`
}
// "ya: 2\nja: 3\n" gives A == 2, with or without UseJSONTags.
```

The encoder has the mirror pair, `WriteJSONTags` and `WriteInferredNames`.

{{% callout style="note" %}}
The two directions are separate options. Set `UseJSONTags` on a decode
without `WriteJSONTags` on the matching encode, and the document you write has
other keys than the one you read, with no error.
{{% /callout %}}

## The tag itself

```go
type T struct {
	Name    string            `yaml:"name"`
	Skipped string            `yaml:"-"`
	Inner   Embedded          `yaml:",inline"`
	Extra   map[string]string `yaml:",inline"`
	Flow    []int             `yaml:"flow,flow"`
	Maybe   string            `yaml:"maybe,omitempty"`
	Zero    time.Time         `yaml:"zero,omitzero"`
	Def     *Person           `yaml:"default,anchor"`
	Use     *Person           `yaml:",inline,alias"`
}
```

| option | effect |
|---|---|
| `-` | the field is never read or written |
| `,inline` | the fields of an embedded struct, or the entries of a map, go in the parent mapping |
| `,flow` | written in flow style: `[1, 2, 3]` |
| `,omitempty` | not written when empty, or when `IsZero()` returns true |
| `,omitzero` | not written when it is the Go zero value |
| `,anchor` | written with an anchor; see [Anchors and aliases](../anchors-and-aliases/) |
| `,alias` | written as an alias to a matching anchor |

## Related options

`AllowFieldPrefixes` accepts a key that begins with one of the prefixes you give
it. There is no counterpart on the encoder, so a document read that way does not
round-trip.
