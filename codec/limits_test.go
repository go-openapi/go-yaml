// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

// limitsRoute is one way to expand the aliases and the merges of a document.
type limitsRoute struct {
	name string
	run  func(src string) error
	// tree marks a route that starts from a tree: its limits count nodes, and ast.ErrAliasBudget is the error of ast.
	tree bool
}

func decodeRoute(name string, newDst func() any, opts ...codec.DecodeOption) limitsRoute {
	opts = append(opts, codec.WithParserOptions(parser.WithMergeKeys()))

	return limitsRoute{name: name, run: func(src string) error {
		return codec.Unmarshal([]byte(src), newDst(), opts...)
	}}
}

func parseForLimits(src string) (*ast.File, error) {
	return parser.ParseBytes([]byte(src), parser.WithMergeKeys())
}

// limitsRoutes returns every route a document of mappings takes. The typed routes decode it into a T.
func limitsRoutes[T any]() []limitsRoute {
	newTyped := func() any { return new(T) }

	return []limitsRoute{
		decodeRoute("any", func() any { return new(any) }),
		decodeRoute("any, ordered", func() any { return new(any) }, codec.UseOrderedMap()),
		decodeRoute("any, shared aliases", func() any { return new(any) }, codec.ShareAliases()),
		decodeRoute("any, by the tree", func() any { return new(any) }, codec.CommentToMap(codec.CommentMap{})),
		decodeRoute("typed", newTyped),
		decodeRoute("typed, by the tree", newTyped, codec.CommentToMap(codec.CommentMap{})),
		decodeRoute("map of any", func() any { return new(map[string]any) }),
		{name: "ToJSON", run: func(src string) error {
			_, err := codec.ToJSON([]byte(src), parser.WithMergeKeys())

			return err
		}},
		{name: "NodeToValue", tree: true, run: func(src string) error {
			file, err := parseForLimits(src)
			if err != nil {
				return err
			}

			return codec.NodeToValue(file.Docs[0].Body, newTyped())
		}},
		{name: "KYAML", tree: true, run: func(src string) error {
			file, err := parseForLimits(src)
			if err != nil {
				return err
			}

			return ast.NewRenderer(ast.WithLayout(ast.LayoutKYAML)).RenderFile(io.Discard, file)
		}},
	}
}

func requireLimit(t *testing.T, route limitsRoute, err error) {
	t.Helper()
	if route.name == "KYAML" {
		require.ErrorIs(t, err, ast.ErrAliasBudget)

		return
	}
	require.ErrorIs(t, err, yamlerrors.ErrExcessiveAliasing)

	var refusal *yamlerrors.Error
	require.ErrorAs(t, err, &refusal)
	require.NotNil(t, refusal.GetToken())
	assert.Equal(t, token.AliasType, refusal.GetToken().Type)
}

// TestMergeChainIsRejectedOnEveryRoute checks that a document whose "<<" keys multiply the entries read is rejected
// whatever it is read into. A route that merges maps already built could read it at no cost.
func TestMergeChainIsRejectedOnEveryRoute(t *testing.T) {
	t.Parallel()

	type target struct {
		K int `yaml:"k"`
	}

	chain := mergeChain(12)
	tagged := strings.ReplaceAll(chain, "<<:", "!!merge <<:")
	var single strings.Builder
	single.WriteString("m0: &m0 {k: 1}\n")
	for i := 1; i <= 40; i++ {
		// Each level merges a sequence anchored by the level before it.
		fmt.Fprintf(&single, "m%d: &m%d {<<: [*m%d, {<<: *m%d}]}\n", i, i, i-1, i-1)
	}
	for _, doc := range []struct{ name, src string }{
		{"aliases", chain},
		{"!!merge", tagged},
		{"a source written in place", single.String()},
		{"an anchor on the value", strings.ReplaceAll(chain, "<<: [", "<<: &s [")},
	} {
		for _, route := range append(limitsRoutes[map[string]map[string]int](), limitsRoutes[map[string]target]()...) {
			t.Run(doc.name+"/"+route.name, func(t *testing.T) {
				t.Parallel()
				requireLimit(t, route, route.run(doc.src))
			})
		}
	}

	t.Run("a chain below the limit", func(t *testing.T) {
		t.Parallel()
		for _, route := range limitsRoutes[map[string]map[string]int]() {
			assert.NoErrorf(t, route.run(mergeChain(3)), "%s", route.name)
		}
	})

	t.Run("FoldMerges", func(t *testing.T) {
		t.Parallel()
		file, err := parseForLimits(chain)
		require.NoError(t, err)
		body, isMapping := file.Docs[0].Body.(*ast.MappingNode)
		require.True(t, isMapping)

		last := body.Values[len(body.Values)-1].Value
		require.ErrorIs(t, ast.FoldMerges(ast.Clone(last)), ast.ErrAliasBudget)
		require.ErrorIs(t, ast.FoldMerges(body), ast.ErrAliasBudget)
	})
}

