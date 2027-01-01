# Design notes - the YAML scanner

This document explains how the scanner is built: its layers, its two buffers, how it computes the position and the
extent of a token, and its memory layout. It gives the measurements behind each choice. [`doc.go`](doc.go) documents the
package for its callers, and [`README.md`](README.md) holds notes on single functions.

Read it before you change this package.

The scanner reads bytes and returns tokens. The parser builds the nodes, resolves the anchors and reads the `%YAML`
directive.

---

## 1. Principles

1. **Point into the source, do not copy it.** `Init` takes the caller's bytes without copying them, and a token's
   `Value` is normally a slice of them. Only a scalar that the scan must rewrite gets a buffer: one with an escape, a
   folded break or a chomped tail.
2. **Hold one or two tokens.** The scan returns each token as soon as it cuts it. `Context.pending` never holds more
   than two, whatever the length of the document. `TestBufferHoldsTwoTokens` checks that bound.
3. **Reject early, and name the character.** The scan stops at the first byte that the YAML 1.2 grammar does not admit,
   with its position and the text around it. See section 8.
4. **Do as little as possible per character.** The scan loop runs for every character, so move work from the character
   to the token, and from the token to the document.

Principles 1 and 4 conflict. To keep a token's text as a slice of the source, the scan must track where that slice
starts and ends, for every character. Section 4 explains how it does that with one addition.

---

## 2. Layers

```
                  parser  (package parser)
                     |  pulls one token at a time
                     v
   +--------------------------------------------------+
   |  Scanner            scanner.go                    |
   |    Init, SetSchema, Tokens, NextToken, Err        |
   |    scan()  - the per-character loop and its switch|
   |    the scanXxx functions, one per indicator       |
   +---------------------+----------------------------+
                         |
   +---------------------v----------------------------+
   |  Context            context.go                   |
   |    the tokens read and not yet returned           |
   |    facts about the tokens already returned        |
   |    the open block scalar                          |
   +---------------------+----------------------------+
                         |  embeds, at offset 0
   +---------------------v----------------------------+
   |  cursor             cursor.go                     |
   |    src, idx, size   - the source and the position |
   |    buf              - the value being built       |
   |    originStart/End  - the text being read         |
   +--------------------------------------------------+

   swar/                 masks over eight bytes at a time
   internal/probe        counters and invariants, compiled out without -tags yamlprobe
   internal/testscanner  loads the workloads for the tests
```

`token.Token` is a 56-byte value. `token.Position` takes 16 bytes of it, and packs the line, the column, the offset and
the indentation (section 6).

---

## 3. The scan loop

`Scanner.scan` reads one character, dispatches on it, and returns as soon as it has buffered a token. The cursor stays
in place, so the next call continues from there. Two entry points call it:

- `NextToken` returns one token at a time. The parser uses it.
- `Tokens` returns an `iter.Seq`, and passes each token to the loop without buffering it.

`TestPushAndPullAgree` checks that both return the same tokens.

`Tokens` is faster by 15 to 20 ns a token: -9.98% (geometric mean) over the twenty-six benchmark shapes, n=10. The gain
per token is constant, so the percentage depends on the cost of the token: 20.8% on `flow`, at 87 ns a token, and 4.4%
on `blockscalars`, at 471 ns. For each token, `NextToken` adds a call, a new entry into `scan`, an append to `pending`
and a copy out of it.

Moving the parser to `Tokens` would gain little: a whole parse of `golang_source` costs 382 ns a token, so 16 ns is
about 4% of it. `internal/analysis/pull_bench_test.go` measures another thing: the cost of `iter.Pull` over `Tokens`,
about 62 ns a token.

`updateIndent` runs before the switch, for every character. It tracks the indentation of the current line and sets
`indentState` to Up, Down, Equal or Keep. The loop ends a block construct on Down.

Most cases of the switch call a `scanXxx` function. It returns true when it has read the character. Otherwise the
character goes to the plain scalar code at the bottom of the loop. A case that rejects the character returns an error
that carries the token.

