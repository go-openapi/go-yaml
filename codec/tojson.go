// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec/internal/astutils"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

func toJSON(src []byte, opts ...parser.Option) ([]byte, error) {
	// On the workload corpus, the size of the JSON is between half the source and a little under it:
	// 0.51x on golang_source, 0.93x on twitter_status.
	// One allocation of the source's length therefore holds all of it.
	// Without it, appendJSONString makes a quarter of the conversion's allocations,
	// almost all of them to double the buffer.
	out := make([]byte, 0, len(src))

	tokens := ToJSONTokens(src, opts...)
	tokens.bounded = true
	comma := false
	for tok := range tokens.Tokens() {
		out, comma = appendJSONToken(out, tok, comma)
	}
	if err := tokens.Err(); err != nil {
		return nil, err
	}

	return out, nil
}

// appendJSONToken writes one token as JSON text, with the separator in front of
// it, and reports whether the next token takes a comma.
//
// The tokens do not include "," and ":", so appendJSONToken adds them:
// a comma in front of anything that follows a value or a closer, and a colon after a key.
func appendJSONToken(out []byte, tok JSONToken, comma bool) ([]byte, bool) {
	switch tok.Kind {
	case JSONObjectEnd:
		return append(out, '}'), true
	case JSONArrayEnd:
		return append(out, ']'), true
	default:
		// nothing to do
	}
	if comma {
		out = append(out, ',')
	}

	switch tok.Kind {
	case JSONObjectStart:
		return append(out, '{'), false
	case JSONArrayStart:
		return append(out, '['), false
	case JSONKey:
		return append(appendJSONString(out, tok.Value), ':'), false
	case JSONString:
		return appendJSONString(out, tok.Value), true
	case JSONNumber:
		return append(out, tok.Value...), true
	case JSONBool:
		return strconv.AppendBool(out, tok.Bool), true
	default:
		return append(out, "null"...), true
	}
}

// tagReader reads the node under a tag. err holds the error when the tag names a
// kind its node is not.
//
// Only jsonTokener uses it: [ToJSON] writes the tokens of [ToJSONTokens], and reads no tag itself.
type tagReader struct {
	err error
}

// scalarToken returns the JSON token for one scalar node.
//
// It reads the node's own fields and does not call GetValue, which returns an any.
// Boxing a string costs one allocation, and a document is mostly strings:
// ast.StringNode.GetValue would make 9% of a conversion's allocations.
func scalarToken(n ast.Node) JSONToken {
	switch t := n.(type) {
	case *ast.StringNode:
		return JSONToken{Kind: JSONString, Value: t.Value}
	case *ast.NullNode:
		return JSONToken{Kind: JSONNull}
	case *ast.BoolNode:
		return JSONToken{Kind: JSONBool, Bool: t.Value}
	case *ast.InfinityNode, *ast.NanNode:
		return JSONToken{Kind: JSONNull}
	case *ast.FloatNode:
		if tk := t.GetToken(); tk != nil {
			// Keep the digits of the document when they are a valid JSON number.
			// Reading them into a float64 and writing them back rounds them:
			// "0.1234567890123456789012345" comes out as 0.12345678901234568, seventeen digits of twenty-five.
			// The token takes the source's own string, so nothing is parsed or copied.
			if isJSONNumber(tk.Value) {
				return numberToken(tk.Value)
			}
			if text, ok := decimalJSON(tk.Value, tk.Type); ok {
				return numberToken(text)
			}
			if f, ok := token.ParseFloat(tk.Value, tk.Type); ok {
				return float64Token(f)
			}
		}

		return floatToken(astutils.JSONScalarOf(t))
	case *ast.IntegerNode:
		if tk := t.GetToken(); tk != nil {
			if isJSONNumber(tk.Value) {
				// Keep the digits of the document when they are a valid JSON integer.
				// "-0" is a JSON number, and reading it with strconv would write it back as "0", a different literal.
				return numberToken(tk.Value)
			}
			if u, negative, ok := token.ParseWholeNumber(tk.Value, tk.Type); ok {
				digits := strconv.FormatUint(u, 10)
				if negative && u != 0 {
					digits = "-" + digits
				}

				return numberToken(digits)
			}
		}

		return valueToken(astutils.JSONScalarOf(t))
	case *ast.LiteralNode:
		if t.Value == nil {
			return JSONToken{Kind: JSONNull}
		}

		return JSONToken{Kind: JSONString, Value: t.Value.Value}
	default:
		return valueToken(astutils.JSONScalarOf(n))
	}
}

// numberToken returns a number token for digits that are already a valid JSON number.
func numberToken(digits string) JSONToken {
	return JSONToken{Kind: JSONNumber, Value: digits}
}