// templateUses returns a mapping of 400 entries, and a sequence holding entry once for each use of that mapping.
//
// The entries take 3 bytes each, so that few uses reach the limits.
func templateUses(entry string, uses int) string {
	var b strings.Builder
	b.WriteString("base: &b {")
	for i := range 400 {
		b.Write([]byte{byte('a' + i/26), byte('a' + i%26), ','})
	}
	b.WriteString("}\nuses: [")
	b.WriteString(strings.Repeat(entry+",", uses))
	b.WriteString("]\n")

	return b.String()
}

// templateDestination holds a document of templateUses.
type templateDestination struct {
	Base map[string]*int   `yaml:"base"`
	Uses []map[string]*int `yaml:"uses"`
}

// mostAliases returns the largest number of aliases, up to 1000, whose document run accepts.
func mostAliases(doc func(aliases int) string, run func(src string) error) int {
	return sort.Search(1000, func(n int) bool { return run(doc(n+1)) != nil })
}

// TestNestedKeysAreReadInTimeOnEveryRoute checks that keys nested in keys cost no more than their length.
//
// Rendering a key twice at each level takes 2^200 steps for these documents, which then never end.
// The result does not matter here: several routes reject a collection as a key.
func TestNestedKeysAreReadInTimeOnEveryRoute(t *testing.T) {
	t.Parallel()

	const (
		depth   = 200
		timeout = 30 * time.Second
	)
	nested := func(open, inner, closing string) string {
		return strings.Repeat(open, depth) + inner + strings.Repeat(closing, depth)
	}

	for _, doc := range []struct{ name, src string }{
		{"explicit mapping", nested("{? ", "1", " : 1}")},
		{"explicit sequence", nested("{? [", "1", "] : 1}")},
		{"explicit block", nested("? ", "1", "")},
		{"implicit mapping", nested("{", "1", ": 1}")},
		{"implicit, anchored", nested("{&a {", "1: 1", "} : 1}")},
		{"implicit, tagged", nested("{!!map {", "1: 1", "} : 1}")},
		{"implicit, anchored and tagged", nested("{&a !!map {", "1: 1", "} : 1}")},
		{"merged mapping", nested("{<<: {", "a: 1", "}}")},
		{"key of a merged mapping", "{<<: {? " + nested("{? ", "1", " : 1}") + " : 1}}"},
		{"repeated key", "{? " + nested("{? ", "1", " : 1}") + " : 1, ? " + nested("{? ", "1", " : 1}") + " : 2}"},
	} {
		for _, route := range append(limitsRoutes[map[string]any](), limitsRoute{name: "String", run: func(src string) error {
			file, err := parseForLimits(src)
			if err == nil {
				_ = file.String()
			}

			return err
		}}) {
			t.Run(doc.name+"/"+route.name, func(t *testing.T) {
				t.Parallel()

				done := make(chan struct{})
				go func() {
					defer close(done)
					_ = route.run(doc.src)
				}()

				select {
				case <-done:
				case <-time.After(timeout):
					t.Fatalf("expected a document of %d bytes to be read in %v", len(doc.src), timeout)
				}
			})
		}
	}
}

// TestLimitsAreTheSameOnEveryRoute checks that the routes reading a source reject a document at the same alias, give
// or take one: a value a mapping overrides counts for a decode into an any, and not where it is never read.
func TestLimitsAreTheSameOnEveryRoute(t *testing.T) {
	t.Parallel()

	for _, entry := range []string{
		"*b",
		"{<<: *b}",
		"{<<: [*b, *b]}",
		"{<<: {<<: [*b, *b]}}",
		"{<<: &s {<<: [*b,*b,*b]}}",
	} {
		t.Run(entry, func(t *testing.T) {
			t.Parallel()

			doc := func(n int) string { return templateUses(entry, n) }
			routes := limitsRoutes[templateDestination]()
			most := mostAliases(doc, routes[0].run)
			t.Logf("%s accepts %d aliases", routes[0].name, most)
			require.Positive(t, most)
			require.Less(t, most, 1000)

			for _, route := range routes {
				if route.tree {
					continue
				}
				require.NoErrorf(t, route.run(doc(most-1)), "%s", route.name)
				if route.name == "any, shared aliases" && entry == "*b" {
					continue
				}
				require.ErrorIsf(t, route.run(doc(most+2)), yamlerrors.ErrExcessiveAliasing, "%s", route.name)
			}
		})
	}
}

