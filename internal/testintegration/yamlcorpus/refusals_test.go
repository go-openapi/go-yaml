// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlcorpus_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	yamloracle "github.com/go-openapi/conformance-suites/yaml"
	yamlembed "github.com/go-openapi/conformance-suites/yaml/corpus"
	"github.com/go-openapi/conformance-suites/yaml/yamlgen/yamlbuild"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/parser"
)

// TestEveryRefusalSaysWhy holds each named document to the reason it is
// refused for, not merely to being refused.
//
// The grammar's verdict is checked alongside, because the two say different
// things about a failure. Where the grammar refuses too, a lost message means
// the parser stopped explaining a syntax error it still catches. Where the
// grammar accepts, the message is the only statement anywhere of a rule the
// library applies and the language does not.
func TestEveryRefusalSaysWhy(t *testing.T) {
	oracle := yamloracle.NewRecognizer(1024)

	for _, r := range yamlbuild.Refusals() {
		t.Run(r.Name, func(t *testing.T) {
			assert.Equal(t, r.WellFormed, oracle.Stream([]byte(r.Src)).OK,
				"the document is %q and WellFormed says otherwise", r.Src)

			_, err := parser.ParseBytes([]byte(r.Src), parser.WithComments())
			require.Error(t, err, "%q is read, so there is no message to hold", r.Src)

			assert.Contains(t, err.Error(), r.Says,
				"%q is refused and no longer says why:\n  want a message containing: %s\n  got: %s",
				r.Src, r.Says, err)
		})
	}
}

// TestTheCorpusDrawsEveryComplaint is the wide net: every distinct thing the
// parser says while refusing a document in the stored corpus, and how many
// documents draw each one.
//
// Asserted complaint by complaint, and the difference is not academic.
// Replacing `'@' is a reserved character` with `found text the scanner could not read as a token` in
// scanner.go -- the regression this exists for, reproduced to check the test
// catches it -- left the number of complaints at 54, because one went and one
// arrived. Comparing them by name reports `gone: [_ is a reserved character]`.
//
// The count per complaint catches what the names alone miss: documents moving
// from one complaint to another that both stay drawn. Making a flow mapping cut
// off after a ',' report that it is not closed moved 10 documents from "a flow
// mapping entry must be followed by _ _ or _" to "a flow mapping is not closed
// by _", and the list of names stayed the same.
//
// Every direction is worth failing on. A complaint that leaves means either
// the parser stopped making it or the generator stopped reaching it. One that
// arrives means the parser learned to say something new, or the generator
// learned to provoke it, and either is worth a line in a review rather than a
// silent pass.
//
// The list moves when the corpus is regenerated, which is deliberate and rare:
// [Generator] is bumped on the same commit. Four seeds of the compact tier draw
// 53 to 55 signatures and agree on 50 of them, so the handful at the bottom are
// reachable rather than reliable.
func TestTheCorpusDrawsEveryComplaint(t *testing.T) {
	_, cases, err := yamlembed.CompactSuite()
	require.NoError(t, err)

	got := map[string]int{}
	refused := 0

	for _, c := range cases {
		_, perr := parser.ParseBytes(c.Src, parser.WithComments())
		if perr == nil {
			continue
		}
		refused++
		got[yamlbuild.RefusalSignature(perr)]++
	}

	// The template count is measured rather than written down here. See
	// TestTheParserVocabularyGapIsMeasured, which reads them out of the source
	// and names the ones nothing reaches.
	t.Logf("%d of %d cases refused, %d distinct complaints",
		refused, len(cases), len(got))

	if !assert.Equal(t, parserComplaints, got, "the parser's complaints over this corpus have changed") {
		for _, line := range complaintChanges(parserComplaints, got) {
			t.Log(line)
		}
		t.Logf("the new list, to paste after reading the changes above:\n%s", complaintsLiteral(got))
	}
}