// name returns the name of a mapping entry whose key is tok.
// A JSON member name is a string, so it returns the digits of a number, and "true" or "false" for a bool.
func (tok JSONToken) name() string {
	switch tok.Kind {
	case JSONKey, JSONString, JSONNumber:
		return tok.Value
	case JSONBool:
		return strconv.FormatBool(tok.Bool)
	default:
		return "null"
	}
}

// taggedValue returns the JSON token of a tagged scalar, and reports whether the tag names a scalar type.
//
// [ast.TagNode.Resolve] decides whether the tag applies,
// for taggedValue and for the decoder alike, so both reject "!!timestamp not-a-date".
// taggedValue only converts the value: it writes a date as a string, where the decoder builds a time.Time.
//
// A "%TAG" line can give a handle another prefix.
// "!!int" under such a line names a type of the document, and not YAML's.
// Resolve reads the URI and returns it unresolved, and the value is written as if it had no tag.
//
// key marks a tag written on a mapping key.
// A key takes the canonical name of its value, as a bare key does: "!!float 1e3" names its entry 1000.0, as "1e3" does.
// taggedValue therefore reads a float key into a value, and writes a float value from its digits.
func (w *tagReader) taggedValue(t *ast.TagNode, key bool) (JSONToken, bool) {
	res := t.Resolve()

	switch res.Verdict {
	case ast.TagUnresolved:
		// A local tag, a foreign one, or a name YAML's repository does not define.
		// Write the node by its kind, and the empty node as the empty string, as Decoder.nodeToValue reads it.
		if res.Empty {
			return JSONToken{Kind: JSONString, Value: ""}, true
		}

		return JSONToken{}, false
	case ast.TagKindMismatch:
		w.fail(yamlerrors.NewSyntax(
			fmt.Sprintf("%s does not support this kind of node", res.Tag), t.GetToken()))

		return JSONToken{}, false
	case ast.TagValueMismatch:
		if res.Lax {
			// Under parser.WithLaxTags, the scalar's text replaces a value the tag cannot read.
			return JSONToken{Kind: JSONString, Value: res.Text}, true
		}

		w.fail(yamlerrors.NewSyntax(
			fmt.Sprintf("cannot read %q as %s", res.Text, res.Tag), tagErrorToken(t)))

		return JSONToken{}, false
	default:
		// nothing to do
	}

	if res.Empty {
		// "!!str", "!!binary" and "!!null" with no value under them. The
		// decoder gives the same value for the same document.
		return tagZeroToken(res.Tag), true
	}

	switch res.Tag {
	case token.StringTag:
		return JSONToken{Kind: JSONString, Value: res.Text}, true
	case token.IntegerTag:
		return valueToken(taggedInteger(res.Text, res.Schema)), true
	case token.FloatTag:
		if base, ok := token.FloatBase(res.Text, res.Schema); ok && !key {
			if text, ok := decimalJSON(res.Text, base); ok {
				return numberToken(text), true
			}
		}

		return floatToken(taggedFloat(res.Text, res.Schema)), true
	case token.BooleanTag:
		b, _ := token.ParseBool(strings.ToLower(res.Text))

		return JSONToken{Kind: JSONBool, Bool: b}, true
	case token.NullTag:
		return JSONToken{Kind: JSONNull}, true
	case token.BinaryTag:
		return binaryToken(res.Text), true
	case token.TimestampTag:
		// JSON has no date, so a timestamp is written as a string.
		// The string holds the instant in RFC 3339, and not the source text.
		//
		// yaml.org/type/timestamp.html accepts a "t" or a space for the "T", a date with no time,
		// and a zone as short as "-5".
		// RFC 3339 accepts none of these.
		// Writing the source text would give two strings for one instant written two ways.
		//
		// Resolve has read the timestamp already, so this cannot fail.
		stamp, _ := token.ParseTimestamp(res.Text)

		return JSONToken{Kind: JSONString, Value: stamp.Format(time.RFC3339Nano)}, true
	default:
		// A tag naming a kind: !!seq, !!map, !!set, !!omap, !!merge. The node
		// writes itself.
		return JSONToken{}, false
	}
}

// tagZeroToken returns the JSON token of a tag with no value under it.
// For the decoder, [tagZero] returns the same value.
func tagZeroToken(tag token.ReservedTagKeyword) JSONToken {
	switch tag {
	case token.StringTag:
		return JSONToken{Kind: JSONString}
	case token.BinaryTag:
		// "!!binary" with nothing after it gives the empty byte string, whose base64 text is empty.
		return JSONToken{Kind: JSONString}
	default:
		return JSONToken{Kind: JSONNull}
	}
}

func (w *tagReader) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

