// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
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
	"github.com/go-openapi/go-yaml/internal/yamltestsuite"
)

// TestAReaderDecodesAsABufferDoes joins the documents of the test suite in pairs, and decodes each stream twice: from
// a bytes.Buffer, which the decoder parses whole, and from a reader, which it cuts into documents. Both give the same
// values, the same errors on the same lines, and the same end.
//
// The values are compared once the stream is read, so a value that kept the decoder's buffer would show.
func TestAReaderDecodesAsABufferDoes(t *testing.T) {
	t.Parallel()

	suites, err := yamltestsuite.TestSuites()
	require.NoError(t, err)

	var srcs []string
	for i, s := range suites {
		if s.Error {
			continue
		}
		other := suites[(i*7+3)%len(suites)]
		if other.Error {
			other = s
		}
		first, second := string(s.InYAML), string(other.InYAML)
		srcs = append(srcs, first)
		if !strings.HasSuffix(first, "\n") {
			first += "\n"
		}
		srcs = append(srcs, first+"...\n"+second)
	}

	for name, target := range map[string]func() any{
		"any":  func() any { return new(any) },
		"map":  func() any { return new(map[string]any) },
		"raw":  func() any { return new(codec.RawMessage) },
		"node": func() any { return new(nodeText) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, src := range srcs {
				want, wantErrs := drain(bytes.NewBufferString(src), target)
				got, gotErrs := drain(iotest.HalfReader(strings.NewReader(src)), target)
				for _, v := range slices.Concat(want, got) {
					if n, ok := v.(*nodeText); ok && n.node != nil {
						// The offsets differ, so compare the text the node still holds.
						require.Equal(t, n.text, n.node.String())
						n.node = nil
					}
				}
				require.Equalf(t, wantErrs, gotErrs, "%q", src)
				require.Equalf(t, want, got, "%q", src)
			}
		})
	}
}

// nodeText keeps the node it is given, its text and its line.
type nodeText struct {
	node ast.Node
	text string
	line int32
}

func (n *nodeText) UnmarshalYAML(node ast.Node) error {
	n.node, n.text, n.line = node, node.String(), node.GetToken().Position.Line

	return nil
}

// drain returns every value of the stream, and the first line of every error.
func drain(r io.Reader, target func() any, opts ...codec.DecodeOption) (values []any, errs []string) {
	const enough = 100
	dec := codec.NewDecoder(r, opts...)
	for range enough {
		v := target()
		err := dec.Decode(v)
		line, _, _ := strings.Cut(fmt.Sprint(err), "\n")
		values, errs = append(values, v), append(errs, line)
		if errors.Is(err, io.EOF) {
			break
		}
	}

	return values, errs
}

func TestDecodeReturnsADocumentBeforeTheStreamEnds(t *testing.T) {
	t.Parallel()

	r, w := io.Pipe()
	defer r.Close()
	dec := codec.NewDecoder(r)

	for i := range 3 {
		sent := make(chan error, 1)
		go func() {
			_, err := fmt.Fprintf(w, "n: %d\n...\n", i)
			sent <- err
		}()

		var got map[string]int
		require.NoError(t, dec.Decode(&got))
		assert.Equal(t, map[string]int{"n": i}, got)
		require.NoError(t, <-sent)
	}
}

func TestDecodeReturnsTheErrorOfTheReader(t *testing.T) {
	t.Parallel()

	failure := errors.New("connection reset")
	dec := codec.NewDecoder(io.MultiReader(strings.NewReader("a: 1\n---\nb: 2\n"), iotest.ErrReader(failure)))

	var got map[string]int
	require.NoError(t, dec.Decode(&got))
	assert.Equal(t, map[string]int{"a": 1}, got)
	for range 2 {
		require.ErrorIs(t, dec.Decode(&got), failure)
	}
}

// TestLinesCountFromTheStartOfTheStream reads errors of every stage in the third document: the scanner's checks of the
// text, the parser, and both decode paths.
func TestLinesCountFromTheStartOfTheStream(t *testing.T) {
	t.Parallel()

	const before = "a: 1\n---\n# c\nb: 2\n...\n"
	for src, want := range map[string]string{
		"n: 1\nm: \x01\n":     "[7:4] ",
		"n: 1\nm: \x7f\n":     "[7:4] ",
		"n: 1\nm: [1\n":       "[7:4] ",
		"n: 1\nm: x\n":        "[7:4] ",
		"n: 1\nn: 2\n":        "[7:1] ",
		"n: 1\nm: *nowhere\n": "[7:5] ",
	} {
		for path := range walkAndTreePaths() {
			dec := codec.NewDecoder(strings.NewReader(before+src), path.opts...)
			var got map[string]int
			require.NoError(t, dec.Decode(&got))
			require.NoError(t, dec.Decode(&got))

			err := dec.Decode(&got)
			require.Errorf(t, err, "%q", src)
			assert.Truef(t, strings.HasPrefix(err.Error(), want), "%s, %q: %v", path.name, src, err)
			assert.Containsf(t, err.Error(), ">  7 | "+src[5:6], "%s, %q", path.name, src)
		}
	}
}

