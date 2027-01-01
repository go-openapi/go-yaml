# Conformance harness

Read this before you fix the parser, the scanner or the renderer.

This module checks the library against YAML documents that the generator in
[conformance-suites](https://github.com/go-openapi/conformance-suites) draws at random. It also checks the library and
the generator against a recognizer compiled from the YAML 1.2 grammar. The YAML Test Suite holds about four hundred
documents written by hand, and this harness explores the documents around them.

It is a separate Go module. Run the commands below from `internal/testintegration`.

## Known defects

Three lists in `yamlgen/ledger_test.go` record the known defects. All three are empty today.

| list | the library | an entry names |
|---|---|---|
| `ledger` | rejects a valid document, or reads or renders it wrongly | a shape the generator draws, as a predicate |
| `lax` | accepts a document that is not YAML 1.2 | a document found by mutation |
| `strict` | rejects a valid document that the generator does not draw | a document found by hand |

`ledger` names a shape because the generator draws different documents on every run. `strict` exists because the
harness cannot find the shapes its own generator never draws.

```sh
go test -v -run 'WronglyAccepted|ValidDocuments' ./yamlgen/
```

This command logs each `lax` and `strict` entry that is still wrong. Pass `-v`: without it, `go test` hides the log.
It logs `NOW REFUSED` or `NOW READ` for an entry that is fixed.

## Fixing a defect

1. Reproduce the defect with its document alone. A `ledger` entry names its test in `defects_test.go` as its `Pin`. A
   `lax` or `strict` entry holds the document itself.
2. Fix the library.
3. Delete the entry from its list, and move its test from `defects_test.go` to `fixed_test.go`.

Do not leave the entry of a fixed defect in place: the property tests skip every document it matches. `TestMain` counts
how often each `ledger` entry is drawn and how often it diverges, and fails the run on an entry that is drawn many
times and never diverges.

## Finding more defects

Both searches are behind a flag, because a search that finds a new defect would otherwise break the build at random.

```sh
# valid documents that the library rejects, or reads as the wrong value
go test -run TestInvariant ./yamlgen/ -args -yamlgen.invariants -rapid.checks=100000

# documents that are not YAML 1.2 and that the library accepts
go test -run TestEveryDocument ./yamlgen/ -args -yamlgen.laxity -rapid.checks=100000
```

Keep the custom flags after `-args`, so that `go test` passes them to the test binary unchecked.

A failure comes reduced to the smallest document that still shows it, with a test case to paste. Some shapes come up a
few times in 100,000 draws, so a short run that passes does not rule them out.

## Checking a finding

The recognizer is package `yaml` of conformance-suites, compiled from the 211 productions of the YAML 1.2 grammar. It
shares no code with the library or the generator, so it can settle which of the two is wrong. It can also be wrong
itself:

- A `ledger` entry relies on the recognizer to accept the document.
- A `lax` entry relies on it to reject the document, which needs more proof. It once rejected a compact collection
  under a wider parent, which the library's renderer writes and every other parser reads. Each `lax` entry names the
  production its document breaks: check that production in the specification.

A grammar covers syntax only. The recognizer accepts a document with an undeclared alias, a repeated key or a tag that
does not fit its node.

## Files

| file | content |
|---|---|
| `yamlgen/ledger_test.go` | `ledger`, `lax` and `strict` |
| `yamlgen/defects_test.go`, `yamlgen/fixed_test.go` | one test per open defect, one per fixed defect |
| `yamlgen/invariants_test.go`, `yamlgen/invariance_test.go`, `yamlgen/roundtrip_test.go` | the property tests |
| `yamlcorpus/stance.go` | `GoYAML`, `GoYAML11`, `GoYAMLParser` and `Departures`, the choices this library makes where YAML leaves one |
| `yamlcorpus/testdata/` | a copy of the stored corpus, which `internal/fuzzseeds` reads |

`TestRenderWritesValidYAML` checks that the renderer writes valid YAML. `TestEveryEmittedDocumentIsValidYAML` checks
the same for the generator, in conformance-suites.

conformance-suites holds the rest:

| package | content |
|---|---|
| `yaml` | the YAML 1.2 recognizer |
| `yaml/yamlgen` | the generator: values, the ways to write them, mutations, and the reduction of a failure |
| `yaml/yamlgen/yamlbuild` | the corpus builder and its tags |
| `yaml/corpus` | the stored corpus, embedded (package `yamlembed`) |
| `yaml/consensus` | adapters for `go.yaml.in/yaml/v3`, libfyaml and the YAML 1.2 reference parser |
