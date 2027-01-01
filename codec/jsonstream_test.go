// SPDX-FileCopyrightText: Copyright 2027 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
)

var errBroken = errors.New("broken pipe")

// readersOf returns readers that hand src over whole, one byte at a time, with its last bytes and io.EOF together,
// and with empty reads.
func readersOf(src string) []io.Reader {
	return []io.Reader{
		strings.NewReader(src),
		iotest.OneByteReader(strings.NewReader(src)),
		iotest.DataErrReader(strings.NewReader(src)),
		&stutteringReader{r: strings.NewReader(src)},
	}
}

// stutteringReader returns no byte and no error one time out of two, which [io.Reader] allows.
type stutteringReader struct {
	r    io.Reader
	idle bool
}

func (s *stutteringReader) Read(p []byte) (int, error) {
	if s.idle = !s.idle; s.idle {
		return 0, nil
	}

	return s.r.Read(p)
}

// failingWriter fails once it has received left bytes.
type failingWriter struct{ left int }

func (w *failingWriter) Write(p []byte) (int, error) {
	if len(p) > w.left {
		return w.left, errBroken
	}
	w.left -= len(p)

	return len(p), nil
}

// longYAML returns a document longer than every buffer on the way.
func longYAML() string {
	var b strings.Builder
	b.WriteString("text: " + strings.Repeat("x", 20_000) + "\nitems:\n")
	for i := range 5_000 {
		fmt.Fprintf(&b, "- {id: %d, name: \"item \\\"%d\\\"\"}\n", i, i)
	}

	return b.String()
}

// TestWriteToJSONWritesWhatToJSONReturns compares the two over the workloads and the YAML Test Suite.
//
// A stream of several documents is the only accepted difference: WriteToJSON does not parse past the first.
func TestWriteToJSONWritesWhatToJSONReturns(t *testing.T) {
	t.Parallel()

	srcs := []string{longYAML()}
	for _, s := range jsonSources(t) {
		srcs = append(srcs, s.text)
	}

	var single, several int
	for _, src := range srcs {
		want, wantErr := codec.ToJSON([]byte(src))
		readers := readersOf(src)
		if len(src) > 100_000 {
			readers = readers[:1]
		}
		for _, r := range readers {
			var out bytes.Buffer
			err := codec.WriteToJSON(&out, r)
			if errors.Is(err, yamlerrors.ErrMultipleDocuments) {
				several++
				if wantErr == nil {
					require.Equalf(t, string(want), out.String(), "%.200q", src)
				}

				continue
			}
			single++
			if wantErr != nil {
				require.Errorf(t, err, "%.200q: ToJSON returns %v", src, wantErr)

				continue
			}
			require.NoErrorf(t, err, "%.200q", src)
			require.Equalf(t, string(want), out.String(), "%.200q", src)
		}
	}
	assert.Positive(t, several)
	t.Logf("%d conversions of one document, %d of several", single, several)
}

func TestWriteToJSONReadsOneDocument(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, src, want string
		// line is the line the error gives for another document, and 0 when there is none.
		line int
	}{
		{name: "one document", src: "a: 1\n", want: `{"a":1}`},
		{name: "two documents", src: "a: 1\n---\nb: 2\n", want: `{"a":1}`, line: 3},
		{name: "another on the marker line", src: "a: 1\n--- b\n", want: `{"a":1}`, line: 2},
		{name: "another after a document end", src: "a: 1\n...\nb: 2\n", want: `{"a":1}`, line: 3},
		{name: "another that is not valid", src: "a: 1\n---\n{bad\n", want: `{"a":1}`, line: 3},
		{name: "another after an empty one", src: "a: 1\n---\n---\n# c\n\nb\n", want: `{"a":1}`, line: 6},
		{name: "another after directives", src: "a: 1\n...\n%YAML 1.2\n---\nb\n", want: `{"a":1}`, line: 5},
		{name: "an empty first document", src: "---\n---\nb: 2\n", want: `null`, line: 3},
		{name: "a last marker", src: "a: 1\n---\n", want: `{"a":1}`},
		{name: "a last marker and a comment", src: "a: 1\n--- # c\n# d\n", want: `{"a":1}`},
		{name: "a document end and a comment", src: "a: 1\n...\n# c\n", want: `{"a":1}`},
		{name: "directives first", src: "%YAML 1.1\n---\na: yes\n", want: `{"a":true}`},
		{name: "a comment ended before the document", src: "# c\n...\na: 1\n", want: `{"a":1}`},
		{name: "a comment ended by a carriage return", src: "# c\ra: 1\r", want: `{"a":1}`},
		{name: "nothing", src: "", want: `null`},
		{name: "comments only", src: "# c\n", want: `null`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, r := range readersOf(tt.src) {
				var out bytes.Buffer
				err := codec.WriteToJSON(&out, r)
				assert.Equal(t, tt.want, out.String())
				if tt.line == 0 {
					require.NoError(t, err)

					continue
				}
				require.ErrorIs(t, err, yamlerrors.ErrMultipleDocuments)
				assert.Contains(t, err.Error(), fmt.Sprintf("at line %d,", tt.line))
			}
		})
	}
}

