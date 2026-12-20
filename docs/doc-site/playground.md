---
title: "Playground"
weight: 45
description: |
  Run Go code against go-yaml in your browser.

  Edit a recipe and watch its examples pass or fail.
---

Everything below runs in this tab. There is no server: go-yaml and the [ixgo](https://github.com/goplus/ixgo) Go
interpreter are compiled to WebAssembly together, and your code never leaves your browser.

{{% callout style="note" title="Experimental" %}}
A demonstration. The first run downloads 5.6 MB and takes about half a second; later runs take 0.1 to 0.2 s.
{{% /callout %}}

{{< playground >}}

## What Run does

**Run** compiles the file in the editor and runs it in one of two ways:

- **A file in `package main` with `func main`** runs `main`, as `go run` does. The output pane shows what it printed.
  **Scratch** is one to start from.
- **Any other file** runs each of its `Example` functions, as `go test` does, and compares what each one prints with
  its `// Output:` comment. Each example gets a card: ✓ if the two match, ✗ if they differ, with what it printed
  beside its `// Output:` comment. An example without an `// Output:` comment runs too, but has nothing to be checked
  against. `go test` would compile it and not run it.

`Test` and `Benchmark` functions do not run. Other functions run only when `main` or an example calls them.

The playground sends each example's standard output to a file of its own, so the output pane parses nothing and one
example's lines never mix with another's.

## The YAML tabs

Beside **Output**, four tabs draw the YAML documents of the file: every top-level `const` or `var` set to a
backquoted string. When the file holds several, pick one at the right of the tab bar.

- **Tokens**: the tokens the scanner cuts, in order, each with its type.
- **AST**: the tree the parser builds, one `Document` per document of the stream.
- **JSON**: the first document converted by `codec.ToJSON`.
- **Colorized**: the document as `transform/colorize` writes it.

Click a token, a node or a coloured stretch to select it in the editor. The tabs parse with the defaults, YAML 1.2
with comments kept, whatever options the Go code passes. They work even when the Go code does not compile.

## What to try

The **Examples** menu holds the [recipes](../examples/) from this site, each one the `example_test.go` file that
`go test` checks. Edit one and it runs again 0.7 s after you stop typing.

The menu also holds one entry per section of the [YAML tutorial](../tutorial/), 88 in all. Each entry is a file of
its own: the section's YAML in a `src` constant, and the Example that prints the JSON go-yaml reads from it, with
its `// Output:` comment. The tutorial reads its YAML from `testdata` files through an internal package; the
playground can load neither, so the menu inlines both.

Recipe pages, tutorial pages and pages that quote a recipe carry a **Try it in the playground** link under their
first such code block. It opens the playground on that recipe, or on the page's first section, as
`playground/?example=<id>`.

- Change a value in a recipe's YAML and watch its example fail.
- Break the YAML, then open the **AST** tab to see the parse error drawn with its source lines.
- A compile error shows with its line and column. Click the position to put the cursor there.

## Limits

- Your code may import go-yaml's packages and 23 standard-library packages: `bufio`, `bytes`, `cmp`, `encoding`,
  `encoding/json`, `errors`, `fmt`, `io`, `iter`, `maps`, `math`, `math/bits`, `net/mail`, `net/url`, `os`,
  `slices`, `sort`, `strconv`, `strings`, `text/tabwriter`, `time`, `unicode` and `unicode/utf8`.
- Generic go-yaml functions are missing: `codec.CustomUnmarshaler`, `codec.CustomMarshaler`,
  `codec.RegisterCustomMarshaler`, `codec.RegisterCustomUnmarshaler`, `token.MeasureOrigin` and
  `token.TrailingBreaksIn`. The `selfdecode` recipe uses one, so the menu leaves it out.
- The code is interpreted. It runs slower than compiled Go, which is noticeable only on large documents.