// taggedInteger returns the whole number under a "!!int".
// It returns 0 for a text that is not a number, and the whole part of one written as a float: "!!int 3.7" gives 3.
func taggedInteger(text string, schema token.Schema) any {
	base, ok := token.IntegerBase(text, schema)
	if !ok {
		// This never runs: for a text with unreadable digits, ast.TagNode.Resolve reports a mismatch,
		// and the conversion returns an error before this call.
		return int64(0)
	}
	if n, parsed := token.ParseInteger(text, base); parsed {
		return n
	}
	if b, big := token.ParseBigInteger(text, base); big {
		// A number wider than a machine word keeps its digits, as the same number does untagged.
		// An int64 would give math.MinInt64 for "!!int 123456789012345678901".
		return b
	}

	return int64(0)
}

// taggedFloat returns the number under a "!!float", as a float64, or as a *big.Float when it needs one.
//
// Outside the range of float64, strconv.ParseFloat returns an infinity or a zero.
// Writing that value would give the wrong number for "!!float 1e+310" and for "!!float 1e-400".
// token.ParseBigFloat reads both, as it does for the untagged numbers.
func taggedFloat(text string, schema token.Schema) any {
	base, ok := token.FloatBase(text, schema)
	if !ok {
		return float64(0)
	}
	switch base {
	case token.NanType:
		return math.NaN()
	case token.InfinityType:
		if strings.HasPrefix(text, "-") {
			return math.Inf(-1)
		}

		return math.Inf(0)
	default:
		// nothing to do
	}
	if base.IsInteger() {
		// A whole number under "!!float".
		// Read the digits in the base set by the schema, then widen the number: "!!float 017" gives 15 under 1.1.
		// Reading the text under 1.2 would give 0 for every base but decimal.
		return integerAsFloat(text, base)
	}
	if f, parsed := token.ParseFloat(text, base); parsed {
		return f
	}
	if f, past := token.FloatPastRange(text, base); past {
		return f
	}
	if b, big := token.ParseBigFloat(text, base); big {
		return b
	}

	return float64(0)
}

// integerAsFloat widens a whole number written in any base to a real number. It
// returns a *big.Float for a number that no float64 holds.
func integerAsFloat(text string, base token.Type) any {
	if u, negative, ok := token.ParseWholeNumber(text, base); ok {
		f := float64(u)
		if negative {
			return -f
		}

		return f
	}
	if b, ok := token.ParseBigInteger(text, base); ok {
		return new(big.Float).SetInt(b)
	}

	return float64(0)
}

// valueToken returns the JSON token for one Go value.
//
// A number keeps its digits whatever its width, because JSON bounds neither integers nor floats:
// RFC 8259 section 6 leaves the range to the reader.
// valueToken writes a *big.Int or a *big.Float, for a value too wide for a machine word, with all its digits.
// encoding/json rejects a number past 1e308 into a float64, and rounds one below 1e-324 to zero.
// A reader that needs either uses json.Number.
//
// Infinity and NaN become null, because JSON cannot write them.
// encoding/json returns an error for them.
//
// v has one of the types that ast.ScalarNode.GetValue, taggedInteger and taggedFloat return.
// Any other type gives null.
func valueToken(v any) JSONToken {
	switch t := v.(type) {
	case nil:
		return JSONToken{Kind: JSONNull}
	case string:
		return JSONToken{Kind: JSONString, Value: t}
	case bool:
		return JSONToken{Kind: JSONBool, Bool: t}
	case int:
		return numberToken(strconv.FormatInt(int64(t), 10))
	case int64:
		return numberToken(strconv.FormatInt(t, 10))
	case uint64:
		return numberToken(strconv.FormatUint(t, 10))
	case float64:
		if math.IsInf(t, 0) || math.IsNaN(t) {
			return JSONToken{Kind: JSONNull}
		}

		return numberToken(strconv.FormatFloat(t, 'g', -1, 64))
	case *big.Int:
		return numberToken(t.String())
	case *big.Float:
		if t.IsInf() {
			return JSONToken{Kind: JSONNull}
		}

		return numberToken(t.Text('g', -1))
	default:
		return JSONToken{Kind: JSONNull}
	}
}

// floatToken returns the JSON token for a value that YAML read as a float.
//
// It keeps a fractional part: 1.0 is written "1.0".
// JSON has one number type, so 1.0 and 1 are the same value there,
// but a bare "1" would read as an integer when the JSON is converted back to YAML.
func floatToken(v any) JSONToken {
	tok := valueToken(v)
	if tok.Kind == JSONNumber {
		tok.Value = withFraction(tok.Value)
	}

	return tok
}

// float64Token is floatToken for a float64.
// Every float of a document that fits in a float64 takes this path.
func float64Token(f float64) JSONToken {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return JSONToken{Kind: JSONNull}
	}

	return numberToken(withFraction(strconv.FormatFloat(f, 'g', -1, 64)))
}

