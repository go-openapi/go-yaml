// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlgen_test

import "github.com/go-openapi/conformance-suites/yaml/yamlgen"

// ledger records every shape known to diverge, and is empty.
//
// An entry is a parser or renderer defect, and not an open question.
// The emitter checks each document against the YAML 1.2 grammar, so the library has to read all of them.
// Add an entry when a property test finds a shape that diverges and the fix is not immediate.
// Take it out with the fix, and keep its assertions, inverted, in a TestFixed* of fixed_test.go.
//
// The property test reports how often each entry was drawn and how often it diverged,
// so an entry that outlives its defect shows up as one that never diverges.
var ledger = []yamlgen.Divergence{}

// lax records every document known to be accepted against the grammar, and is empty.
//
// The mutation hunt in TestEveryDocumentTheGrammarRefusesIsRefused finds them:
// it mutates a generated document, keeps what the recognizer rejects, and parses it with the library.
// Check each one by hand against the production named in Rule before adding it.
// An entry claims that YAML 1.2 forbids something, and the recognizer is not evidence for its own verdict.
//
// The list is not a survey: a document absent from it may still be read against the grammar.
//
// # The ':' of an explicit key
//
// An entry on the ':' of a "?" key needs an exact Src, because no Match on a column is right.
// A ':' indented past the '?' is an error when the key is a scalar, as in "? a\n : b\n":
// nothing may follow the scalar but the entry's own ':', at the mapping's indent.
// The same ':' is legal where the key's first line opens a mapping for it to continue:
// "?\n  : b\n" and "? a: b\n  : d\n: v\n" are both YAML 1.2.
//
// These tests of parser cover the rule:
//
//   - TestAnExplicitKeyNamesOneNode: parseMapKey reads the key's group to its end and rejects what is left.
//   - TestAnExplicitEntrysColonStandsAtItsQuestionMarksColumn: keyWindow.hasNoKey holds an explicit entry's ':'
//     to the '?'s own column.
//   - TestAnExplicitKeyWithNoColonHasNoValue: an explicit key whose group holds no ':' takes e-node for its value.
var lax = []yamlgen.Laxity{}

// strict records valid documents the library rejects, and is empty.
//
// The check parses the document and does not decode it.
// A collection key, as in "{{\"\": 0}}", parses, and decodes into no Go map.
// parser/flowcollectionkey_test.go covers a flow collection as a flow mapping's key.
//
// Deliberately no expected value on an entry. An empty key in a Go map is a
// question about this library's mapping model rather than about YAML, and a
// guessed expectation pinned here would be believed. Whoever adds an entry
// should settle the value against another parser and record it then.
var strict = []yamlgen.Strictness{}
