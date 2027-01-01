// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package docsplit

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	yamlerrors "github.com/go-openapi/go-yaml/errors"
)

func TestReader(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, src string
		want      []string
		lines     []int
	}{
		{name: "empty", src: ""},
		{name: "one document", src: "a: 1\n", want: []string{"a: 1\n"}, lines: []int{1}},
		{name: "no last line break", src: "a\n---\nb", want: []string{"a\n", "---\nb"}, lines: []int{1, 2}},
		{name: "a marker ends the stream", src: "a\n---", want: []string{"a\n", "---"}, lines: []int{1, 2}},
		{name: "empty documents", src: "---\n---\n---\n", want: []string{"---\n", "---\n", "---\n"}, lines: []int{1, 2, 3}},
		{name: "content on the marker line", src: "--- a\n--- b\n", want: []string{"--- a\n", "--- b\n"}, lines: []int{1, 2}},
		{name: "a document end", src: "a\n...\n# c\nb\n", want: []string{"a\n...\n", "# c\nb\n"}, lines: []int{1, 3}},
		{
			name: "directives", src: "%YAML 1.1\n---\na\n...\n%TAG ! x\n# c\n---\nb\n",
			want: []string{"%YAML 1.1\n---\na\n...\n", "%TAG ! x\n# c\n---\nb\n"}, lines: []int{1, 5},
		},
		{name: "not markers", src: "a: 1\n---b\n ---\n....\n", want: []string{"a: 1\n---b\n ---\n....\n"}, lines: []int{1}},
		{name: "carriage returns", src: "a\r---\rb\r...\rc", want: []string{"a\r", "---\rb\r...\r", "c"}, lines: []int{1, 2, 5}},
		{name: "both", src: "a\r\n---\r\nb\r\n", want: []string{"a\r\n", "---\r\nb\r\n"}, lines: []int{1, 2}},
		{name: "a mark before a marker", src: "a\n\ufeff---\nb\n", want: []string{"a\n", "\ufeff---\nb\n"}, lines: []int{1, 2}},
		{
			name: "a mark opens the next document", src: "a\n\n\ufeff# c\n\n---\nb\n",
			want: []string{"a\n\n", "\ufeff# c\n\n---\nb\n"}, lines: []int{1, 3},
		},
		{
			name: "a directive under a bare marker", src: "%YAML 1.1\n--- # c\n%TAG ! x\n---\na\n---\nb\n",
			want: []string{"%YAML 1.1\n--- # c\n%TAG ! x\n", "---\na\n", "---\nb\n"}, lines: []int{1, 4, 6},
		},
		{name: "a percent sign in content", src: "---\na\n%b\n---\nc\n", want: []string{"---\na\n%b\n", "---\nc\n"}, lines: []int{1, 4}},
		{name: "comments only", src: "a\n...\n# c", want: []string{"a\n...\n", "# c"}, lines: []int{1, 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, r := range []io.Reader{
				strings.NewReader(tt.src),
				iotest.OneByteReader(strings.NewReader(tt.src)),
				iotest.DataErrReader(strings.NewReader(tt.src)),
			} {
				texts, lines, err := collect(New(r, 0))
				require.ErrorIs(t, err, io.EOF)
				assert.Equal(t, tt.want, texts)
				assert.Equal(t, tt.lines, lines)
			}
		})
	}
}

func TestReaderReadsNoFurtherThanTheDocument(t *testing.T) {
	t.Parallel()

	failure := errors.New("read too far")
	for _, src := range []string{"a: 1\n...\n", "a: 1\n--- "} {
		doc, err := New(iotest.OneByteReader(io.MultiReader(strings.NewReader(src), iotest.ErrReader(failure))), 0).Next()
		require.NoErrorf(t, err, "%q", src)
		assert.Truef(t, bytes.HasPrefix(doc.Text, []byte("a: 1\n")), "%q", src)
	}
}

func TestReaderReturnsTheReadersError(t *testing.T) {
	t.Parallel()

	failure := errors.New("broken pipe")
	texts, _, err := collect(New(io.MultiReader(strings.NewReader("a\n---\nb\n"), iotest.ErrReader(failure)), 0))
	require.ErrorIs(t, err, failure)
	assert.Equal(t, []string{"a\n"}, texts)
}

