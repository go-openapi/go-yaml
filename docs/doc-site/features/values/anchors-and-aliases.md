---
title: Anchors, aliases and merge keys
weight: 50
description: |
  Declaring an anchor, referring to it, merging one mapping into another.
  By default, a bare `<<` merges nothing, and an alias decodes to a copy.
---

## Writing an anchor

Tag the field that holds the shared value with `,anchor`, and the field that
refers to it with `,alias`:

```go
type Person struct {
	*Person `yaml:",omitempty,inline,alias"`
	Name    string `yaml:",omitempty"`
	Age     int    `yaml:",omitempty"`
}

defaultPerson := &Person{Name: "John Smith", Age: 20}

var doc struct {
	Default *Person   `yaml:"default,anchor"`
	People  []*Person `yaml:"people"`
}
doc.Default = defaultPerson
doc.People = []*Person{
	{Person: defaultPerson, Name: "Ken", Age: 10},
	{Person: defaultPerson},
}

out, _ := yaml.Marshal(doc)
```

```yaml
default: &default
  name: John Smith
  age: 20
people:
- <<: *default
  name: Ken
  age: 10
- <<: *default
```

`codec.MarshalAnchor` gives you a callback to name each anchor yourself, and
`codec.WithSmartAnchor` names them from the field.

## Reading a merge key

{{% callout style="warning" title="A plain `<<` does nothing under YAML 1.2" %}}
`<<` is a plain scalar that a 1.1 processor resolves to the merge type. YAML 1.2
has no merge type, so under the 1.2 default `<<` is an ordinary key. Nothing is
merged, and **there is no error**.

Writing the tag out says the same thing without relying on resolution, and that
is honoured at every version:

| written | 1.2 | 1.1 |
|---|---|---|
| `<<: *d` | not merged | merged |
| `!!merge <<: *d` | merged | merged |

`!!merge` on any key other than `<<` is an error: `a !!merge tag must stand on '<<'`.

Decode the document above, exactly as `Marshal` wrote it:

```
1.2 default    people[0] = {Name:"Ken" Age:10 Person:nil}
               people[1] = {Name:""    Age:0  Person:nil}

%YAML 1.1      people[0] = {Name:"Ken" Age:10 Person:&{John Smith 20}}
               people[1] = {Name:""    Age:0  Person:&{John Smith 20}}
```

`people[1]` should be a copy of the default person. Under 1.2 it is empty.

**Use `parser.WithMergeKeys()` when you have to read documents written this
way.** It resolves a bare `<<` at any version and changes nothing else:

```go
codec.Unmarshal(src, &v,
	codec.WithParserOptions(parser.WithMergeKeys()))
```

| | merge | `a: yes` | `b: 0100` |
|---|---|---|---|
| default | no | `"yes"` | `100` |
| `WithMergeKeys()` | **yes** | `"yes"` | `100` |
| `WithYAMLVersion(YAML11)` | yes | `true` | `64` |

Reading a whole document under 1.1 to get one merge key changes far more than the
merge: `0100` becomes 64, `1_000` becomes 1000, `1:30` becomes 90 and `yes`
becomes `true`. Use `WithMergeKeys` instead, or write `!!merge <<:` in the
document if you control it.
{{% /callout %}}

One rule applies to every type: **a written tag is honoured at any version, and
the reading of a plain scalar depends on the version.**

The encoder writes a plain `<<`. So `Unmarshal` does not merge the output of
`Marshal` unless you pass `WithMergeKeys`. Other Go libraries merge a bare `<<` at
any version, as `WithMergeKeys` does.

In a merge, the mapping's own key wins over a merged one, and an earlier merge wins
over a later one.

## Reading an alias

By default an alias decodes to **an independent value**. Given

```yaml
a: &x {n: 1}
b: *x
```

`a` and `b` are two Go values, and changing one does not change the other.
`codec.ShareAliases` makes them the same value.

{{% callout style="note" title="Sharing and round-tripping go together" %}}
The encoder finds anchors by pointer address. Without `ShareAliases`, an alias and
its anchor decode to two values, and the encoder writes the subtree twice. To read
a document and write it back, pass `ShareAliases`.
{{% /callout %}}

## Anchors declared in another file

`codec.ReferenceDirs`, `ReferenceFiles` and `ReferenceReaders` publish anchors
from elsewhere. Given `testdata/anchor.yml`:

```yaml
a: &a
  b: 1
  c: hello
```

```go
dec := codec.NewDecoder(
	bytes.NewBufferString("a: *a\n"),
	codec.ReferenceDirs("testdata"),
)
var v struct {
	A struct {
		B int
		C string
	}
}
if err := dec.Decode(&v); err != nil {
	// ...
}
fmt.Printf("%+v\n", v) // {A:{B:1 C:hello}}
```

`RecursiveDir(true)` makes `ReferenceDirs` read subdirectories. It has no effect
alone.

## Anchors do not cross documents

Documents in one stream are independent, so an alias must name an anchor declared
in the same document. To use an anchor from another parse, pass it with
`parser.WithAnchors`. See [the parser](../../documents/parser/).

## The alias budget

A document can name one anchor from many aliases, and an anchor can hold a large
subtree, so a small hostile document can expand to a huge value. The decoder and `ToJSON`
apply the same limits, and return an error matching
`errors.ErrExcessiveAliasing` past any of them:

- **Values.** Each scalar, sequence and mapping built for an alias counts for
  one. Keys do not count.
- **Merges.** Each source of a `<<` counts for one, plus one for each entry
  written in it, every time it is read. `!!merge <<` counts the same.
- **Text.** The bytes of keys and scalars count when an alias makes a copy of
  them: in the output of `ToJSON`, and in a `[]byte`, a `RawMessage` or the
  argument of an unmarshaler. Strings do not count, because the aliases of one
  string share it.

The first two limits are 1024, plus 32 for each byte of the source. The limit on
text is 1 MiB, plus 256 for each byte. A document with no alias never reaches
them.

A `Decoder` applies the limits to the stream: a document may use what the bytes
read up to its end allow, less what the documents before it used. A document past
a limit fails its own `Decode`, and the next call reads the next document.

`NodeToValue` has no source to measure, so it counts the nodes of the tree, and
the bytes of their text.

`ToJSONTokens` limits the merges only; set `Budget` to limit the tokens.

`ErrRecursiveAlias` and `ErrUnknownAnchor` cover the other two failures.