func TestWriteToJSONTakesParserOptions(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	require.ErrorIs(t, codec.WriteToJSON(&out, strings.NewReader("a: 1\na: 2\n")), yamlerrors.ErrDuplicateKey)

	out.Reset()
	require.NoError(t, codec.WriteToJSON(&out, strings.NewReader("a: 1\na: 2\n"), parser.WithAllowDuplicateMapKey()))
	assert.JSONEq(t, `{"a":1}`, out.String())
}

func TestWriteToJSONBoundsAliases(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, codec.WriteToJSON(io.Discard, strings.NewReader(aliasChain(20))), yamlerrors.ErrExcessiveAliasing)
}

// TestWriteToJSONPlacesErrorsInTheStream fails in a document that does not start at the first line.
func TestWriteToJSONPlacesErrorsInTheStream(t *testing.T) {
	t.Parallel()

	err := codec.WriteToJSON(io.Discard, strings.NewReader("# c\n...\na: 1\nb: .inf\n"))
	var yerr *yamlerrors.Error
	require.ErrorAs(t, err, &yerr)
	assert.EqualValues(t, 4, yerr.GetToken().Position.Line)
	assert.Contains(t, err.Error(), ">  4 | b: .inf")
}

func TestWriteToJSONReturnsReaderAndWriterErrors(t *testing.T) {
	t.Parallel()

	broken := iotest.ErrReader(errBroken)

	var out bytes.Buffer
	require.ErrorIs(t, codec.WriteToJSON(&out, io.MultiReader(strings.NewReader("a: 1\n"), broken)), errBroken)
	assert.Empty(t, out.String(), "the document is not complete")

	require.ErrorIs(t, codec.WriteToJSON(&out, io.MultiReader(strings.NewReader("a: 1\n...\n"), broken)), errBroken)
	assert.Equal(t, `{"a":1}`, out.String(), "the document is complete, and the reader fails after it")

	for _, left := range []int{0, 30_000} {
		require.ErrorIs(t, codec.WriteToJSON(&failingWriter{left: left}, strings.NewReader(longYAML())), errBroken)
	}
}

// TestWriteFromJSONWritesWhatFromJSONReturns compares the two over the JSON of the workloads and the YAML Test Suite,
// and over text that is not JSON.
func TestWriteFromJSONWritesWhatFromJSONReturns(t *testing.T) {
	t.Parallel()

	long, err := codec.ToJSON([]byte(longYAML()))
	require.NoError(t, err)
	srcs := []string{
		string(long), "", "  ", "a: b", `{"a": 1,}`, `['a']`, `{"a": 0x1F}`, `{"a": 1} # c`, `{"a": 1} {"b": 2}`, `{"a": 1`, `[1, 2`,
		`{"a": 1, "a": 2}`, `{"a": {"b": 1}, "c": {"b": 1}}`, `{"a\n": "\u00e9\ud83d\ude00"}`, `"x"`, `-1.5e-3`, `tru`,
	}
	for _, s := range jsonSources(t) {
		if src, err := codec.ToJSON([]byte(s.text)); err == nil {
			srcs = append(srcs, string(src))
		}
	}

	for _, src := range srcs {
		want, wantErr := codec.FromJSON([]byte(src))
		readers := readersOf(src)
		for _, r := range readers {
			var out bytes.Buffer
			err := codec.WriteFromJSON(&out, r)
			if wantErr == nil {
				require.NoErrorf(t, err, "%.200q", src)
				require.Equalf(t, string(want), out.String(), "%.200q", src)

				continue
			}
			for _, kind := range []error{yamlerrors.ErrNotJSONSyntax, yamlerrors.ErrDuplicateKey} {
				require.Equalf(t, errors.Is(wantErr, kind), errors.Is(err, kind), "%.200q: %v, and FromJSON %v", src, err, wantErr)
			}
		}
	}
}