func TestReaderBoundsADocument(t *testing.T) {
	t.Parallel()

	const size = 8
	for src, fits := range map[string]bool{
		"1234567\n---\n1\n":          true,
		"12345678\n---\n1\n":         false,
		"12345678":                   true,
		"123456789":                  false,
		"1234567\n\ufeff---\n1\n":    true,
		"1\n" + "# comment\n":        false,
		"--- 56789":                  false,
		"\n\n\n\n\n\n\n\n\n":         false,
		strings.Repeat("\ufeff", 99): false,
	} {
		for _, r := range []io.Reader{strings.NewReader(src), iotest.OneByteReader(strings.NewReader(src))} {
			_, err := New(r, size).Next()
			if fits {
				require.NoErrorf(t, err, "%q", src)
			} else {
				require.ErrorIsf(t, err, yamlerrors.ErrDocumentTooLarge, "%q", src)
			}
		}
	}

	endless := &counter{}
	_, err := New(endless, 1<<20).Next()
	require.ErrorIs(t, err, yamlerrors.ErrDocumentTooLarge)
	assert.Less(t, endless.n, 4<<20)
}

func TestDetachKeepsTheText(t *testing.T) {
	t.Parallel()

	r := New(iotest.OneByteReader(strings.NewReader(strings.Repeat("---\naaaa\n", 1)+strings.Repeat("---\nbbbb\n", 9999))), 0)
	first, err := r.Next()
	require.NoError(t, err)
	r.Detach()
	texts, _, err := collect(r)
	require.ErrorIs(t, err, io.EOF)
	assert.Len(t, texts, 9999)
	assert.Equal(t, "---\naaaa\n", string(first.Text))
}

// FuzzReader checks that the pieces join into the stream, that their lines follow each other, and that the size of
// the reads changes nothing.
func FuzzReader(f *testing.F) {
	for _, src := range []string{"a\n---\nb\n...\n%X\n---\n", "\ufeff\r\n---\r\r\n...\r", "a\n\ufeff#\n--- \n"} {
		f.Add(src)
	}

	f.Fuzz(func(t *testing.T, src string) {
		whole, lines, err := collect(New(strings.NewReader(src), 0))
		require.ErrorIs(t, err, io.EOF)
		require.Equal(t, src, strings.Join(whole, ""))

		line := 1
		for i, text := range whole {
			require.Equal(t, line, lines[i])
			line += strings.Count(text, "\n") + strings.Count(text, "\r") - strings.Count(text, "\r\n")
		}

		byByte, _, err := collect(New(iotest.OneByteReader(strings.NewReader(src)), 0))
		require.ErrorIs(t, err, io.EOF)
		require.Equal(t, whole, byByte)
	})
}

func collect(r *Reader) (texts []string, lines []int, err error) {
	for {
		doc, err := r.Next()
		if err != nil {
			return texts, lines, err
		}
		texts = append(texts, string(doc.Text))
		lines = append(lines, doc.Line)
	}
}

type counter struct{ n int }

func (c *counter) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	c.n += len(p)

	return len(p), nil
}

func TestDocumentEmpty(t *testing.T) {
	t.Parallel()

	for src, empty := range map[string]bool{
		"":                  true,
		"\n \t\n# c":        true,
		"# c\r...\r":        true,
		"\ufeff# c\n...\n":  true,
		"# c\ra: 1":         false,
		"---\n":             false,
		"%YAML 1.2\n...\n":  false,
		"# c\n\ufeffa: 1\n": false,
		"....\n":            false,
	} {
		assert.Equalf(t, empty, Document{Text: []byte(src)}.Empty(), "%q", src)
	}
}

func TestMore(t *testing.T) {
	t.Parallel()

	for src, line := range map[string]int{
		"a\n":                          0,
		"a\n---\n---\n...\n# c\n":      0,
		"a\n--- # c\n":                 0,
		"a\n...\n%YAML 1.2\n":          0,
		"a\n---\n%b\n":                 3,
		"a\n---b\n--- c":               3,
		"a\r\n...\r\n\r\n# c\r\nb\r\n": 5,
		"a\n---\n\ufeffb\n":            3,
		"a\n---\n" + strings.Repeat("# c\n", 9999) + "b": 10002,
	} {
		for _, in := range []io.Reader{strings.NewReader(src), iotest.OneByteReader(strings.NewReader(src))} {
			r := New(in, 0)
			_, err := r.Next()
			require.NoErrorf(t, err, "%q", src)
			got, err := r.More()
			require.NoErrorf(t, err, "%q", src)
			assert.Equalf(t, line, got, "%.80q", src)
		}
	}
}