// TestAliasChainIsRejectedInEveryDestination checks that a chain of aliases is rejected before it is written out. A
// RawMessage and an Unmarshaler receive the text of their node, with every alias replaced by the node it names.
func TestAliasChainIsRejectedInEveryDestination(t *testing.T) {
	t.Parallel()

	src := []byte(aliasChain(12))
	for _, dst := range []any{
		new(any),
		new(map[string]any),
		new(codec.RawMessage),
		new(map[string]codec.RawMessage),
		new(map[string][]codec.RawMessage),
		new(unmarshalerText),
		new(map[string]unmarshalerText),
	} {
		t.Run(fmt.Sprintf("%T", dst), func(t *testing.T) {
			t.Parallel()
			requireLimit(t, limitsRoute{}, codec.Unmarshal(src, dst))
		})
	}
}

// TestDeclaredAliasChainIsRejected checks that the aliases inside a tree passed with parser.WithAnchors count too.
func TestDeclaredAliasChainIsRejected(t *testing.T) {
	t.Parallel()

	for _, chain := range []string{aliasChain(12), mergeChain(12)} {
		declared, err := parseForLimits(chain)
		require.NoError(t, err)
		last := "a11"
		if _, isAlias := declared.Docs[0].Anchors[last]; !isAlias {
			last = "m12"
		}
		opts := codec.WithParserOptions(parser.WithAnchors(declared.Docs[0].Anchors), parser.WithMergeKeys())
		for _, dst := range []any{new(any), new(map[string]any)} {
			t.Run(fmt.Sprintf("%s/%T", last, dst), func(t *testing.T) {
				requireLimit(t, limitsRoute{}, codec.Unmarshal([]byte("a: *"+last+"\n"), dst, opts))
			})
		}
	}
}

// unmarshalerText keeps the text UnmarshalYAML receives.
type unmarshalerText string

func (u *unmarshalerText) UnmarshalYAML(b []byte) error {
	*u = unmarshalerText(b)

	return nil
}

// TestDocumentWithoutAliasMeetsNoLimit reads the densest document there is: each value takes 2 bytes.
func TestDocumentWithoutAliasMeetsNoLimit(t *testing.T) {
	t.Parallel()

	src := "a: {b: [" + strings.Repeat("1,", 20_000) + "]}\nm: {<<: {<<: {<<: {k: 1}}}}\n"
	for _, route := range limitsRoutes[map[string]map[string]any]() {
		assert.NoErrorf(t, route.run(src), "%s", route.name)
	}
}

// TestLimitsHoldForTheWholeStream checks that the documents of a stream share one limit. It repeats a document at the
// limit: each repeat costs more than it adds to the limit, because the 1024 values every limit starts with count once.
func TestLimitsHoldForTheWholeStream(t *testing.T) {
	t.Parallel()

	for _, entry := range []string{"*b", "{<<: *b}"} {
		doc := func(n int) string { return templateUses(entry, n) }
		most := mostAliases(doc, limitsRoutes[templateDestination]()[0].run)
		src := doc(most) + "---\n"

		for _, newDst := range []func() any{
			func() any { return new(any) },
			func() any { return new(templateDestination) },
		} {
			for _, opts := range [][]codec.DecodeOption{nil, {codec.CommentToMap(codec.CommentMap{})}} {
				t.Run(fmt.Sprintf("%s/%T/%d options", entry, newDst(), len(opts)), func(t *testing.T) {
					t.Parallel()

					opts := append(opts, codec.WithParserOptions(parser.WithMergeKeys()))
					dec := codec.NewDecoder(strings.NewReader(src), opts...)
					require.NoError(t, dec.Decode(newDst()))

					dec = codec.NewDecoder(strings.NewReader(strings.Repeat(src, 8)), opts...)
					var err error
					for err == nil {
						err = dec.Decode(newDst())
					}
					require.ErrorIs(t, err, yamlerrors.ErrExcessiveAliasing)
				})
			}
		}
	}
}

// textRoute is one way to copy the text of an alias.
type textRoute struct {
	name string
	run  func(src string) error
	// shared marks a destination where the aliases share one string.
	shared bool
}

func textRoutes() []textRoute {
	decode := func(name string, shared bool, newDst func() any, opts ...codec.DecodeOption) textRoute {
		return textRoute{name: name, shared: shared, run: func(src string) error {
			return codec.Unmarshal([]byte(src), newDst(), opts...)
		}}
	}
	byTree := codec.CommentToMap(codec.CommentMap{})

	return []textRoute{
		decode("any", true, func() any { return new(any) }),
		decode("any, by the tree", true, func() any { return new(any) }, byTree),
		decode("map of any", true, func() any { return new(map[string]any) }),
		decode("strings", true, func() any { return new(map[string][]string) }),
		decode("strings, by the tree", true, func() any { return new(map[string][]string) }, byTree),
		decode("RawMessage", false, func() any { return new(map[string][]codec.RawMessage) }),
		decode("Unmarshaler", false, func() any { return new(map[string][]unmarshalerText) }),
		decode("TextUnmarshaler", false, func() any { return new(map[string][]textUnmarshaler) }),
		{name: "ToJSON", run: func(src string) error {
			_, err := codec.ToJSON([]byte(src))

			return err
		}},
		{name: "NodeToValue", run: func(src string) error {
			file, err := parseForLimits(src)
			if err != nil {
				return err
			}

			return codec.NodeToValue(file.Docs[0].Body, new(map[string][]codec.RawMessage))
		}},
	}
}

