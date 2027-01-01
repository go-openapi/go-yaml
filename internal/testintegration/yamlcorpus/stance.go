// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlcorpus

import (
	"maps"

	"github.com/go-openapi/conformance-suites/stance"

	"github.com/go-openapi/conformance-suites/yaml/yamlgen"
	"github.com/go-openapi/conformance-suites/yaml/yamlgen/yamlbuild"
)

// GoYAML records how this library's decoder answers the questions YAML leaves open.
//
// Every entry is measured on the library, as in the JSON table.
// A table of intended behavior would report each gap between the library and the intention as a fault.
//
// The table covers open questions only.
// Where the specification settles one, [yamlbuild.AnchorRules] holds the rule,
// and a library that breaks it has a defect.
// Record that defect in [Departures], not here.
var GoYAML = stance.Table{
	Name:     "go-openapi/go-yaml decoder into any",
	Because:  "decodes into Go values, which hold more shapes than JSON does and fewer than YAML admits",
	At:       stance.Construct,
	Reads:    yamlbuild.Reading,
	Speaks:   yamlbuild.Vocabulary(),
	Requires: yamlbuild.AllRules(),
	Stands: map[stance.Tag]stance.Stand{
		// Fred's ruling of 2026-09-10: refuse a collection as a mapping key.
		// Accepting "first: &x [1, 2]\n*x : keyed\n" names the key "[1 2]",
		// which is how Go prints the decoded value and not text from the document.
		// Three destinations then give three answers for one key,
		// and a document that also holds the literal key "[1 2]" loses an entry without an error.
		//
		// A collection has no text to name an entry by,
		// so a destination keyed by a string cannot hold one and returns an error.
		// A Go map keyed by any cannot either: Go hashes no slice or map.
		// go.yaml.in/yaml/v3 refuses a collection key on every destination.
		//
		// The parser still accepts the document, which is well-formed and composes.
		// Only the construction into Go values fails, and this table's verdict is at stance.Construct.
		yamlbuild.TagKeyNotAScalar: stance.Refuses,

		// A scalar key that resolves to a type other than a string, and a float key with a whole value.
		// Measured 2026-11-28 on the key family:
		// the decoder keeps the key's type,
		// so "true: a" is keyed by true and "0.5: a" by 0.5 (TestFixedTheDecoderKeepsTheKeyType).
		// A collection key carries TagKeyNotAScalar, which refuses.
		yamlbuild.TagKeyNotAString:    stance.Accepts,
		yamlbuild.TagKeyIntegralFloat: stance.Accepts,

		// A tab between a property, or a key, and its node: "a:\tx" reads {"a": "x"}.
		// Measured 2026-11-28 on the separation family.
		yamlbuild.TagSeparatedByTab: stance.Accepts,

		// Changed 2026-08-27: the decoder refuses a cycle.
		//
		// The decoder records an anchor only once the node it names is resolved,
		// so an alias inside that node has nothing to resolve to, and the decoder returns an error.
		// Accepting the document would put nil where the cycle is, and lose it without an error.
		//
		// This is a position and not a defect, because the consumer chooses whether to hold a cycle,
		// and the language does not: see TagCyclicMeaning.
		// The parser still accepts the document, as TagAliasRecursive requires, and GoYAMLParser below scores it.
		//
		// libfyaml 1.0.0b1 and go.yaml.in/yaml/v3 also refuse these documents.
		// PyYAML 6.0.1 accepts them and builds the cycle.
		yamlbuild.TagCyclicMeaning: stance.Refuses,

		// Measured on the tag family.
		// The library reads everything the specification leaves to the application:
		// a local tag, a handle declared by %TAG, a percent escape in a tag URI, a version directive.
		// None of these is surprising.
		// They are listed so that a change to any of them fails a test.
		yamlbuild.TagLocal:         stance.Accepts,
		yamlbuild.TagNamedHandle:   stance.Accepts,
		yamlbuild.TagPercentEscape: stance.Accepts,
		yamlbuild.TagYAMLDirective: stance.Accepts,

		// Merge keys, measured on documents that declare no version, as in every shape of MergeShapes.
		// The library resolves "<<" under the version the document declares.
		// Without a directive it merges nothing and reads "<<" as an ordinary key,
		// so it accepts the whole family, "<<: 1" included, as libfyaml 1.0.0b1 does.
		//
		// The two versions differ on TagMergeNonMapping.
		// A parser that merges must reject "<<: 1", because no operation merges a scalar.
		// The same bytes are therefore valid here and an error under "%YAML 1.1",
		// so GoYAML11 sets its own stand on this tag.
		yamlbuild.TagMergeKey:        stance.Accepts,
		yamlbuild.TagMergeSequence:   stance.Accepts,
		yamlbuild.TagMergeInline:     stance.Accepts,
		yamlbuild.TagMergeNonMapping: stance.Accepts,
		yamlbuild.TagMergeQuoted:     stance.Accepts,

		// Under the core schema, a "<<" written alone as a flow entry's key is an ordinary key holding null,
		// so this table accepts it and GoYAML11 refuses it.
		// See TagMergeKeyAlone.
		yamlbuild.TagMergeKeyAlone: stance.Accepts,

		// The specification only says that a processor *should* accept a minor version beyond its own.
		// Refusing 1.9 is a choice, and libfyaml makes the same one.
		yamlbuild.TagYAMLMinorVersion: stance.Refuses,

		// A root block scalar whose first content line opens with a tab at column 0.
		// s-indent(0) is empty, so the tab is content: "|" over "\tx" reads "\tx\n".
		// The library reads every yamlbuild.IndentationShapes case with the value it states.
		// libfyaml and yaml.v3 refuse some of them.
		yamlbuild.TagTabOpensContent: stance.Accepts,

		// A tag naming a type that the scalar cannot be read as.
		// The library refuses all six, and each error names the text and the tag: "cannot read \"abc\" as !!int".
		//
		// YAML permits each of these and requires none, so none is a Departure.
		// Section 3.1.2 builds a representation from the serialization,
		// and a node whose tag does not apply has none to build.
		// The specification does not say what a processor must then do:
		// refusing, zeroing and echoing the text all conform.
		//
		// A lax answer hides the failure.
		// Measured on 2026-09-07, before the ruling below:
		// "!!int abc" read 0, which a caller could not tell from a written zero,
		// and for "!!timestamp not-a-date" the decoder returned an error while codec.ToJSON wrote the text as a string.
		//
		// ast.TagNode.Resolve now decides for every consumer.
		// Fred's ruling of 2026-09-07 makes the strict answer the default:
		// a tag is an assertion, and an assertion that does not hold is reported.
		// The lax policy is an option, parser.WithLaxTags, and falls back to the text, not to a zero.
		yamlbuild.TagBoolNotABoolean:   stance.Refuses,
		yamlbuild.TagTimestampNotADate: stance.Refuses,
		yamlbuild.TagBinaryNotBase64:   stance.Refuses,
		yamlbuild.TagIntNotAnInteger:   stance.Refuses,
		yamlbuild.TagFloatNotANumber:   stance.Refuses,
		yamlbuild.TagNullNotNull:       stance.Refuses,

		// "!!omap" builds a codec.MapSliceSeq, and refuses every shape its type definition does not name:
		// an element that is not a mapping, an element holding two entries, and the tag over a mapping.
		// The error is "!!omap names a sequence of one-entry mappings".
		//
		// A key repeated across two entries is refused with the mapping message, `mapping key "x" already defined`.
		// The parser keeps one key set per "!!omap", and records the repeat,
		// with the entry's index, in the sequence's ast.SequenceNode.Duplicates.
		// Every reader refuses it from that record.
		yamlbuild.TagOMapNotASequenceOfPairs: stance.Refuses,

		// A tag over the wrong kind of node is refused with "!!seq does not support this kind of node":
		// a collection tag on a scalar or on the other collection, and a scalar tag on either collection.
		// Fred ruled on the four collection tags together:
		// "!!seq" and "!!omap" need a sequence, "!!map" and "!!set" need a mapping.
		//
		// A tag on the empty node is not a mismatch and takes the tag's own default, so "k: !!map" reads.
		// A written null is a scalar, and is refused.
		// The last two shapes of the family test that boundary.
		yamlbuild.TagKindMismatch: stance.Refuses,
		// "!!map", "!!seq", "!!set" or "!!omap" on the empty node reads as null,
		// as the untagged empty node does.
		yamlbuild.TagCollectionOnEmpty: stance.Accepts,

		// The representation family.
		// A Go value can hold every one of these, so the decoder accepts them all,
		// and only the Go type it returns is open.
		//
		// A "!!binary" decodes to a codec.Base64 and not a []byte, a "!!timestamp" to a time.Time in UTC,
		// an "!!omap" to a codec.MapSliceSeq, an integer wider than a machine word to a *big.Int,
		// and a float outside float64's range to a *big.Float.
		// Each is one of the answers its tag allows, and the language requires none of them.
		yamlbuild.TagBinaryRepresentation:     stance.Accepts,
		yamlbuild.TagTimestampRepresentation:  stance.Accepts,
		yamlbuild.TagOrderedMapRepresentation: stance.Accepts,
		yamlbuild.TagWideInteger:              stance.Accepts,
		yamlbuild.TagFloatOutOfRange:          stance.Accepts,
		yamlbuild.TagInexactFloat:             stance.Accepts,
		yamlbuild.TagNonFiniteFloat:           stance.Accepts,

		// The schema family: plain scalars that the schemas resolve differently,
		// "yes", "0777", "1_000", ".inf", "2001-12-14".
		// Every schema reads each one, so these tags change a value and never a verdict,
		// and the decoder reads all of them.
		// TestTheLibraryMeansWhatTheCorpusSaysUnderEachReading
		// and TestTheSchemaPositionIsWhatItWas check the value under each reading.
		yamlbuild.TagBoolLegacy:        stance.Accepts,
		yamlbuild.TagIntOctalLegacy:    stance.Accepts,
		yamlbuild.TagIntUnderscores:    stance.Accepts,
		yamlbuild.TagIntBinary:         stance.Accepts,
		yamlbuild.TagIntSexagesimal:    stance.Accepts,
		yamlbuild.TagIntNonDecimal:     stance.Accepts,
		yamlbuild.TagFloatExponentOnly: stance.Accepts,
		yamlbuild.TagFloatSpecial:      stance.Accepts,
		yamlbuild.TagTimestampLegacy:   stance.Accepts,

		// This tag marks a meaning that JSON cannot hold, which does not stop a decoder into Go:
		// it holds a NaN and an infinity.
		// It refuses a collection key through TagKeyNotAScalar.
		// A consumer that writes JSON, such as codec.ToJSON, declares Refuses here.
		yamlbuild.TagNotJSONRepresentable: stance.Accepts,
	},
}