func TestWriteFromJSONReturnsReaderAndWriterErrors(t *testing.T) {
	t.Parallel()

	for _, src := range []string{"", `{"a": [1, `, `{"a": 1}`} {
		err := codec.WriteFromJSON(io.Discard, io.MultiReader(strings.NewReader(src), iotest.ErrReader(errBroken)))
		require.ErrorIsf(t, err, errBroken, "%q", src)
		require.NotErrorIsf(t, err, yamlerrors.ErrNotJSONSyntax, "%q", src)
	}

	long, err := codec.ToJSON([]byte(longYAML()))
	require.NoError(t, err)
	for _, left := range []int{0, 30_000} {
		require.ErrorIs(t, codec.WriteFromJSON(&failingWriter{left: left}, bytes.NewReader(long)), errBroken)
	}
}

func TestWriteFromJSONStopsOnAReaderThatMakesNoProgress(t *testing.T) {
	t.Parallel()

	idle := readerFunc(func([]byte) (int, error) { return 0, nil })
	for _, src := range []string{"", `{"a`, `{"a": tr`, `{"a": 12`, `{"a": 1}`} {
		err := codec.WriteFromJSON(io.Discard, io.MultiReader(strings.NewReader(src), idle))
		require.ErrorIsf(t, err, io.ErrNoProgress, "%q", src)
		require.NotErrorIsf(t, err, yamlerrors.ErrNotJSONSyntax, "%q", src)
	}
	require.ErrorIs(t, codec.WriteToJSON(io.Discard, idle), io.ErrNoProgress)
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// TestWriteFromJSONLeavesTheSourceOfFromJSONAlone checks that a lexer used on a []byte does not read a stream into it
// when it is used again.
func TestWriteFromJSONLeavesTheSourceOfFromJSONAlone(t *testing.T) {
	src := []byte(`{"a": "` + strings.Repeat("x", 100_000) + `"}`)
	before := slices.Clone(src)
	for range 10 {
		_, err := codec.FromJSON(src)
		require.NoError(t, err)
		require.NoError(t, codec.WriteFromJSON(io.Discard, strings.NewReader(`{"b": [1, 2, 3]}`)))
	}
	assert.Equal(t, before, src)
}

func TestWriteFromJSONTokens(t *testing.T) {
	t.Parallel()

	tokens := codec.ToJSONTokens([]byte("a: {b: [1, x]}\n"))
	var out bytes.Buffer
	require.NoError(t, codec.WriteFromJSONTokens(&out, tokens.Tokens(), ast.WithIndentSequence(true)))
	require.NoError(t, tokens.Err())
	assert.Equal(t, "a:\n  b:\n    - 1\n    - x\n", out.String())

	require.ErrorIs(t, codec.WriteFromJSONTokens(io.Discard, slices.Values([]codec.JSONToken{
		{Kind: codec.JSONObjectStart},
	})), ast.ErrStreamOrder)
	require.ErrorIs(t, codec.WriteFromJSONTokens(io.Discard, slices.Values([]codec.JSONToken{
		{Kind: codec.JSONObjectStart},
		{Kind: codec.JSONKey, Value: "a"},
		{Kind: codec.JSONNull},
		{Kind: codec.JSONKey, Value: "a"},
		{Kind: codec.JSONNull},
		{Kind: codec.JSONObjectEnd},
	})), yamlerrors.ErrDuplicateKey)
	require.ErrorIs(t, codec.WriteFromJSONTokens(&failingWriter{}, tokens.Tokens()), errBroken)
}

func ExampleWriteToJSON() {
	r := strings.NewReader("name: petstore\ntags: [pets, store]\n")

	var w bytes.Buffer
	if err := codec.WriteToJSON(&w, r); err != nil {
		panic(err)
	}
	fmt.Println(w.String())
	// Output:
	// {"name":"petstore","tags":["pets","store"]}
}

func ExampleWriteFromJSON() {
	r := strings.NewReader(`{"name": "petstore", "tags": ["pets", "store"]}`)

	var w bytes.Buffer
	if err := codec.WriteFromJSON(&w, r); err != nil {
		panic(err)
	}
	fmt.Print(w.String())
	// Output:
	// name: petstore
	// tags:
	// - pets
	// - store
}
