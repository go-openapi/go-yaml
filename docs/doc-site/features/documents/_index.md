---
title: Working with documents
weight: 20
description: |
  Read, query and change a YAML document without turning it into Go values.

  Key order, comments, positions, non-string keys and numbers Go cannot hold
  are all kept, because nothing is converted to a Go type.
---

Most YAML libraries fill a Go value from a document, or write a document from a
Go value. The [codec](../values/) does that. Use it to read a configuration into
a struct.

A decode into Go values loses the order of the keys, the comments and the
position of each node in the source. It also fails on a document that holds a
value Go has no type for. To keep all of that, work on the document itself.

## The same document in both layers

Take this document:

```yaml
# the service
name: pet-store      # a line comment
version: 1.2.3
limits:
  max: 18446744073709551615
? [a, b]
: a sequence used as a key
```

`Unmarshal` into `map[string]any` returns an error:

```
[6:1] cannot use []interface {} as a map key: it is not comparable
   3 | version: 1.2.3
   4 | limits:
   5 |   max: 18446744073709551615
>  6 | ? [a, b]
       ^
   7 | : a sequence used as a key
```

Into `any` it fails as well: `a sequence cannot be a key in a Go map`. Without the last
two lines, the decode succeeds:

```go
map[string]any{
	"limits":  map[string]any{"max": 0xffffffffffffffff},
	"name":    "pet-store",
	"version": "1.2.3",
}
```

The comments, the order of the keys and every position are lost.

Parse the whole document instead, and you keep all of them, and the sequence key:

```go
f, err := parser.ParseBytes(src, parser.WithComments())
if err != nil {
	// ...
}
for _, kv := range f.Docs[0].Body.(*ast.MappingNode).Values {
	tk := kv.Key.GetToken()
	comment := ""
	if c := kv.GetComment(); c != nil {
		comment = c.String()
	}
	fmt.Printf("%-10s line=%d col=%d kind=%v %s\n",
		kv.Key.String(), tk.Position.Line, tk.Position.Column, kv.Key.Type(), comment)
}
```

```
name       line=2 col=1 kind=String # the service
version    line=3 col=1 kind=String
limits     line=4 col=1 kind=String
? [a, b]   line=6 col=1 kind=MappingKey
```

The keys come back in the order the document wrote them, each with its position
and its real kind. `GetComment` returns the comment above a key, so `name`
has `# the service`. The trailing `# a line comment` is a separate token on
the value.

## When to use this layer

- **You have to write the document back.** A Go map does not keep the key order.
  A struct writes its keys in field order, and needs a schema you control.
- **The document has comments** that you must keep or read.
- **You report on the source**, as a linter, a language server or an editor does.
  A diagnostic needs a line and a column, and a Go value has neither.
- **The schema is not yours.** An arbitrary document has no struct to decode into.
- **The document uses YAML that JSON and Go cannot express**: a mapping or a
  sequence as a key, a number wider than `int64`, an anchor shared between two
  branches.
- **You only need part of it.** Finding the position of one key does not require
  building a value for the whole document.

## The packages

| package | holds |
|---|---|
| [`parser`](parser/) | `ParseBytes`, `parser.New`, and the options that decide what the tree keeps |
| [`parser`](walk/) | `Parser.Walk`, which passes each node to a `Visitor` without building the tree |
| [`ast`](ast/) | the tree: node types, `Walk`, `Filter`, `Merge`, and the renderer |
| [`transform`](transform/) | `transform.Walk`, which rewrites a document piece by piece, and `colorize` |
| [`token`](tokens/) | a token, its position, and its text as written |
| [`expressions`](yamlpath/) | `Path` and `PathString`, to address a node by path |
| [`codec`](json/) | `ToJSON` and `FromJSON`, which convert without building a Go value |

{{< pages display="cards" description="true" >}}