// Kind tells whether a departure concerns the library's verdict on a document or the value it reads.
type Kind uint8

const (
	// Verdict marks a document that was accepted and should be refused, or the reverse.
	// A corpus of verdicts finds these.
	Verdict Kind = iota
	// Value marks a document that was accepted correctly and decoded to the wrong value.
	// A corpus of verdicts cannot find these, so they are counted apart.
	Value
)

func (k Kind) String() string {
	if k == Value {
		return "value"
	}

	return "verdict"
}

// Departure records a measured difference between what YAML 1.2 requires and what this library does.
//
// An entry records the defect and does not excuse it.
// The tests assert each entry exactly, so fixing the defect fails them until the entry is removed.
type Departure struct {
	// Pattern is the name of the [yamlbuild.Pattern] that exposes the departure.
	Pattern string
	// Kind tells whether the verdict or the value is wrong.
	Kind Kind
	// Observed describes what the library does.
	Observed string
	// Because states what the specification requires instead.
	Because string
	// Corroborated names an independent implementation that agrees with the specification and not with this library.
	// Leave it empty when none was consulted:
	// a departure that rests only on our reading of the prose is a weaker claim.
	Corroborated string
	// Departs reports whether the library still does what [Departure.Observed] describes.
	// It receives the decode of [Departure.Pattern]'s document into an `any`.
	//
	// Every [Value] departure needs one, and TestEveryValueDepartureStillDeparts rejects an entry without it.
	// An entry without a check stays in the list after the library is fixed.
	//
	// The caller decodes the document, so this package does not import the library it measures.
	// Leave Departs nil for a [Verdict] departure:
	// TestTheLibraryMatchesItsDeclaredStance measures those again against the rules.
	Departs func(got any, err error) bool
}

