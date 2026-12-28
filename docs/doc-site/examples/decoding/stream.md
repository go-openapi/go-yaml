---
title: A stream of documents
weight: 40
description: |
  Read a multi-document stream one document at a time with NewDecoder, go on
  past a document that fails, and stop where the stream cannot be read.
---

The task: read a file of jobs separated by `---`, one `Job` per document, and
keep the good ones when one document is wrong. The decoder holds one document
at a time, so the file may be longer than memory.

## The type and the stream

{{< code file="decoding/stream/example_test.go" lang="go" region="types" >}}

{{< code file="decoding/stream/example_test.go" lang="go" region="source" >}}

## The loop

{{< code file="decoding/stream/example_test.go" lang="go" region="loop" >}}

`Decoder.Decode` reads the next document into the value it is given, and
returns `io.EOF` once the stream holds no more. Decode each document into a
fresh value: a value reused across calls keeps the fields the next document
leaves out.

## A document that fails

{{< code file="decoding/stream/example_test.go" lang="go" region="runjobs" >}}

{{< code file="decoding/stream/example_test.go" lang="text" output="Example" >}}

A value that does not fit its field leaves that field alone. `Decode` reads the
rest of the document, fills `Name`, and returns the error. The next call reads
the next document.

## A document that cannot be parsed

{{< code file="decoding/stream/example_test.go" lang="go" region="broken" >}}

{{< code file="decoding/stream/example_test.go" lang="go" region="runbroken" >}}

{{< code file="decoding/stream/example_test.go" lang="text" output="Example_syntaxError" >}}

A syntax error stops the stream, so `purge` is never read. Every later call
returns the same error, never `io.EOF`, so a loop that went on would not end.
`stops` finds the errors that stop a stream:

- `errors.ErrSyntax`, `errors.ErrUnknownAnchor` and
  `errors.ErrExceededMaxDepth`, from the parser;
- an error that is no `*errors.Error`, from the reader or from
  `codec.MaxDocumentSize`.

## A document that is too long

A sender you do not trust can write a document that never ends.
`codec.MaxDocumentSize` caps the bytes of one document:

{{< code file="decoding/stream/example_test.go" lang="go" region="long" >}}

{{< code file="decoding/stream/example_test.go" lang="go" region="runlong" >}}

{{< code file="decoding/stream/example_test.go" lang="text" output="Example_maxDocumentSize" >}}

`Decode` returns `errors.ErrDocumentTooLarge` as soon as the document passes the
cap, without reading the rest of it, and the stream stops there.

## Variations

- **A repeated key** fails its own `Decode` with `errors.ErrDuplicateKey`, and
  the next call reads the next document. The mapping holding the repeat is
  decoded in full first, with the later value. See
  [Errors](../../../features/values/errors/#a-repeated-key).
- **Anchors** do not cross a `---`. An alias naming an anchor of another document
  returns `errors.ErrUnknownAnchor`, which stops the stream.
- **A connection.** End each document with a `...` line. `Decode` then returns it
  at once, where it would otherwise wait for the next `---`.
- **One document only.** `codec.Unmarshal` decodes the first document of a
  stream and still reads the others, returning an error if one cannot be
  parsed.

The decoder's entry points: [Marshal and Unmarshal](../../../features/values/marshal-unmarshal/#reading-a-stream-of-documents).