// complaintChanges returns one line for each complaint whose count differs between want and got, in order of the
// complaint: gone, added, or drawn by a different number of documents.
func complaintChanges(want, got map[string]int) []string {
	names := make([]string, 0, len(want)+len(got))
	for sig := range want {
		names = append(names, sig)
	}
	for sig := range got {
		if _, ok := want[sig]; !ok {
			names = append(names, sig)
		}
	}
	sort.Strings(names)

	var out []string
	for _, sig := range names {
		was, had := want[sig]
		now, has := got[sig]
		switch {
		case !has:
			out = append(out, fmt.Sprintf("gone:  %q (%d documents)", sig, was))
		case !had:
			out = append(out, fmt.Sprintf("added: %q (%d documents)", sig, now))
		case was != now:
			out = append(out, fmt.Sprintf("moved: %q %d -> %d (%+d)", sig, was, now, now-was))
		}
	}

	return out
}

// complaintsLiteral writes got as the body of parserComplaints, in order of the complaint.
func complaintsLiteral(got map[string]int) string {
	names := make([]string, 0, len(got))
	for sig := range got {
		names = append(names, sig)
	}
	sort.Strings(names)

	var b strings.Builder
	for _, sig := range names {
		fmt.Fprintf(&b, "\t%q: %d,\n", sig, got[sig])
	}

	return b.String()
}

// TestARefusalSignatureKeepsTheParserAndDropsTheDocument is what makes the set
// above readable: the same complaint about two documents has to be one entry,
// and two different complaints must not collapse into one.
func TestARefusalSignatureKeepsTheParserAndDropsTheDocument(t *testing.T) {
	sig := func(src string) string {
		_, err := parser.ParseBytes([]byte(src), parser.WithComments())
		require.Error(t, err, "%q", src)

		return yamlbuild.RefusalSignature(err)
	}

	t.Run("the document falls out", func(t *testing.T) {
		for _, pair := range [][2]string{
			{"@ x\n", "` x\n"},
			{"a: [1\n", "b:\n  - [2\n"},
			{"a: \"\\q\"\n", "a: \"\\z\"\n"},
		} {
			assert.Equal(t, sig(pair[0]), sig(pair[1]),
				"%q and %q are the same complaint and must group", pair[0], pair[1])
		}
	})

	t.Run("the parser's words stay", func(t *testing.T) {
		for _, pair := range [][2]string{
			{"@ x\n", "& x\n"},
			{"& x\n", "* x\n"},
			{"a: [1\n", "a: {b: 1\n"},
		} {
			assert.NotEqual(t, sig(pair[0]), sig(pair[1]),
				"%q and %q are different complaints and must not group", pair[0], pair[1])
		}
	})

	t.Run("nothing of the document survives", func(t *testing.T) {
		// A signature that still held a position, a quoted literal or a number
		// would be one per document rather than one per complaint.
		for _, src := range []string{"@ x\n", "a: [1\n", "a: \"\\u00zz\"\n", "\x00\n"} {
			got := sig(src)
			assert.NotContains(t, got, "[")
			assert.NotContains(t, got, "'")
			assert.False(t, strings.ContainsAny(got, "0123456789"), "%q -> %q", src, got)
		}
	})
}

