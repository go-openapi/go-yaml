# YAML benchmark workloads

The benchmarks read these seven documents. Four come from the corpus that JSON
parsers are usually compared on. The fifth is an OpenAPI specification, the kind of
document go-openapi reads. The sixth is that specification with comments added, and
the seventh is `citm_catalog` in flow style.

| file | shape | bytes |
|------|-------|------:|
| `canada_geometry.yaml.gz` | deep sequences of floats (geo coordinates) | 398,206 |
| `citm_catalog.yaml.gz` | wide mappings of short string values | 588,395 |
| `golang_source.yaml.gz` | deeply nested tree (a Go AST dump) | 3,790,249 |
| `twitter_status.yaml.gz` | unicode-rich strings, mixed shapes | 506,987 |
| `azure_swagger.yaml.gz` | an OpenAPI 2.0 specification | 544,150 |
| `commented_swagger.yaml.gz` | the same specification, annotated | 601,617 |
| `citm_catalog_flow.yaml.gz` | `citm_catalog` in flow style | 720,341 |

## Origin

The JSON originals live in `go-openapi/core` at
`json/testdata/workloads/{standard,additional}/`, and benchmark the JSON lexer and
parser of that repository. `standard/SOURCE.md` there gives their origin: the `encoding/json/v2` reference corpus, BSD-licensed, Copyright The
Go Authors.

Only the YAML is stored here. To generate it again, you need a checkout of `go-openapi/core`
beside this one:

```sh
cd internal/analysis/workloads
go run ./gen -json ../../../../core/json/testdata/workloads -out testdata
```

`gen/main.go` rewrites the files as described below.

`commented_swagger.yaml.gz` and `citm_catalog_flow.yaml.gz` do not need
that checkout: `gen` builds them from the stored `azure_swagger.yaml.gz` and
`citm_catalog.yaml.gz`. Leave `-json` out to rebuild only those two.

```sh
go run ./gen -out testdata
```

## How they were rewritten

JSON is YAML, so the parser could read the original files, but they hold only flow
collections and double-quoted scalars. `gen` decodes each file with `encoding/json`,
keeps the order of the keys, and writes it with `yaml.Marshal` from a
`yaml.MapSlice`. The result looks like YAML written by hand: block mappings and
sequences, plain scalars, and quotes only on the scalars that need them.

The YAML differs from the JSON in two ways:

- **CRLF becomes LF inside a scalar.** YAML normalizes line breaks, so a string
  with `\r\n` does not read back the same. This changes 7 strings in
  `twitter_status`.
- **A string that would resolve to something else is double-quoted.** `088253`
  written plain is a string to this library and the integer 88253 to
  `go.yaml.in/yaml/v3`. This quotes 4 strings in `twitter_status`, all colour codes.

`gen` then decodes the YAML with `go.yaml.in/yaml/v3`, so that the check does not
depend on the parser under test. It compares the result with the JSON decoded with
`encoding/json`. It converts every number to a `float64`, and applies the two
changes above to both sides. All five files compare equal.

## The commented workload

The five documents above come from JSON, so they hold no comment and do not measure
the code that reads comments. That code can cost a lot: on a mapping of 5,000
entries with a comment on every line, a parse that keeps the comments retains 74%
more memory.

`commented_swagger.yaml.gz` is `azure_swagger.yaml.gz` with comments added
by `gen/comments.go`. It has 37,035 tokens:

| | count |
|---|---:|
| comment tokens | 1,563 (4.2% of tokens) |
| line comments | 655 |
| comments on a line of their own | 908 |
| foot comments, which follow the block they belong to | 193 |
| head comments filed under `SequenceNode.ValueHeadComments` | 70 |

`gen` adds five kinds of comment, at intervals chosen so that they rarely meet: a
block at the top of the file, a heading before a section, a heading before a
sequence entry, a note at the end of a value's line, and a remark at the end of a
block. It counts lines to place them and draws nothing at random, so it always
writes the same file.

The headings before sequence entries fill `SequenceNode.ValueHeadComments`, a slice
with the same indexes as `Values`. No other comment goes there, so the slice is
empty in every other workload.

The parser reads a foot comment after the end of its block, and adds it to an entry
it has already finished. So it cannot return the last entry of a block before it has
read the next token.

`gen` decodes both documents with `go.yaml.in/yaml/v3` and compares them, to check
that the comments change no value. It does not store a file that differs.

## The flow-style workload

The other six hold almost no flow collection with entries. `citm_catalog`,
`golang_source` and `twitter_status` have thousands of `[]`, and a few collections
of one element. They do not measure the code that reads the entries of a flow
collection, which JSON read as YAML depends on.

