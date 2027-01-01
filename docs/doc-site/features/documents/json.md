---
title: The JSON bridge
weight: 50
description: |
  Converting a YAML document to JSON without building a Go value for it, and
  the documents it rejects.
---

## Converting

```go
j, err := codec.ToJSON([]byte("a: 1\nb: [x, y]\n"))
// {"a":1,"b":["x","y"]}
```

`FromJSON` goes the other way. Both are re-exported from the root package, where
they take no options; `codec.ToJSON` takes
[parser options](../parser/), and `codec.FromJSON` takes render options.

`ToJSON` walks the document and writes JSON as it reaches each node. It builds no
Go value, so it converts values Go has no type for, and documents too large to
decode.

## Documents it rejects

JSON cannot express everything YAML can. `ToJSON` returns an error for a value
JSON cannot hold:

```
[3:4] JSON has no number for .inf
   1 | a: 1
   2 | b: [x, y]
>  3 | c: .inf
          ^
```

```
[1:3] a sequence cannot be a JSON key
>  1 | ? [a,b]
         ^
   2 | : 1
```

These errors have a position and print like any other. See
[Errors](../../values/errors/).

`ToJSON` converts a scalar key to a string, which can give two keys one JSON name:
`'1.0': 1` and `!!float 1: 2` are two YAML keys and one JSON name.
`ToJSON` rejects that pair with `ErrNotJSON`. A decode into a `map[string]any` rejects
it with `ErrDuplicateKey`, and a decode into `any` keeps both keys. A parse under
`parser.WithJSONCompatible` does not: it records the pair in the mapping's
`Duplicates`, with `JSONNameOnly` set.

## Repeated keys

The converters and the decoder reject a document that repeats a mapping key. Pass `parser.WithAllowDuplicateMapKey` to accept it:

```go
out, err := codec.ToJSON([]byte("a: 1\na: 2\n"), parser.WithAllowDuplicateMapKey())
// out: {"a":1}
```

The converter keeps the **first** value, and a decoder with
`codec.AllowDuplicateMapKey` keeps the last. `ToJSONTokens` returns each token as
the parse reaches it, so the caller already has the first value when the repeat is
read. `ToJSON` writes the same tokens. To keep the last value, a converter would
have to hold every mapping until its end.

A document read both ways under the option can therefore give two values for one
key. Do not use the option if the JSON and a decoded value must agree.

## From JSON to YAML

```go
y, err := codec.FromJSON([]byte(`{"name": "yes", "size": 1e3, "tags": []}`))
// name: "yes"
// size: 1e3
// tags: []
```

`FromJSON` reads the JSON with the parser's walk and writes the YAML as it reads,
in block style. It builds no Go value and no tree. Apart from its output,
its memory grows with the nesting of the document, not with its length. On a
2.2 MB document it peaks at 2.8 MB live, output included. Decoding to Go values
and calling `Marshal` peaks at 261 MB.

The YAML keeps the values of the JSON:

- a number keeps its text, `1e3`, `-0` or twenty digits, as a YAML 1.2 number;
- members keep their order;
- a string is written as `Marshal` writes a Go string: plain where the plain text
  reads back as that string, quoted where it would read as something else
  (`"yes"`, `"1"`, `"null"`), and as a `|` block over several lines.

Input that is not JSON is rejected with `ErrNotJSONSyntax`, even where it is YAML:
`a: b`, a comment, a trailing comma, `0x1F`. A repeated member name is rejected
with `ErrDuplicateKey`: JSON's grammar allows one, and a YAML mapping does not.

Pass `ast.WithIndent` or `ast.WithIndentSequence` to lay the YAML out:

```go
y, err := codec.FromJSON(src, ast.WithIndent(4))
```

To accept only JSON in your own parse, pass `parser.WithJSONSyntax`.

## From a reader to a writer

`codec.WriteToJSON` and `codec.WriteFromJSON` take an `io.Writer` and an
`io.Reader`, and the options of the functions above:

```go
err := codec.WriteToJSON(w, r)   // YAML to JSON
err = codec.WriteFromJSON(w, r)  // JSON to YAML
```

`WriteFromJSON` holds neither the JSON nor the YAML. It keeps the member names of
the open objects, to reject a repeated one. `WriteToJSON` writes the JSON as it
goes, but holds the YAML document whole while it reads it.

`WriteToJSON` converts the first document of a stream. When another one follows,
it writes the first whole, then returns `errors.ErrMultipleDocuments`. It does not
parse the other document, where `ToJSON` reads them all and returns their errors.

After any other error, the writer may hold a part of the output. Write to a
temporary file or a buffer where that matters.

`codec.WriteFromJSONTokens` writes the YAML for tokens of your own, as
`codec.FromJSONTokens` returns it.

## Go values from a tree

`codec.NodeToValue` fills a Go value from a node you already have, and
`ValueToNode` builds a subtree from a Go value. To read a source straight to
`any`, call `yaml.Unmarshal` with a `*any`: the decoder then builds the values as
the parser reads the document and builds no tree.

## Conformance

`ToJSON` scores {{% siteparam "metrics.tojson_passing" %}} of
{{% siteparam "metrics.tojson_scoreable" %}} on the YAML Test Suite, against
{{% siteparam "metrics.decoder_passing" %}} of
{{% siteparam "metrics.decoder_scoreable" %}} through the decoder. See
[Conformance](../../about/conformance/).
