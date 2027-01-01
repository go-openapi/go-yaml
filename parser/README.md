# parser

The parser reads the tokens of the scanner and builds the nodes of package `ast`, as a tree (`Parse`) or one node at a
time (`Walk`).

This document is for maintainers. It holds the reasons, the rejected alternatives and the measurements that the code
comments leave out. Each number carries the date of its measurement: measure again before you quote one.

## State through the descent

`context` is passed by value. It is six words: `tokenRef`, `path`, the two flow flags packed with `depth`, `arena`,
`lineComments` and `keyBase`. Copying it costs less than the heap allocation and collection a pointer would need.

The contexts share one pointer, `tokenRef`, because every reader of a run must see its position move. `Parser.refs`
holds one `tokenRef` per depth. The parse is depth first and reads at most one group at each depth, so a document
nested N deep needs N references, however many groups it has. `refs` holds pointers, so that growing the slice does not
move a reference in use.

`tokenRef.at` runs about five times per token (September 2026). Its slow path, `draw`, is a separate function so that
`at` stays inlined. `idx`, `cur` and `held` come first in the struct so that the fast path reads one cache line: with
`held` at offset 64, the fast path straddled two.

The `Parser` holds the state that mapping, sequence and the property rules all read (`descentState`, `anchorTable`).
It is not in `context`, so no step passes it down.

## Siblings are a loop

`parseMap` reads its entries in a loop over `parseMapEntry`. Do not make it recursive. A version that recursed once per
sibling built a whole `MappingNode` at every level to keep only its `Values`, so a mapping of N keys took N recursions
and O(N²) slice copies. `TestParseScalesLinearlyInWidth` (`scaling_test.go`) checks that the cost per entry stays flat
over a 16x range of widths. The recursive version raised it nine times.

The loop needs one extra branch in `parseMap`, which gives a foot comment to the last entry.

`descentState.entries` and `seqEntries` hold the entries of every open collection, innermost last. Each collection
copies its run out once, at its final length. Growing each collection's slice an entry at a time was 96-99% of what
`runtime.growslice` copied during a parse: 1,385K of 1,389K on canada_geometry (September 2026).

## A built token stays out of the run

`createImplicitNullToken` and `resolveTimestamp` build tokens that the source does not hold. Neither is put into the
run, because the descent would read it again: only the node built from it needs the token. For that reason, the parser
has no `insertToken`.

## Which layer makes a check

- `maxNesting` caps the depth in the parser, though the parse could read any depth. The decoder builds a Go value by
  recursion, and 10 KB of `[` nest 10,000 deep. With the cap in the parser, the walk, the tree decoder and `ToJSON` stop
  at the same level of the same document.
- The parser decides whether `<<` is a merge key (`mergeKeysInForce`), because that depends on the YAML version. The
  scanner cannot decide it: a `%TAG` line can redefine the `!!` handle, and the scanner does not read those lines.
- The parser records a repeated key in the `key.Ledger` and goes on. An error would also stop a linter, a renderer or a
  colorizer, so each reader decides whether to reject the document (`ast.FirstRefused`).

## Naming a collection key

`recordBuiltKeyOnce` names a collection key once its entry is complete, because the key is empty until then. Three ways
to name it earlier were tried, and all three were wrong:

- the first token names every sequence key `[` and every block mapping key `:`;
- with no name at all, the check does not run, and the walk merges two equal keys and drops the first value;
- the source text makes two keys of `[a]` and `[ a ]`, which the walk merges anyway, and drops the first value.

A collection key has no path either: neither YAMLPath nor JSON Pointer can write one.

## The walk's memory

A walk holds the tokens from the tape's tail to the scanner. `readTo` sets the tail from the outermost run and not from
the current token. The descent still needs the tokens of every open level: `parseMapEntry` reads its key's group again
after it has parsed the value.

`holdRun` and `releaseRun` keep the chunk where a construct began, one chunk per open level, so the memory of a walk
grows with depth and not with length. They pass a sequence number, because an undo func would be a closure that
escapes to the heap. On citm_catalog those closures took about 1 MB, 14% of the conversion's allocations (September
2026).

`releaseSkipped` moves the tail for a node the visitor skipped. Without it, a walk whose visitor skips the root or stops
early holds every token to the end of the stream. On 20,000 flat keys, that doubled the bytes the walk allocated and
made 4.6 times as many allocations.

The walk rewinds the node arena once it has passed a node to the visitor, so a later node takes its cell. Two rules
follow:

- never key a map on a node pointer across a walk. Over 12,597 corpus documents, a map keyed on `ast.Node` counted
  5,226 nodes twice, and `transform` found 610 of 88,473 pieces whose node had been overwritten. Return `ErrKeepNode`
  to keep a node.
- record an anchored node when its anchor closes, as `keepAnchorIdentity` does. After that, `AliasNode.Target` points at
  a reused cell, and `&a [a, b]` reads back as `seq()`.

## Reading one token at a time

`reader.fill` passes the grouper one token at a time. The grouper is a state machine, so it needs no batch of tokens,
and no copy from one slice to another on every fill. The scanner also never reads further than the descent asks, so a
stage can query the scanner about the current token.

The grouper holds the tokens back to the start of any open flow collection, because that collection may turn out to be a
key. `groupingHeld` (`grouping_test.go`) measures it: a block mapping of 50,000 keys holds a handful of tokens, and a
flow sequence of 30,000 members holds every token. Nothing else in a walk grows with the length of a document.
