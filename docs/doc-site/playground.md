---
title: "Playground"
weight: 45
description: |
  Run Go code against go-yaml in your browser.

  Edit a recipe and watch its examples pass or fail.
---

Everything below runs in this tab. There is no server: go-yaml and the [ixgo](https://github.com/goplus/ixgo) Go
interpreter are compiled to WebAssembly together, and your code never leaves your browser.

{{% notice style="note" title="Experimental" %}}
A demonstration. The first run downloads 5.6 MB and takes about half a second; later runs take 0.1 to 0.2 s.
{{% /notice %}}

{{< playground >}}

## What to try

The **Examples** menu holds the [recipes](../examples/) from this site, each one the `example_test.go` file that
`go test` checks. Edit one and it runs again 0.7 s after you stop typing.

- A file with `Example` functions runs each one and compares what it prints with its `// Output:` comment, as
  `go test` does. A failing example shows what it printed beside what it should have printed.
- A file in `package main` runs `main`. **Scratch** is one to start from.
- A compile error shows with its line and column. Click the position to put the cursor there.

## Limits

- Your code may import go-yaml's packages and 23 standard-library packages: `bufio`, `bytes`, `cmp`, `encoding`,
  `encoding/json`, `errors`, `fmt`, `io`, `iter`, `maps`, `math`, `math/bits`, `net/mail`, `net/url`, `os`,
  `slices`, `sort`, `strconv`, `strings`, `text/tabwriter`, `time`, `unicode` and `unicode/utf8`.
- Generic go-yaml functions are missing: `codec.CustomUnmarshaler`, `codec.CustomMarshaler`,
  `codec.RegisterCustomMarshaler`, `codec.RegisterCustomUnmarshaler`, `token.MeasureOrigin` and
  `token.TrailingBreaksIn`. The `selfdecode` recipe uses one, so the menu leaves it out.
- The code is interpreted. It runs slower than compiled Go, which is noticeable only on large documents.