// parserComplaints is every distinct thing this library says while refusing a
// document in the stored corpus, as [yamlcorpus.RefusalSignature] reduces it,
// with the number of documents that draw it.
//
// Generated by running TestTheCorpusDrawsEveryComplaint and pasting what it
// reports. Regenerate it on the same commit that bumps the corpus or moves a
// refusal, and read the diff: a line that leaves is a complaint nothing provokes
// any more, and a count that moves is documents refused for another reason.
//
// "found an invalid key for this map" left on 2026-09-09, when the explicit
// key's ':' was held to the '?'s own column. One document in the corpus drew
// it, and that document is valid -- the grammar accepts it -- so it now parses.
// The complaint is still live: the enumerated shape "]: 1" in refusals.go draws
// it, and TestTheParserVocabularyGapIsMeasured does not count it unreached.
//
// It came back on 2026-09-10, and nothing about the parser changed: narrowing
// the "!!omap" draw to the shape the tag names reshuffled every seed, and the
// reshuffled corpus draws the complaint again. One added, none gone.
//
// "a node takes at most one tag" arrived on 2026-09-11, when the parser began
// refusing a second tag on one node. 8 documents of the corpus draw it, and the
// grammar refuses all 8. 4 of them were read before, and the other 4 were
// refused with "a document holds one root node, and this stands past it".
//
// "an implicit key must stand on one line" arrived on 2026-11-18,
// when a pair inside a flow sequence began to be refused for a key that starts
// on a line above its ':', as in "[a" over " b: c]". The check read only the
// line the key ends on, so such a key was read as "a b".
//
// "a directive must be named right after its _" arrived on 2026-11-18, when the
// scanner began refusing a "%" with nothing but a blank, a break or the end of
// the stream after it, and "a directive must be named right after its '%'" left with it: the
// grouping still refuses a "%" that never got a name, and no document reaches it
// now that the scanner refuses the same "%" first.
//
// "found a byte order mark inside a comment" arrived the same day, when a
// comment holding U+FEFF began to be refused: c-nb-comment-text is '#'
// nb-char*, and nb-char leaves the mark out.
//
// "a block mapping cannot start on the line of its tag" and its anchor
// twin arrived the same day, when a node property standing before a "?" on its
// line began to be refused as one before a "-" was: "!!null ?" was read as a
// tagged mapping, and "k: &m ? a" as {k: {a: null}}.
//
// Three arrived on 2026-11-23, when conformance-suites' generator began drawing
// properties on the "<<", "!!omap" families and tagged keys, and nothing about
// the parser changed. "a !!merge tag must stand on '<<'" is drawn by mutants alone,
// each "!!merge" left standing on something that is not a "<<"; the same draws
// found "? !!merge <<" refused with it, which is now fixed.
// "a flow sequence entry is missing before _" and "a leading empty line of a block
// scalar holds more spaces than its first content line" come from the
// reshuffled seeds.
//
// Re-baselined on 2026-11-26 when the parser and scanner messages were reworded
// to the spec's nouns. The corpus refuses the same 9,414 cases; 79 signatures
// became 76, mostly because the length and the digit escapes merged. The same
// day "an alias cannot carry an anchor or a tag" split from "found _ where a
// scalar is expected", and the two mismatched-closer messages from the scanner's
// new check, which refuses "[{]}" at the ']'.
//
// "_ is not a scalar, and an explicit key needs a space after it" arrived the
// same evening, when a '?' a flow indicator follows began to be refused: the
// corpus holds one "{?}".
//
// The counts arrived on 2026-11-28, taken at 118ebbfa: 9,416 of 28,279 cases
// refused, 80 complaints.
//
// Re-baselined the same day when a tag or an anchor on a later line, at or
// before the column of a '-', began to end the entry instead of being refused
// there. The 7 documents that drew "anchor is not indented past its _" and "tag
// is not indented past its _" are still refused, by the collection around the
// entry: 6 as "a document holds one root node, and this stands past it" and 1 as
// "a line at the column of a mapping must open an entry". 78 complaints.
//
// Re-baselined on 2026-12-03 for conformance-suites v0.0.5, which appends 10
// cases: 9,421 of 28,289 refused. Four of the new ones draw "a flow collection
// continues on a line that is not indented past the one it started on" and one
// "a tag cannot hold _".
//
// Re-baselined on 2026-12-28 when "a _ line must end the document above a directive" arrived. It takes 5 of the cases
// that "a directive must be followed by a _ line" held. The same cases are refused.
//
// Re-baselined the same day for conformance-suites v0.0.10: 9,427 of 28,385 refused. The curated cases on directives
// draw 6 more of "a _ line must end the document above a directive".
var parserComplaints = map[string]int{
	"\\U takes eight hexadecimal digits":                                                     183,
	"\\u takes four hexadecimal digits":                                                      169,
	"\\x takes two hexadecimal digits":                                                       109,
	"_ is a reserved character":                                                              121,
	"_ is not a scalar, and a flow collection has no sequence entries":                       28,
	"_ is not a scalar, and an explicit key needs a space after it":                          6,
	"a _ in a tag must be followed by two hexadecimal digits":                                39,
	"a _ line must end the document above a directive":                                       11,
	"a _ tag must stand on _":                                                                44,
	"a block mapping cannot start on the _ line":                                             1,
	"a block mapping cannot start on the line of its anchor":                                 3,
	"a block mapping cannot start on the line of its tag":                                    2,
	"a block scalar header cannot take this option":                                          234,
	"a block sequence cannot start on the line of its anchor":                                13,
	"a block sequence cannot start on the line of its key":                                   12,
	"a block sequence cannot start on the line of its tag":                                   8,
	"a comment must be preceded by a space, and a scalar cannot begin with _":                68,
	"a comment must be separated from a block scalar header by a space":                      5,
	"a directive must be followed by a _ line":                                               444,
	"a directive must be named right after its _":                                            31,
	"a document holds one root node, and this stands past it":                                1156,
	"a document takes at most one YAML directive":                                            1,
	"a double-quoted scalar is not closed by _":                                              393,
	"a flow collection continues on a line that is not indented past the one it started on":  21,
	"a flow mapping entry is missing before _":                                               2,
	"a flow mapping entry must be followed by _ _ or _":                                      163,
	"a flow mapping is not closed by _":                                                      206,
	"a flow mapping needs _ or _ after an entry":                                             33,
	"a flow sequence entry is missing before _":                                              1,
	"a flow sequence is not closed by _":                                                     135,
	"a flow sequence needs _ or _ after an entry":                                            32,
	"a leading empty line of a block scalar holds more spaces than its first content line":   1,
	"a line at the column of a mapping must open an entry":                                   248,
	"a mapping value cannot open a mapping on the line of its key":                           60,
	"a node takes at most one anchor":                                                        9,
	"a node takes at most one tag":                                                           21,
	"a plain scalar cannot begin with _":                                                     347,
	"a quoted scalar cannot hold a _ or _ line":                                              4,
	"a scalar continues on a line that is not indented past the one it started on":           118,
	"a single-quoted scalar is not closed by a single quote":                                 229,
	"a tab cannot stand for the indentation a mapping entry needs":                           26,
	"a tab cannot stand for the indentation a sequence entry needs":                          10,
	"a tag cannot hold _":                                                                    485,
	"a tag handle takes letters, digits and _ between its _ characters":                      37,
	"a tag must name a suffix after its handle":                                              31,
	"a verbatim tag must end with _":                                                         175,
	"an alias cannot carry an anchor or a tag":                                               7,
	"an alias must be followed by a name":                                                    51,
	"an alias must be separated from the node that follows it":                               1,
	"an anchor must be followed by a name":                                                   146,
	"an anchor must be separated from the node that follows it":                              32,
	"an explicit key names one node, and this stands past it":                                169,
	"an implicit key must stand on one line":                                                 75,
	"anchor is not indented past its key":                                                    20,
	"could not find alias _":                                                                 411,
	"found _ where _ closes a flow mapping":                                                  38,
	"found _ where _ closes a flow sequence":                                                 34,
	"found _ where a mapping key is expected":                                                3,
	"found _ where a scalar is expected":                                                     29,
	"found _ with no _ to close":                                                             25,
	"found a _ with no mapping key before it":                                                1,
	"found a byte order mark inside a comment":                                               1,
	"found a byte order mark inside a line, where a node may not hold one":                   158,
	"found a byte that is part of no character":                                              1596,
	"found a tab character where an indentation space is expected":                           1,
	"found an escaped code point that is not a character":                                    4,
	"found character _ that a YAML stream may not hold":                                      277,
	"found character _ that cannot start any token":                                          18,
	"found unknown escape character _":                                                       112,
	"tag handle _ has already been declared by a TAG directive":                              1,
	"tag handle _ is not defined by a TAG directive":                                         270,
	"tag is not indented past its key":                                                       9,
	"the TAG directive takes a handle and a prefix":                                          20,
	"the YAML directive takes one version number":                                            8,
	"the content of a block scalar is indented less than the indicator in its header states": 113,
	"unknown YAML version _":                                                                 75,
	"value is not allowed in this context. map key-value is pre-defined":                     199,
	"value is not indented past its _":                                                       7,
	"value is not indented past its key":                                                     41,
}
