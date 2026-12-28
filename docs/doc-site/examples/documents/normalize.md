---
title: Normalize a document for YAML 1.2
weight: 60
description: |
  Strip the comments, write every quoted scalar in one style, and spell each
  scalar so that YAML 1.1 and YAML 1.2 read it alike, with transform.Normalize.
---

The task: a configuration file written for YAML 1.1 goes to readers that may
use either version. Under YAML 1.2, `yes` and `on` are strings, `1_500.50` is a
string, and `2001-12-14` is a string. Under 1.1 they are a boolean, a float and
a timestamp. Rewrite the file so that every reader gets the same values, and
leave the rest of the layout as written.

## The file

{{< code file="documents/normalize/example_test.go" lang="go" region="source" >}}

## Normalize it

{{< code file="documents/normalize/example_test.go" lang="go" region="normalize" >}}

{{< code file="documents/normalize/example_test.go" lang="yaml" output="Example" >}}

[`transform.Normalize`](../../../features/documents/transform/) returns one transformer
for [`transform.Walk`](../../../features/documents/transform/). Each option adds one
rewrite, and all of them run in the same pass:

- `StripComments()` drops each comment. A comment on a line of its own goes
  with its line; a comment after a value goes with the spaces before it.
- `QuoteStyle(SingleQuote)` writes each quoted scalar in single quotes. A
  value that single quotes cannot hold on one line, such as one with a `\n`
  escape, stays in double quotes. `note`, written in double quotes over two
  lines, becomes a `>-` block, which reads back the same value.
- `CanonicalScalars()` resolves each plain scalar under the document's version
  and writes it in a spelling both versions read alike: `yes` and `on` become
  `true`, `0x03` becomes `3`, `1_500.50` becomes `1500.5`, and the timestamp
  gains the `!!timestamp` tag YAML 1.2 needs. `!!map` goes, because the mapping
  is a mapping without it. `!!str 1` becomes `'1'`.

Plain scalars stay plain, and the indentation and line breaks stay as written.

## Read it back

{{< code file="documents/normalize/example_test.go" lang="go" region="readback" >}}

{{< code file="documents/normalize/example_test.go" lang="text" output="Example_readsAlike" >}}

The source reads two ways. The normalized document reads one way under either
version.

## Limits

- **A float keeps its text where both versions read it alike.** `1.50` stays
  `1.50`. A float that one version reads as a string is rewritten with its
  digits kept, and with the signed exponent YAML 1.1 needs: `1e3` becomes
  `1.0e+3`.
- **A tag with a meaning stays, and so does its scalar.** `!!binary`,
  `!!timestamp`, `!!merge` and a local tag such as `!foo` are left as written.
  A tag written before an anchor, as in `!!int &a 0x10`, stays too: write the
  anchor first, `&a !!int 0x10`, and the tag goes.
- **The `%YAML 1.1` line stays.** Remove it yourself if the readers should
  apply YAML 1.2 rules to text added later.