// Key identity is a declared position, and the one place where this library disagrees with the yardstick, libfyaml.
//
// Section 3.2.1.1 makes two keys equal when they resolve to the same node,
// so a key is identified by its type and its value, not by its characters.
// "7" and "007" are one integer, "~" and "null" are one null,
// and "1" and "1.0" are an integer and a float, so two keys.
//
// Key names follow libfyaml.
// It writes an integer in decimal whatever its base,
// and gives a float a '.' or an exponent, so a float never reads as an integer.
//
// Key identity follows gopkg.in/yaml.v3, which keeps the type.
// libfyaml makes "1" and "1.0" one key.
// The specification gives them different tags, so they are different nodes and different keys: libfyaml is lax here.
//
// The parser records a repeated key and the load rejects it.
// With parser.WithAllowDuplicateMapKey the parser marks the repeat as allowed, and the load accepts it:
// the decoder keeps the last entry, and ToJSON and the token emitter keep the first.
//
// Rejecting "7" beside "007" and "~" beside "null" rejects documents that every implementation reads today.
// That is deliberate: no legitimate document writes both, and a caller who has one can set the option.
//
// The decoder and codec.ToJSON each answer within their own target,
// and a difference that follows from the target is expected, not a defect (Fred's ruling of 2026-09-11).
// ToJSON writes values JSON can represent, and the decoder builds values Go's types can hold.
//
// The decoder keeps "1: a" beside "\"1\": b" as two keys, uint64(1) and "1".
// ToJSON names every key by a string, so it rejects the document with `two keys write the JSON member "1"`.
// An "!!omap" holding both gives the same two results.
// In the other direction, "a: 1e1001" decodes to +Inf,
// and ToJSON writes the number as the document does, which JSON allows.