---

## 4. The text of a token

Each token records the text it was written as, with its indentation and line breaks. The scan does not copy that text:
`cursor.originStart` and `cursor.originEnd` delimit it in `src`. `addOriginBuf` moves `originEnd` for each character,
and `cursor.origin` slices the source. This holds for 107,805 of 107,811 reads over the fuzz corpus.

The exception is a line whose trailing spaces are cut. `removeRightSpaceFromBuf` removes the end of the text and the
scan reads on, so the text has a gap and is no longer one slice of the source. The first cut copies the text to
`originCopy` and sets `originCut`. Later characters are appended to that copy. Read the text through `cursor.origin`,
which handles both cases.

Keep `addOriginBuf` small enough to inline. A version that appended each character to a buffer took 8% of the scanner's
time. The compiler did not inline it, at a cost of 106 against a budget of 80. `addOriginWide` handles multi-byte
characters and cut text, about one byte in a thousand, and is marked `//go:noinline` to keep `addOriginBuf` within the
budget.

---

## 5. The value buffer

`cursor.buf` holds the value of the current token when the scan must rewrite it. `cursor.notSpaceCharPos` is the length
of that value without the whitespace at its end.

- **Outside a block scalar**, `notSpaceCharPos` equals the length of the buffer minus its trailing whitespace and the
  break that `scanNewLine` appends to fold a line. A scan back over the buffer, once per token, could replace the update
  made for each character. We estimate the gain at 1%, and have not done it.
- **Inside a block scalar**, two places set `notSpaceCharPos` directly: `updateNewLineInFolded` keeps the space that
  folds a line, and the tab at the end of a content line is dropped. The bytes alone do not show whether a break folds
  or is kept, so keep the field there.

`bufferedSrc` cuts the buffer at `notSpaceCharPos`, then applies the chomping indicator of the block scalar.

Clear the buffer and `notSpaceCharPos` together, as `bufferedToken` does. If `notSpaceCharPos` stayed past the end of an
emptied buffer, `buf[:notSpaceCharPos]` would read bytes of the previous token. The `buf.notSpaceCharPos<=len(buf)`
probe checks this.

---

## 6. Positions and extents

Lines and columns count from 1, and offsets from 0. The scanner holds all of them in `int`, the type that `len` and
`utf8.RuneCount` return, so it converts nothing while it counts.

`token.Position` stores `Line` and `Column` as int32, and packs `Offset` in 40 bits and `IndentNum` in 24. Only `posInt`
and `token.At` narrow an `int` to these types. `Init` rejects a source whose positions would not fit:

- a source longer than `maxSourceLen`, 1 TiB less one byte;
- a line of 2 GiB or more;
- a line that opens with 2^24 blanks or more;
- more than `math.MaxInt32 - 1` line breaks.

`lineLimits` checks the last three, and returns at once for a source under 16 MiB. These limits are the reason why
`.golangci.yml` excludes gosec's G115. See [`source.go`](source.go).

Two points to know before you change a position:

- **The offset of a plain scalar is not the cursor.** The scan cuts a plain scalar after it has checked that the next
  line does not continue it, so the cursor is already past the scalar. `cursor.textAt` finds the value in the source and
  returns its offset. A folded value is not in the source: its offset is the start of the origin plus its leading
  whitespace.
- **The scanner computes the extent without reading the text again.** `Context.bufferedToken` adds the length of the
  origin to its start, and takes the end line from its caller. Block scalars and cut origins go through
  `token.MeasureOrigin` instead. The `token.extentMatchesTheOrigin` probe compares the two.

---

## 7. Memory layout

One `Scanner` and one `Context` exist per document. Three layouts were measured with `BenchmarkScannerNextToken`, in
`sec/token`, over its twenty-six shapes:

| change | effect per token | kept |
|---|---|---|
| group the one-byte fields | **-2.82%**, twelve shapes faster, none slower | yes |
| hold the counters in int32 | +0.23%, not significant | no |
| put `cursor` first, and order its fields by how often the scan reads them | **-1.11%**, thirteen shapes faster, two slower | yes |

`cursor` is at offset 0 of `Context`. The fields that the scan uses for every character come first: `src`, `buf`, `idx`,
`size`, `originEnd` and `notSpaceCharPos` fill the first 72 bytes. `raw` and `originCopy` come last, because the scan
reads them once per line or once per token. The other structs of the package order their fields by width.

Grouping the twelve per-character fields of `Scanner` and moving `ctx` behind them measured +0.49%, and was not kept.
That test made two changes at once, so either one may still be worth a try.

**Do not trust a change of 1 to 4% on one shape.** Adding a file to the package moves the `commented` shape by about 3%,
with the same instructions per token. Read the geometric mean over the twenty-six shapes. To show that a change is
neutral, compare the instructions (section 11.2).

---

## 8. Errors

`Init` checks the whole source with `validateSource`, and the first read returns the error. It checks:

- the limits of section 6;
- that every character is in YAML 1.2's `c-printable`. Some characters outside it are valid inside a quoted scalar only,
  such as DEL: `validateStream` records their offsets, and the scan rejects those it meets elsewhere;
- that every byte belongs to a character. This check reads the string and not the runes, because an invalid byte decodes
  to U+FFFD, which is a valid character.

The `scanXxx` function that reads a character reports every other error, through `ErrInvalidToken`. The error carries
the token, so the parser can give its position. After an error, the scanner returns the tokens it had read, then the
token of the error, then nothing. `Err` returns the error.

Some rules of the grammar surprise readers:

- A byte order mark is valid only before a document. `nb-char` excludes it, so no node may hold one.
- A tab is never indentation. `s-indent(n)` allows spaces only.
- The later lines of a flow collection must be indented past the line that opened it. `SetLaxIndent` removes this check.
- The digits of an escape must name a character, so half of a surrogate pair is an error. See `escapedRune` in
  [`string.go`](string.go).
- A tag must match the grammar, which excludes `!<>`. See [`tagtext.go`](tagtext.go).

---

## 9. Probes

`internal/probe` counts events and checks invariants. Without `-tags yamlprobe`, `probe.Enabled` is a false constant,
and the compiler removes every `if probe.Enabled { ... }` block.

`probe.Check` counts how often an invariant fails. `probe.Count` counts work, which does not depend on the machine: use
it to check that a parse stays linear.

`stateLedger`, in `internal/ledgers/scanner`, records the number of failures of each check. Each count is 0, and a count
that moves fails `TestStateLedger`:

| probe | checks that |
|---|---|
| `buf.notSpaceCharPos<=len(buf)` | `notSpaceCharPos` stays inside the buffer (section 5) |
| `buf.notSpaceCharPos==trimmed/plain` | outside a block scalar, it equals the trimmed length of the buffer |
| `buf.notSpaceCharPos==trimmed/block` | the same, inside a block scalar |
| `token.extentMatchesTheOrigin` | the computed extent equals the measured one (section 6) |
| `indent.indentNum==column-1/spaces`, `/tab` | the indentation count follows the column |

    go test -tags yamlprobe -run TestStateLedger ./internal/ledgers/scanner/

Place a probe after the assignments it reads. A check of `offset == ctx.idx` placed before the assignment of the offset
reported 394,369 failures, all false.

---

## 10. Fast paths

`swar/` reads eight bytes in one word and returns a mask with one bit set per byte that matches. The caller writes the
loop. Every function of the package must inline, and `TestInlinable` checks it. Do not move a loop into `swar`: in the
JSON lexer that this technique comes from, a function with its loop cost 98 against the budget of 80, and was slower.

Three functions use it:

- `firstUnprintable` looks for control characters.
- `indentRun` finds the end of the spaces that open a line. The README explains when it reads whole words.
- `alnumRun` finds the end of a run of letters and digits in a plain scalar, and `takeAlnumRun` reads the run at once.