func TestMaxDocumentSize(t *testing.T) {
	t.Parallel()

	const size = 64
	long := "k: " + strings.Repeat("x", size) + "\n"
	for _, r := range []io.Reader{
		strings.NewReader("a: 1\n---\n" + long + "---\nb: 2\n"),
		bytes.NewBufferString("a: 1\n---\n" + long + "---\nb: 2\n"),
	} {
		dec := codec.NewDecoder(r, codec.MaxDocumentSize(size))
		var got map[string]any
		require.NoError(t, dec.Decode(&got))

		err := dec.Decode(&got)
		require.ErrorIs(t, err, yamlerrors.ErrDocumentTooLarge)
		assert.Contains(t, err.Error(), "line 2 ")
		require.ErrorIs(t, dec.Decode(&got), yamlerrors.ErrDocumentTooLarge, "the stream stops there")
	}

	many := strings.Repeat("---\na: 1\n", size)
	values, errs := drain(strings.NewReader(many), func() any { return new(any) }, codec.MaxDocumentSize(size))
	assert.Len(t, values, size+1, "the size bounds a document and not the stream")
	assert.Equal(t, "EOF", errs[size])
}

// TestTheBudgetGrowsWithTheStream checks that aliases are counted over the stream, against the bytes read so far.
func TestTheBudgetGrowsWithTheStream(t *testing.T) {
	t.Parallel()

	doc := "a: &a [" + strings.Repeat("1,", 50) + "]\nb: [" + strings.Repeat("*a,", 300) + "]\n"
	builds := 51 * 300
	allowed := func(n int) int { return 1024 + 32*n*len("---\n"+doc) }
	require.Less(t, builds, allowed(1))

	// Each document uses less than its own bytes allow, so any number of them decode.
	for path := range walkAndTreePaths() {
		_, errs := drain(strings.NewReader(strings.Repeat("---\n"+doc, 30)), func() any { return new(any) }, path.opts...)
		assert.Equalf(t, append(slices.Repeat([]string{"<nil>"}, 30), "EOF"), errs, path.name)
	}

	// 40 times the bytes of padding pay for a document that is too dense alone, once they are read, and not before.
	dense := "a: &a [" + strings.Repeat("1,", 400) + "]\nb: [" + strings.Repeat("*a,", 400) + "]\n"
	padding := "p: " + strings.Repeat("x", 40*len(dense)) + "\n"
	for path := range walkAndTreePaths() {
		target := func() any { return new(any) }
		_, after := drain(strings.NewReader(padding+"---\n"+dense), target, path.opts...)
		assert.Equalf(t, []string{"<nil>", "<nil>", "EOF"}, after, path.name)

		dec := codec.NewDecoder(strings.NewReader(dense+"---\n"+padding), path.opts...)
		require.ErrorIsf(t, dec.Decode(new(any)), yamlerrors.ErrExcessiveAliasing, path.name)
		require.NoErrorf(t, dec.Decode(new(any)), path.name)
	}
}

func TestCommentToMapKeepsTheCommentsOfEveryDocument(t *testing.T) {
	t.Parallel()

	const src = "a: 1 # one\n---\nb: 2 # two\n"
	for _, r := range []io.Reader{bytes.NewBufferString(src), strings.NewReader(src)} {
		cm := codec.CommentMap{"$.old": nil}
		dec := codec.NewDecoder(r, codec.CommentToMap(cm))
		require.NoError(t, dec.Decode(new(any)))
		assert.Len(t, cm, 1)
		assert.Contains(t, cm, "$.a")
		require.NoError(t, dec.Decode(new(any)))
		assert.Len(t, cm, 2)
		assert.Contains(t, cm, "$.b")
	}
}

func TestResetWithReaderAfterPartOfAStream(t *testing.T) {
	t.Parallel()

	dec := codec.NewDecoder(strings.NewReader("a: first\n---\nb: ["))
	var first any
	require.NoError(t, dec.Decode(&first))

	for range 3 {
		dec.ResetWithReader(strings.NewReader("x: 1\n---\n- [\n"))
		var got any
		require.NoError(t, dec.Decode(&got))
		assert.Equal(t, map[string]any{"x": uint64(1)}, got)
		require.ErrorIs(t, dec.Decode(&got), yamlerrors.ErrSyntax)
	}
	assert.Equal(t, map[string]any{"a": "first"}, first)
}

// TestAStreamOfAnyLengthDecodes reads a stream that no buffer holds.
func TestAStreamOfAnyLengthDecodes(t *testing.T) {
	t.Parallel()

	const documents = 20_000
	doc := []byte("---\nname: some name\nlist: [1, 2, 3]\n")
	dec := codec.NewDecoder(&repeated{text: doc, times: documents})
	var n int
	for ; ; n++ {
		var got struct{ List []int }
		err := dec.Decode(&got)
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		require.Equal(t, []int{1, 2, 3}, got.List)
	}
	assert.Equal(t, documents, n)
}

type repeated struct {
	text  []byte
	times int
	at    int
}

func (r *repeated) Read(p []byte) (int, error) {
	if r.times == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.text[r.at:])
	if r.at += n; r.at == len(r.text) {
		r.at, r.times = 0, r.times-1
	}

	return n, nil
}

// TestKeptDocumentsKeepTheirStrings decodes into any and reads every document again at the end of the stream, because
// the documents copy their strings into chunks they share.
func TestKeptDocumentsKeepTheirStrings(t *testing.T) {
	const docs = 3000
	var src strings.Builder
	for i := range docs {
		fmt.Fprintf(&src, "---\nname: document %d\nlist: [a%d, b%d]\n", i, i, i)
	}

	for name, reader := range map[string]io.Reader{
		"reader": strings.NewReader(src.String()), "buffer": bytes.NewBufferString(src.String()),
	} {
		t.Run(name, func(t *testing.T) {
			dec := codec.NewDecoder(reader)
			got := make([]any, docs)
			for i := range got {
				require.NoError(t, dec.Decode(&got[i]))
			}
			for i, v := range got {
				require.Equal(t, map[string]any{
					"name": fmt.Sprintf("document %d", i),
					"list": []any{fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i)},
				}, v)
			}
		})
	}
}