// Departures lists the known departures of this library.
// It is empty: every one found so far is fixed.
//
// The anchor patterns found the first ones,
// and none of those appears in the four hundred documents of the YAML Test Suite.
//
// The fixed departures are:
//
//   - a cycle that decoded to nil, and an alias naming an earlier document's anchor (2026-08-27);
//   - a flow entry written as a key alone, which the duplicate check missed (2026-09-03);
//   - a version directive that did not apply to the root scalar,
//     and a document with two directives that was refused (2026-09-07);
//   - "{a: 1, <<}" under 1.1, and "{<<: {x: 1}, <<}" under either version (2026-09-10, Fred's ruling of 2026-09-08).
//     parser.refuseMergeKeyAlone and the StringNode arm of Parser.mapKeyIdentity handle them;
//   - "1: x" beside "\"1\": y", two keys with one text and two types, which decoded to the single entry {"1": "y"}.
//     A mapping with a key that is not a string now widens to a map[any]any, which holds uint64(1) and "1" as two keys.
var Departures = []Departure{}

// GoYAML11 records the stands of the same decoder on a document that declares YAML 1.1.
//
// Almost every verdict is the same as in [GoYAML]: "0777" is valid under both schemas.
// The values differ, and Reads selects them: the corpus expects 511 here, and 777 for GoYAML.
//
// The merge family changes two verdicts, which elevenStands sets.
// A parser that merges must reject "<<: 1", which the core schema reads as a key named "<<".
// It must also reject "<<" alone as a flow entry's key.
//
// This table applies to a document that carries a "%YAML 1.1" directive.
// A caller can also select 1.1 without one, with parser.WithYAMLVersion passed through codec.WithParserOptions.
var GoYAML11 = stance.Table{
	Name:     "go-openapi/go-yaml decoder under YAML 1.1",
	Because:  "reads a document that asks for 1.1, where a plain scalar resolves by 1.1's productions",
	At:       stance.Construct,
	Reads:    yamlgen.Reading11,
	Speaks:   yamlbuild.Vocabulary(),
	Requires: yamlbuild.AllRules(),
	Stands:   elevenStands(),
}

// elevenStands returns GoYAML.Stands with the merge family set for YAML 1.1.
//
// Under a "%YAML 1.1" directive this library merges,
// so it refuses a document that merges a value which is not a mapping.
// Every other tag keeps its stand.
// The function copies the map instead of listing some thirty stands again, so the two tables cannot drift apart.
func elevenStands() map[stance.Tag]stance.Stand {
	out := maps.Clone(GoYAML.Stands)
	out[yamlbuild.TagMergeNonMapping] = stance.Refuses
	// The merge key requires its ":".
	// "{a: 1, <<}" is therefore invalid under 1.1, and an ordinary key holding null under the core schema.
	// Fred's ruling of 2026-09-08.
	// go.yaml.in/yaml/v3 v3.0.5 refuses it too, but because the merge value is not a mapping.
	out[yamlbuild.TagMergeKeyAlone] = stance.Refuses

	return out
}

// GoYAMLParser records the stands of this library's parser, which only decides whether a document is well formed.
//
// The decoder reads a whole stream into Go values and cannot tell at which stage it stopped:
// a document it refuses may have failed to parse, to compose, or to construct.
// The parser only parses, so its refusal concerns syntax and can be compared with a verdict on syntax.
//
// Score a mutated document against this table, not against the decoder's.
// A mutant shows a fault only at the parse stage.
// Scored against the decoder, it reports a false fault when the corpus wrongly claims the construct stage,
// and nothing when the corpus claims the right stage.
var GoYAMLParser = stance.Table{
	Name:     "go-openapi/go-yaml parser",
	Because:  "answers whether a document is well formed, and nothing about what it means",
	At:       stance.Parse,
	Reads:    yamlbuild.Reading,
	Speaks:   yamlbuild.Vocabulary(),
	Requires: yamlbuild.AllRules(),
	Stands:   GoYAML.Stands,
}