The character loop moves `idx`, `column`, `originEnd`, `indentNum`, `isFirstCharAtLine` and `notSpaceCharPos` together,
one character at a time. Code that skips several characters must update each of them, as the loop would. Three faults to
avoid:

- leaving `originEnd` behind makes the extent of the token too short;
- a mask that borrows between bytes finds the first match too late;
- skipping while `isFirstCharAtLine` is true and the column has advanced moves the start of a token on a blank line.

`scanDoubleQuote` repeats the same three statements for the seventeen escapes that stand for one character. Keep the
switch. Two shorter versions were measured, and both were slower: a lookup table behind a five-case switch, by 3.1% per
token on `escaped-dense-1000` (p=0.047, n=12), and a switch that sets only the character, by 1.2% (geometric mean,
p=0.003, n=10). Go compiles the switch to a jump table with the constants in the instructions. Each alternative adds a
load or a branch per escape.

---

## 11. Changing the scanner

### 11.1 Any change

1. Run `go test ./...` from the root of the repository, and in `internal/testintegration`. The parser, the AST and the
   conformance suites all depend on the tokens.
2. Run the probes: `go test -tags yamlprobe ./internal/scanner/ ./internal/ledgers/scanner/`. A count that moves is a
   defect, or a ledger entry that needs its reason written down.
3. Run `golangci-lint run` from `internal/scanner`, which has its own `.golangci.yml`.

### 11.2 A change for speed

Alternate one run of each version in the same session. Do not compare with numbers recorded earlier: a comparison of
single runs moved by 13% on a benchmark that the change could not affect.

    go test -run=XXX -bench=BenchmarkScannerNextToken -benchmem -count=1 ./internal/scanner/

Read `sec/token` before `sec/op`: a change that returns fewer tokens lowers `sec/op` without making the scan faster.
Read the geometric mean before any single shape. To show that a change is neutral, compare the instructions:

    go test -c -o scanner.test ./internal/scanner/
    go tool objdump -s 'scanner.\(\*Scanner\).scan$' ./scanner.test

### 11.3 A new error

Return the error from the `scanXxx` function that reads the character, through `ErrInvalidToken`, and give it the token
so that the error has a position. Use the words of the existing messages for the same fault. Then read
`internal/testintegration/yamlcorpus/stance.go`: it records which documents the library accepts, and your change may
move that line.

### 11.4 A new field

Choose its place by how often the scan reads it:

- for every character: [`cursor`](cursor.go), among the first fields. Measure the change as in section 7;
- for every token: [`Context`](context.go);
- once per document: [`Scanner`](scanner.go).

---

## 12. Source files

| File | Content |
|------|------|
| `scanner.go` | `Scanner`, its exported methods, `scan` and its switch, positions |
| `context.go` | `Context`: the pending tokens, facts about earlier tokens, the open block scalar |
| `cursor.go` | `cursor`: the source, the position, the two buffers, and the methods called for each character |
| `source.go` | `maxSourceLen`, `lineLimits`, `validateSource`, `posInt` |
| `printable.go` | `c-printable`, the byte order mark, `validateStream` |
| `plain.go` | runs of letters and digits in plain scalars |
| `string.go` | single and double quoted scalars, escapes |
| `multiline.go` | block scalars: the header, the content, `MultiLineState` |
| `indent.go` | `IndentState`, the indentation of a line, the flow and continuation checks |
| `blanks.go` | whitespace, line breaks, tabs, and the run of spaces that opens a line |
| `tag.go`, `tagtext.go` | tags, and the grammar of their text |
| `anchor.go`, `comment.go`, `directive.go`, `document.go`, `flow.go`, `map.go` | one construct each |
| `invalid.go` | the indicators that no other function reads |
| `error.go` | `InvalidTokenError` |
| `swar/` | masks over eight bytes at a time |
| `internal/testscanner/` | loads the workloads for the tests |
