# scanner

The scanner splits the source bytes into tokens. It handles indentation and quoting.

This document is for maintainers. It holds the reasons and the measurements that the code comments leave out.
[DESIGN.md](./DESIGN.md) describes the design.

A token is small enough to pass in registers (see [`token/README.md`](../../token/README.md)). The scanner keeps every
other fact in its own state.

## Ledgers

`internal/ledgers/scanner` holds the scanner's four defect ledgers and the tests that check them.
`internal/scanner/internal/testscanner` holds `WorkloadDocs`, which the benchmarks and the property tests read.

## One buffer under two types

`Scanner.Init` takes a `[]byte` and makes a string of it with `nocopy.String`. `Context.reset` then takes the bytes
back with `unsafe.Slice`. Neither call copies, and the scanner needs both types:

- `token.Token.Value` is a string. The value of a scalar that needs no rewriting is `src[a:b]`, which costs nothing.
  With a `[]byte` alone, each of those tokens would need its own `nocopy.String`.
- `binary.LittleEndian.Uint64` takes a slice. `Scanner.indentRun` (`blanks.go`) and `Scanner.alnumRun` (`plain.go`)
  use it to read eight bytes at a time.

Both views share the caller's slice, so the caller must not write to it while its tokens are in use.

`firstUnprintable` (`printable.go`) takes a third view of the same bytes, because `validateStream` runs in `Init`
before `Context.reset` has made one.

## `scanner.go`

- `Scanner.quoted` is a buffer that the scanner reuses for each scalar it must rewrite. It keeps the size the last one
  needed. A new buffer for each scalar cost one or two allocations per escape, as the slice doubled. A scalar with
  nothing to rewrite does not use it: its value is a slice of the source.
- `Scanner.column` counts characters, and `cursor.idx` counts bytes. They differ when the source is not ASCII.
- `Scanner.ctx` holds the context by value. `Scanner.Reset` clears it and keeps its buffers, and `Init` calls `Reset`
  first.

## `context.go`

`firstLineIndentColumnByOpt` looks for the digit itself instead of calling `strconv.ParseInt`. Most block scalar headers
are a plain `|` or `>`, with no digit, and `ParseInt("")` allocates a `*strconv.NumError` to report that.
`validateIndentColumn` makes the call once per character of content: with `ParseInt`, it made 95% of the scanner's
allocations on block scalars.

The scanner has one cursor, in `Context`. `Scanner` once had its own `source`, `sourceSize`, `sourcePos` and
`offset`, which copied `Context.src`, `size` and `idx`. Over the fuzz corpus, 395,323 checks of each pair found no
difference, so the copies were removed. `stateLedger` counts the differences in the pairs that remain. A count that
goes up shows a broken invariant, and a count that goes down may show a field to remove.

## `blanks.go`

`indentProbe = 4` is the number of spaces the scanner counts one at a time before it reads whole words.
`indentEager = 4` is the depth of a line that makes it skip that count on the lines after.

Over the analysis workloads, a run of indentation is 14.5 spaces long on average. 61% of the runs are longer than eight
spaces, and reading words is faster for those. 17% are four or shorter, and for those counting the spaces is faster.

The first space of a line does not show how long the run is, but the line before it does: a document that has indented
one line by four spaces usually indents the next ones too. So the scanner counts spaces until the document shows one
deep line, and reads words from then on. Counting on every line would cost four comparisons per line of a deep
document.
