// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package ast_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// tagOf returns the tag node of a one-entry mapping "k: <value>".
func tagOf(t *testing.T, src string) *ast.TagNode {
	t.Helper()

	f, err := parser.ParseBytes([]byte(src))
	require.NoError(t, err)

	body, ok := f.Docs[0].Body.(*ast.MappingNode)
	require.True(t, ok, "%q is not a mapping", src)
	require.Len(t, body.Values, 1)

	tag, ok := body.Values[0].Value.(*ast.TagNode)
	require.True(t, ok, "%q does not hang a tag on its value, got %T", src, body.Values[0].Value)

	return tag
}

// TestResolveClassifiesEveryTaggedNode checks the verdict of Resolve for each tag and each kind of scalar.
//
// The decoder and the JSON converter both read this verdict, so they accept and reject the same tagged nodes.
func TestResolveClassifiesEveryTaggedNode(t *testing.T) {
	for _, tc := range []struct {
		src     string
		tag     token.ReservedTagKeyword
		verdict ast.TagVerdict
		text    string
		empty   bool
	}{
		// A tag naming what the scalar is.
		{src: "k: !!int 5\n", tag: token.IntegerTag, text: "5"},
		{src: "k: !!int 0x1F\n", tag: token.IntegerTag, text: "0x1F"},
		{src: "k: !!int 123456789012345678901234567890\n", tag: token.IntegerTag, text: "123456789012345678901234567890"},
		{src: "k: !!float 1.5\n", tag: token.FloatTag, text: "1.5"},
		{src: "k: !!float .inf\n", tag: token.FloatTag, text: ".inf"},
		{src: "k: !!bool true\n", tag: token.BooleanTag, text: "true"},
		{src: "k: !!bool YES\n", tag: token.BooleanTag, text: "YES"},
		{src: "k: !!null ~\n", tag: token.NullTag, text: "~"},
		{src: "k: !!binary aGk=\n", tag: token.BinaryTag, text: "aGk="},
		{src: "k: !!timestamp 2001-12-14\n", tag: token.TimestampTag, text: "2001-12-14"},

		// A tag keeps the text the scalar was written with, not what the schema
		// read into it.
		{src: "k: !!str 0x10\n", tag: token.StringTag, text: "0x10"},
		{src: "k: !!str Null\n", tag: token.StringTag, text: "Null"},
		{src: "k: !!str 5\n", tag: token.StringTag, text: "5"},

		// A tag naming a type the scalar is not.
		{src: "k: !!bool 7\n", tag: token.BooleanTag, verdict: ast.TagValueMismatch, text: "7"},
		{src: "k: !!int abc\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "abc"},
		{src: "k: !!float xyz\n", tag: token.FloatTag, verdict: ast.TagValueMismatch, text: "xyz"},

		// A float under "!!int".
		// tag:yaml.org,2002:int names the whole numbers, and none of these is one.
		// Resolve rejects them instead of truncating: ".inf" and ".nan" have no integer to truncate to.
		{src: "k: !!int 1.9\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "1.9"},
		{src: "k: !!int -1.9\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "-1.9"},
		{src: "k: !!int 1e3\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "1e3"},
		{src: "k: !!int 1e400\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "1e400"},
		{src: "k: !!int .inf\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: ".inf"},
		{src: "k: !!int -.inf\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "-.inf"},
		{src: "k: !!int .nan\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: ".nan"},
		{src: "k: !!int .NAN\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: ".NAN"},

		// Go reads these as integers, and the 1.2 core schema does not.
		// strconv.ParseInt(text, 0, 64) takes a sign on a hex number, a capital "X", a "0b" prefix and "_" separators.
		// Resolve takes the base from the type that the scanner gave the scalar, so these resolve under "%YAML 1.1":
		// see TestAnIntegerTagReadsTheBaseTheSchemaTyped.
		{src: "k: !!int -0x10\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "-0x10"},
		{src: "k: !!int +0x10\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "+0x10"},
		{src: "k: !!int 0X10\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "0X10"},
		{src: "k: !!int 0b101\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "0b101"},
		{src: "k: !!int 1_000\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "1_000"},

		// Go reads the first two as floats, and the 1.2 core schema reads none of the three.
		// "0x1p-2" is a hexadecimal float in Go and in no YAML schema.
		// "1_0.5" has separators, which 1.1 allows and 1.2 does not.
		{src: "k: !!float 0x1p-2\n", tag: token.FloatTag, verdict: ast.TagValueMismatch, text: "0x1p-2"},
		{src: "k: !!float 1_0.5\n", tag: token.FloatTag, verdict: ast.TagValueMismatch, text: "1_0.5"},
		{src: "k: !!float 190:20:30.5\n", tag: token.FloatTag, verdict: ast.TagValueMismatch, text: "190:20:30.5"},

		// A whole number is a real number, so an integer reads under "!!float"
		// in whatever base its schema gave it.
		{src: "k: !!float 1\n", tag: token.FloatTag, text: "1"},
		{src: "k: !!float 0x10\n", tag: token.FloatTag, text: "0x10"},
		{src: "k: !!null 5\n", tag: token.NullTag, verdict: ast.TagValueMismatch, text: "5"},
		{src: "k: !!binary not base64!\n", tag: token.BinaryTag, verdict: ast.TagValueMismatch, text: "not base64!"},
		{src: "k: !!timestamp not-a-date\n", tag: token.TimestampTag, verdict: ast.TagValueMismatch, text: "not-a-date"},

		// A tag standing on nothing stands on the empty scalar (§7.2). "!!str"
		// and "!!binary" read it; no integer, float, boolean or date is spelled
		// with no characters, so those four are rejected as "!!int ''" is.
		{src: "k: !!int\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, empty: true},
		{src: "k: !!float\n", tag: token.FloatTag, verdict: ast.TagValueMismatch, empty: true},
		{src: "k: !!bool\n", tag: token.BooleanTag, verdict: ast.TagValueMismatch, empty: true},
		{src: "k: !!timestamp\n", tag: token.TimestampTag, verdict: ast.TagValueMismatch, empty: true},
		{src: "k: !!int ''\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, empty: true},
		{src: "k: !!int null\n", tag: token.IntegerTag, verdict: ast.TagValueMismatch, text: "null", empty: true},
		{src: "k: !!binary\n", tag: token.BinaryTag, empty: true},
		{src: "k: !!str\n", tag: token.StringTag, empty: true},
		{src: "k: !!null\n", tag: token.NullTag, empty: true},

		// A tag this library has no rule for. §6.9.1 hands a local tag to the
		// application, so none of these is a failure.
		{src: "k: !fred x\n", verdict: ast.TagUnresolved, text: "x"},
		{src: "k: !Ref x\n", verdict: ast.TagUnresolved, text: "x"},
		{src: "k: !<tag:example.com,2000:z> x\n", verdict: ast.TagUnresolved, text: "x"},
		{src: "k: ! x\n", verdict: ast.TagUnresolved, text: "x"},
		{src: "k: !!fred x\n", verdict: ast.TagUnresolved, text: "x"},
		{src: "k: !!value x\n", verdict: ast.TagUnresolved, text: "x"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			got := tagOf(t, tc.src).Resolve()

			assert.Equal(t, tc.tag, got.Tag, "tag")
			assert.Equal(t, tc.verdict, got.Verdict, "verdict, got %s", got.Verdict)
			assert.Equal(t, tc.text, got.Text, "text")
			assert.Equal(t, tc.empty, got.Empty, "empty")
		})
	}
}

// TestResolveReportsAKindMismatch covers a tag naming a kind its node is not.
//
// Such a document is valid YAML by its grammar, and the tag does not fit the node.
// Resolve reports it, whatever policy the caller reads tags with.
//
// The nodes are built by hand, because Resolve needs only the node.
// TestParseReadsATagNamingAnotherKind in package parser covers the parsed documents.
func TestResolveReportsAKindMismatch(t *testing.T) {
	for _, tc := range []struct {
		name  string
		uri   string
		value ast.Node
	}{
		{name: "!!seq on a scalar", uri: token.YAMLTagPrefix + "seq", value: scalar("5")},
		{name: "!!map on a scalar", uri: token.YAMLTagPrefix + "map", value: scalar("5")},
		{name: "!!set on a scalar", uri: token.YAMLTagPrefix + "set", value: scalar("5")},
		{name: "!!omap on a scalar", uri: token.YAMLTagPrefix + "omap", value: scalar("5")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, ast.TagKindMismatch, taggedBy(tc.uri, tc.value).Resolve().Verdict)
		})
	}

	t.Run("a scalar tag on a collection", func(t *testing.T) {
		f, err := parser.ParseBytes([]byte("k: [1, 2]\n"))
		require.NoError(t, err)
		seq := f.Docs[0].Body.(*ast.MappingNode).Values[0].Value

		got := taggedBy(token.YAMLTagPrefix+"str", seq).Resolve()
		assert.Equal(t, ast.TagKindMismatch, got.Verdict)
		assert.Equal(t, token.StringTag, got.Tag)
	})

	t.Run("a collection tag on nothing is the tag's default", func(t *testing.T) {
		// The document left the node out rather than writing one of the wrong
		// kind, so there is nothing to mismatch.
		assert.Equal(t, ast.TagResolved, tagOf(t, "k: !!seq\n").Resolve().Verdict)
	})
}

// TestResolveTellsTheTwoCollectionKindsApart covers a tag naming one collection
// kind and standing on the other.
//
// "!!map" on a sequence and "!!seq" on a mapping are kind mismatches, as both are on a scalar.
//
// "!!omap" is here for its kind alone.
// The codec checks that it holds a sequence of one-entry mappings, and has its own message for that.
func TestResolveTellsTheTwoCollectionKindsApart(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want ast.TagVerdict
	}{
		{"k: !!seq [1]\n", ast.TagResolved},
		{"k: !!seq {x: 1}\n", ast.TagKindMismatch},
		{"k: !!map {x: 1}\n", ast.TagResolved},
		{"k: !!map [1]\n", ast.TagKindMismatch},
		{"k: !!set {x, y}\n", ast.TagResolved},
		{"k: !!set [1]\n", ast.TagKindMismatch},
		{"k: !!omap [{x: 1}]\n", ast.TagResolved},
		{"k: !!omap {x: 1}\n", ast.TagKindMismatch},
	} {
		assert.Equalf(t, tc.want, tagOf(t, tc.src).Resolve().Verdict, "%q", tc.src)
	}

	t.Run("through an anchor between the tag and the node", func(t *testing.T) {
		assert.Equal(t, ast.TagKindMismatch, tagOf(t, "k: !!map &a [1]\n").Resolve().Verdict)
	})

	t.Run("a written null is a scalar, and mismatches as one", func(t *testing.T) {
		// "null" written out is a scalar.
		// "k: !!map" with nothing after it leaves the node empty, and takes the tag's default.
		assert.Equal(t, ast.TagKindMismatch, tagOf(t, "k: !!map null\n").Resolve().Verdict)
		assert.Equal(t, ast.TagResolved, tagOf(t, "k: !!map\n").Resolve().Verdict)
	})
}

// taggedBy builds a tag node by hand, as a caller composing a tree does.
func taggedBy(uri string, value ast.Node) *ast.TagNode {
	tag := ast.Tag(token.New("!", "!", token.Position{}))
	tag.URI = uri
	tag.Value = value

	return tag
}

func scalar(text string) ast.Node { //nolint:unparam // general fixture builder; the tests so far all use "5"
	return ast.String(token.New(text, text, token.Position{}))
}

// TestResolveStepsOverAnAnchor covers "!!int &c 4", where the anchor stands
// between the tag and the scalar it types.
func TestResolveStepsOverAnAnchor(t *testing.T) {
	got := tagOf(t, "k: !!int &c 4\n").Resolve()

	assert.Equal(t, token.IntegerTag, got.Tag)
	assert.Equal(t, ast.TagResolved, got.Verdict)
	assert.Equal(t, "4", got.Text)
}