`citm_catalog_flow.yaml.gz` is `citm_catalog.yaml.gz` rewritten by
`gen/flow.go`, with every collection in flow style, the top-level mapping
included:

| | count |
|---|---:|
| flow mappings | 10,937 (25,869 entries) |
| flow sequences | 10,451 (11,908 elements; 8,695 empty) |
| lines | 22,694, none over 80 columns |

A collection that fits in 80 columns is written on one line,
`{areaId: 205705999, blockIds: []}`. A longer one opens a line for each entry,
indented two spaces past its bracket, with a `,` after every entry but the last.
yaml.v3 writes each scalar, so a scalar is quoted wherever a plain one would end
at a flow indicator or read as another type.

The top-level mapping is a flow mapping too, so the file opens with `{` and
closes with `}` at column 0. Under a block mapping, a flow value closed at
column 0 is not valid YAML: every line of a flow collection in a block value
must be indented past the block. yaml.v3 and goccy/go-yaml read that form
anyway; this library and the YAML reference parser reject it.

`gen` compares the value with the source's, through yaml.v3, and does not store a
file that differs.

## The stress documents

`testdata/stress/` holds eight documents that are difficult to parse, and unlike real files.
`workloads.Stress()` returns them. `workloads.All()` leaves them out, because a mapping of fifty
thousand keys would distort an average over ordinary documents.

They test the token store, which reclaims tokens behind the parse. The seven ordinary documents
do not: none holds an anchor, only `citm_catalog_flow` holds flow collections with entries, and
their widest level has 1,789 entries.

| document | bytes | tokens | widest map | widest seq | depth | anchors | peak | × source |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `flow_wide` | 270,007 | 60,003 | 1 | **30,000** | 4 | 0 | 11.2 MB | 43× |
| `flow_nested` | 75,190 | 72,900 | 300 | 1 | **123** | 0 | 14.5 MB | **197×** |
| `flow_long_scalars` | 466,810 | 2,403 | 1 | 1,200 | 4 | 0 | 1.7 MB | 4× |
| `anchors_far` | 262,940 | 64,014 | 8,002 | 0 | 6 | 1 | 14.4 MB | 56× |
| `anchors_many` | 226,890 | 56,000 | 8,000 | 0 | 6 | **4,000** | 12.4 MB | 56× |
| `anchors_nested` | 74,182 | 23,200 | 1,600 | 2 | 11 | 2,400 | 5.0 MB | 69× |
| `map_wide` | 1,150,000 | 150,000 | **50,000** | 0 | 3 | 0 | 36.6 MB | 33× |
| `comments_dense` | 1,161,001 | 18,183 | 61 | 0 | 3 | 0 | 4.8 MB | 4× |

These figures come from a parse that keeps the comments.

Each document tests one case:

- **`flow_wide`**: one flow sequence of 30,000 members. The collection ends with the document, so
  the store can reclaim nothing before the end.
- **`flow_nested`**: flow collections 120 deep. The parser keeps a token for every open level, and
  this document has the most levels. Its peak is 197 times the source, the highest ratio here.
- **`flow_long_scalars`**: 466 kB in 2,403 tokens, or 194 bytes a token. It has few tokens and many
  bytes, the opposite of `flow_nested`, so the two together test a limit in tokens and a limit in
  bytes.
- **`anchors_far`**: the anchor is the first entry and the alias is the last, so the store must keep
  the anchored node for the whole document.
- **`anchors_many`**: 4,000 anchors spread evenly, each with an alias right after it. The store
  should keep none of them for long.
- **`anchors_nested`**: anchors inside anchored subtrees, four deep, with aliases inside and outside.
  The store must count the anchors still open: a flag is not enough.
- **`map_wide`**: one mapping of 50,000 keys. The parser gathers the entries of a level before it
  builds the node above them, so here it gathers the whole document.
- **`comments_dense`**: runs of 300 comment lines between entries. The parser looks past a comment
  to the next token, with no limit on the distance.

`gen/stress.go` builds them without any source file, so `go run ./gen -out testdata` writes the same
bytes each time. `TestEveryStressDocumentParsesAndSettles` checks that each one renders and parses
back, as `TestEveryWorkloadParsesAndSettles` does for the ordinary documents.

## The gzip container

`gen` compresses at level 9, with no modification time and the operating system byte
set to 255, so the files do not depend on the machine. They still depend on the
compressor: Go's `compress/flate` and zlib encode one stream differently. The
content is the same, and the tests read only the content.