// isJSONNumber reports whether text is a valid JSON number.
//
// YAML accepts several floats that JSON rejects:
// ".5" and "5." have no digit on one side of the point, "+1.0" has a plus sign,
// "007.5" has leading zeros, ".inf" and ".nan" are words, and YAML 1.1 allows "_" between digits.
// The caller converts those instead of copying them.
func isJSONNumber(text string) bool {
	i := 0
	if i < len(text) && text[i] == '-' {
		i++
	}

	// An integer part of one digit, or several not opening with a zero.
	start := i
	for i < len(text) && text[i] >= '0' && text[i] <= '9' {
		i++
	}
	if i == start || (i-start > 1 && text[start] == '0') {
		return false
	}

	if i < len(text) && text[i] == '.' {
		i++
		if i = digitsFrom(text, i); i < 0 {
			return false
		}
	}

	if i < len(text) && (text[i] == 'e' || text[i] == 'E') {
		i++
		if i < len(text) && (text[i] == '+' || text[i] == '-') {
			i++
		}
		if i = digitsFrom(text, i); i < 0 {
			return false
		}
	}

	return i == len(text)
}

// decimalJSON rewrites the text of a decimal float, or of a decimal integer under "!!float", as a JSON number.
// It reports false for any other text.
//
// JSON's number grammar is narrower than YAML's: no "+", no leading zero, a digit on each side of a point, no "_".
//
// Rewriting the text keeps every digit of the source.
// Reading the number into a Go value rounds it:
// "+0.12345678901234567890123" would come out as 0.12345678901234568, and ".5e10" as 5e+09.
// A number past 1e+1000 or under 1e-1000,
// which the decoder reads as an infinity or zero, would be written as null or 0.0.
// YAML 1.1's base-60 floats, and its octal, hex and binary integers, are still converted through their value.
func decimalJSON(text string, typ token.Type) (string, bool) {
	if typ != token.FloatType && typ != token.IntegerType {
		return "", false
	}
	spelled, ok := jsonNumberText(text)
	if !ok {
		return "", false
	}

	return withFraction(spelled), true
}

// jsonNumberText rewrites a YAML decimal float as a JSON number:
// no "+", no "_", at least one digit and no leading zero before the point, and no point with nothing after it.
// It reports false when the result is not a JSON number.
func jsonNumberText(text string) (string, bool) {
	s := strings.ReplaceAll(text, "_", "")

	var b strings.Builder
	b.Grow(len(s) + 1)
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			b.WriteByte('-')
		}
		s = s[1:]
	}

	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	whole := strings.TrimLeft(s[:i], "0")
	if whole == "" {
		whole = "0"
	}
	b.WriteString(whole)
	s = s[i:]

	if s != "" && s[0] == '.' {
		j := 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > 1 {
			b.WriteString(s[:j])
		}
		s = s[j:]
	}
	b.WriteString(s)

	out := b.String()

	return out, isJSONNumber(out)
}

// digitsFrom returns the index just past the digits at the start of text[i:], or -1 when there are none.
func digitsFrom(text string, i int) int {
	start := i
	for i < len(text) && text[i] >= '0' && text[i] <= '9' {
		i++
	}
	if i == start {
		return -1
	}

	return i
}

// withFraction appends ".0" to digits that hold no point and no exponent, so they
// read as a float.
func withFraction(digits string) string {
	for i := range len(digits) {
		switch digits[i] {
		case '.', 'e', 'E':
			return digits
		}
	}

	return digits + ".0"
}

// binaryToken returns a "!!binary" scalar as the document's base64 string, in
// canonical form: the same characters, without the line breaks allowed by
// RFC 2045.
//
// JSON has no binary type, and a JSON string is UTF-8, so it cannot hold arbitrary bytes.
// The token therefore holds the encoded text, as encoding/json writes a []byte.
// binaryToken does not decode the bytes and encode them again:
// ast.TagNode.Resolve has already read the text as base64, and only the line breaks differ from the canonical form.
func binaryToken(text string) JSONToken {
	canonical := token.CanonicalBase64(text)
	if _, err := base64.StdEncoding.DecodeString(canonical); err != nil {
		return JSONToken{Kind: JSONString, Value: text}
	}

	return JSONToken{Kind: JSONString, Value: canonical}
}

// appendJSONString writes s as a JSON string. A string that needs an escape goes
// through encoding/json, so the escape rules are the standard library's.
func appendJSONString(out []byte, s string) []byte {
	if plainJSONString(s) {
		out = append(out, '"')
		out = append(out, s...)

		return append(out, '"')
	}

	text, err := json.Marshal(s)
	if err != nil {
		return append(out, `""`...)
	}

	return append(out, text...)
}

// plainJSONString reports whether s can be written between quotes without an escape.
func plainJSONString(s string) bool {
	for i := range len(s) {
		if c := s[i]; c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}

	return true
}
