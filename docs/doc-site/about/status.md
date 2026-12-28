---
title: Status
weight: 50
description: |
  The API is still in flux. The list of what is not built yet.
---

{{% callout style="warning" title="Experimental" %}}
There is no tagged release yet. `go get github.com/go-openapi/go-yaml` resolves a
pseudo-version on `master`, and the API changes without notice.
{{% /callout %}}

## Can I depend on this?

Not blindly yet :) But we are steadily improving the library.

The parts that remain very much in flux are the `ast` and the `transform` package.
`codec` and `parser` should be steadier now.

## Not built

- **Documents of 1 TiB or more.** The scanner rejects a source of 1 TiB or
  more, because a `token.Position` stores its offset in 40 bits. It also
  rejects a line of 2 GiB or more, a line indented by 16,777,216 blanks or more,
  and more than 2,147,483,646 line breaks.

## Not planned

- **Streaming inside a document.** `codec.NewDecoder` reads a stream one document
  at a time, and holds the source of that document whole.
- **Encodings other than UTF-8.** Convert a UTF-16 or UTF-32 document to UTF-8
  before you parse it.

## Where to watch

Releases will appear on the [GitHub releases page][releases]

[releases]: https://github.com/go-openapi/go-yaml/releases