type textUnmarshaler []byte

func (u *textUnmarshaler) UnmarshalText(b []byte) error {
	*u = b

	return nil
}

// TestLongStringNamedManyTimes checks that a destination needing a copy of a string for each alias meets a limit, and
// that the others share one copy.
func TestLongStringNamedManyTimes(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 50_000)
	for _, scalar := range []string{long, "!!str " + long, "|\n  " + long + "\n"} {
		src := "a: [&a " + scalar + "]\nb: [" + repeatAlias("a", 4_000) + "]\n"
		if strings.HasPrefix(scalar, "|") {
			src = "a:\n- &a " + scalar + "b: [" + repeatAlias("a", 4_000) + "]\n"
		}
		few := strings.Replace(src, repeatAlias("a", 4_000), repeatAlias("a", 50), 1)
		for _, route := range textRoutes() {
			t.Run(scalar[:5]+"/"+route.name, func(t *testing.T) {
				require.NoError(t, route.run(few))

				err := route.run(src)
				if route.shared {
					require.NoError(t, err)

					return
				}
				requireLimit(t, limitsRoute{}, err)
				require.ErrorContains(t, err, "bytes against a budget of")
			})
		}
	}
}

// TestLongBinaryNamedManyTimes checks a "!!binary" read into a []byte, which decodes the text again for each alias.
func TestLongBinaryNamedManyTimes(t *testing.T) {
	t.Parallel()

	src := "a: [&a !!binary " + strings.Repeat("QUJD", 12_500) + "]\nb: [" + repeatAlias("a", 4_000) + "]\n"
	requireLimit(t, limitsRoute{}, codec.Unmarshal([]byte(src), new(map[string][][]byte)))
	requireLimit(t, limitsRoute{},
		codec.Unmarshal([]byte(src), new(map[string][][]byte), codec.CommentToMap(codec.CommentMap{})))
}

// TestAliasesShareALongString checks that the aliases of a long string hold one copy of it.
func TestAliasesShareALongString(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 200)
	for _, scalar := range []string{long, "!!str " + long} {
		src := []byte("a: [&a " + scalar + "]\nb: [*a, *a, *a]\n")
		for _, opts := range [][]codec.DecodeOption{nil, {codec.CommentToMap(codec.CommentMap{})}} {
			var got struct {
				B []string `yaml:"b"`
			}
			require.NoError(t, codec.Unmarshal(src, &got, opts...))
			require.Equal(t, []string{long, long, long}, got.B)
			assert.Same(t, unsafe.StringData(got.B[0]), unsafe.StringData(got.B[1]))
			assert.Same(t, unsafe.StringData(got.B[0]), unsafe.StringData(got.B[2]))

			var values map[string]any
			require.NoError(t, codec.Unmarshal(src, &values, opts...))
			b, isSeq := values["b"].([]any)
			require.True(t, isSeq)
			first, _ := b[0].(string)
			last, _ := b[2].(string)
			require.Equal(t, long, first)
			assert.Same(t, unsafe.StringData(first), unsafe.StringData(last))
		}
	}
}

// TestSharedStringsHoldTheirOwnText checks that two long strings read through aliases keep their own text, in a stream
// whose documents reuse the same anchors.
func TestSharedStringsHoldTheirOwnText(t *testing.T) {
	t.Parallel()

	var src strings.Builder
	for i := range 5 {
		a, b := strings.Repeat(strconv.Itoa(i), 100), strings.Repeat(string(rune('a'+i)), 100)
		fmt.Fprintf(&src, "x: [&a '%s', &b \"\\x41%s\", *a, *b, *a, *b]\n---\n", a, b)
	}
	for _, opts := range [][]codec.DecodeOption{nil, {codec.CommentToMap(codec.CommentMap{})}} {
		dec := codec.NewDecoder(strings.NewReader(src.String()), opts...)
		for i := range 5 {
			var got map[string][]string
			require.NoError(t, dec.Decode(&got))
			a, b := strings.Repeat(strconv.Itoa(i), 100), "A"+strings.Repeat(string(rune('a'+i)), 100)
			assert.Equal(t, []string{a, b, a, b, a, b}, got["x"])
		}
	}
}
