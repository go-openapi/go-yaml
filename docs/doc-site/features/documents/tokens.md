---
title: Tokens
weight: 30
description: |
  What a token holds, how it addresses the source it came from, and the
  functions that read a YAML scalar without a document.
---

## Where a token comes from

The library exports no tokenizer. Get a token from a node:

```go
tk := node.GetToken()
```

The scanner is in `internal/scanner`. To read every token of a document in order,
pass `parser.WithTokens` to a [walk](../walk/#reading-the-tokens-too).

## What a token holds

| | |
|---|---|
| `Value` | the text of the value, without the syntax |
| `Type` | the lexical kind: `StringType`, `DoubleQuoteType`, `LiteralType`, `IntegerType`, and so on |
| `Position` | `Line`, `Column`, and `Offset()` |

For `name: "pet store"`, the value token has `Value == "pet store"`, without the
quotes.

## Addressing the source

`Position.Offset()` counts bytes from 0 and `Token.EndOffset()` ends the token,
so `src[off:end]` is the token **as written**:

```go
p := tk.Position
fmt.Printf("%q\n", src[p.Offset():tk.EndOffset()])
```

| token | `Value` | `src[Offset():EndOffset()]` |
|---|---|---|
| `name` | `"name"` | `"name"` |
| `"pet store"` | `"pet store"` | `"\"pet store\""` |
| a literal block's body | `"two\nlines\n"` | `"two\n  lines\n"` |

In the third row, `Value` holds the lines without their indentation. The offsets
address the bytes of the document, indentation included.

`Line` and `Column` count from 1. `Column` counts characters, as YAML does for
indentation. `Position.IndentNum()` returns the indentation of the token.

{{% callout style="note" %}}
The tests check that the offset of every token in the YAML Test Suite addresses the
text of that token.
{{% /callout %}}

## A block scalar splits over two nodes

`ast.LiteralNode.Start` is the header token: `|` or `>`, with any chomping
indicator. The content is a separate node. Its token holds the folded text and the
offsets of the lines as written.

## Reading a scalar without a document

`token` exports the functions that convert the text of a YAML scalar to a Go
value. Use them on any string:

```go
token.ParseInteger("0x1F", token.HexIntegerType)  // 31, true
token.ParseInteger("1_000", token.IntegerType)    // 1000, true
token.ParseFloat("1.5e3", token.FloatType)        // 1500, true
```

`ParseInteger` returns an `int64` where the text carries a sign and a `uint64`
where it does not. `ParseBool`, `ParseFloat`, `ParseWholeNumber` and
`ParseTimestamp` cover the rest, and `ParseBigInteger` and `ParseBigFloat` handle
what does not fit a machine word.

## Deciding whether a scalar needs quoting

Two functions answer different questions:

| function | question |
|---|---|
| `IsNeedQuoted(v)` | would `v`, written as a plain scalar, be read back as something else? True for `"yes"`, `"1.0"` and `"a: b"`. |
| `NeedsQuotedSpelling(v)` | does `v` hold a character that **only** a double-quoted scalar can hold? True for a carriage return, U+FEFF, and the characters a YAML stream may not hold raw, such as `\x01`. |

So `IsNeedQuoted("yes")` is true and `NeedsQuotedSpelling("yes")` is false. Use
the first to decide whether to quote, and the second to decide whether the quotes
must be double.

`LiteralBlockHeader(v)` returns the header of a literal block that holds `v`, with
its chomping indicator, or `""` if no block scalar can hold `v`.

## Tags

`token.YAMLTagPrefix` is `tag:yaml.org,2002:`. `ReservedTagOf` maps a full tag
URI to a `ReservedTagKeyword` such as `!!int`. `token.Schema` names the resolution schema. See
[YAML versions and tags](../../values/yaml-versions/).

## Building a token

The `token.Make...` functions, such as `token.MakeString` and `token.MakeAlias`, build
a `Token` by value from a `string` or a `[]byte`. `token.New` takes the value, the
text as written and the position, resolves the type of a plain scalar, and returns a
`*Token`. Use them to build a tree by hand.
