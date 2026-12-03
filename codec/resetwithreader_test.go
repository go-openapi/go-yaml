// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
)

// decodeAll reads every document of d into an any, up to io.EOF.
func decodeAll(t *testing.T, d *codec.Decoder) []any {
	t.Helper()

	var docs []any
	for {
		var v any
		err := d.Decode(&v)
		if errors.Is(err, io.EOF) {
			return docs
		}
		require.NoError(t, err)
		docs = append(docs, v)
	}
}

// TestResetWithReaderReadsTheNextStream holds a reset decoder to what a new one decodes from the same stream.
func TestResetWithReaderReadsTheNextStream(t *testing.T) {
	d := codec.NewDecoder(strings.NewReader("a: first\n---\nb: [1, 2]\n"))
	first := decodeAll(t, d)
	require.Equal(t, []any{map[string]any{"a": "first"}, map[string]any{"b": []any{uint64(1), uint64(2)}}}, first)

	for i := range 20 {
		src := fmt.Sprintf("k: v%d\n---\n- %d\n", i, i)
		d.ResetWithReader(strings.NewReader(src))
		assert.Equal(t, decodeAll(t, codec.NewDecoder(strings.NewReader(src))), decodeAll(t, d), "%q", src)
	}

	t.Run("and the values decoded before stay as they were", func(t *testing.T) {
		assert.Equal(t, []any{map[string]any{"a": "first"}, map[string]any{"b": []any{uint64(1), uint64(2)}}}, first)
	})

	t.Run("from the middle of a stream", func(t *testing.T) {
		d := codec.NewDecoder(strings.NewReader("a: 1\n---\nb: 2\n---\nc: 3\n"))
		var v any
		require.NoError(t, d.Decode(&v))
		d.ResetWithReader(strings.NewReader("z: 26\n"))
		assert.Equal(t, []any{map[string]any{"z": uint64(26)}}, decodeAll(t, d))
	})

	t.Run("into a struct, which a stream may read through the tree", func(t *testing.T) {
		type doc struct {
			K string `yaml:"k"`
		}
		d := codec.NewDecoder(strings.NewReader("k: one\n"))
		var v doc
		require.NoError(t, d.Decode(&v))
		d.ResetWithReader(strings.NewReader("k: two\n"))
		require.NoError(t, d.Decode(&v))
		assert.Equal(t, doc{K: "two"}, v)
		assert.ErrorIs(t, d.Decode(&v), io.EOF)
	})
}

// TestResetWithReaderReplacesTheOptions holds a reset decoder to the options of the reset alone.
func TestResetWithReaderReplacesTheOptions(t *testing.T) {
	type doc struct {
		A int `yaml:"a"`
	}
	const src = "a: 1\nb: 2\n"

	d := codec.NewDecoder(strings.NewReader(src), codec.DisallowUnknownField())
	var v doc
	require.Error(t, d.Decode(&v), "unknown field b")

	d.ResetWithReader(strings.NewReader(src))
	require.NoError(t, d.Decode(&v))
	assert.Equal(t, doc{A: 1}, v)

	d.ResetWithReader(strings.NewReader(src), codec.DisallowUnknownField())
	require.Error(t, d.Decode(&v))
}

// TestResetWithReaderLeavesAnEarlierErrorAlone holds an error a Decode returned to its token after the decoder
// reads other streams. The error points into the walk parser's memory, so the reset drops that parser.
func TestResetWithReaderLeavesAnEarlierErrorAlone(t *testing.T) {
	d := codec.NewDecoder(strings.NewReader("a: [1, 2]\nb: !!int notanint\n"))
	var v any
	err := d.Decode(&v)
	require.Error(t, err)
	var yerr *yamlerrors.Error
	require.True(t, errors.As(err, &yerr), "%T", err)
	message, value := err.Error(), yerr.GetToken().Value

	for i := range 20 {
		d.ResetWithReader(strings.NewReader(fmt.Sprintf("other%d: [z%d, w]\nmore: q%d\n", i, i, i)))
		decodeAll(t, d)
	}
	assert.Equal(t, message, err.Error())
	assert.Equal(t, value, yerr.GetToken().Value)
}

// TestResetWithReaderAfterAPanic reads a stream after an Unmarshaler panicked in the middle of the last one.
func TestResetWithReaderAfterAPanic(t *testing.T) {
	d := codec.NewDecoder(strings.NewReader("p: x\n---\np: y\n"))
	func() {
		defer func() { _ = recover() }()

		var v struct {
			P panicky `yaml:"p"`
		}
		_ = d.Decode(&v)
	}()

	d.ResetWithReader(strings.NewReader("a: [1, 2]\n"))
	assert.Equal(t, []any{map[string]any{"a": []any{uint64(1), uint64(2)}}}, decodeAll(t, d))
}

// BenchmarkResetWithReader decodes a stream of two small documents with a new decoder for each stream, and with one
// decoder reset for each.
func BenchmarkResetWithReader(b *testing.B) {
	const src = "a: 1\nb: [x, y]\n---\nc: 2\n"
	read := func(b *testing.B, d *codec.Decoder) {
		for {
			var v any
			if err := d.Decode(&v); err != nil {
				if errors.Is(err, io.EOF) {
					return
				}
				b.Fatal(err)
			}
		}
	}

	b.Run("NewDecoder", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			read(b, codec.NewDecoder(strings.NewReader(src)))
		}
	})

	b.Run("ResetWithReader", func(b *testing.B) {
		b.ReportAllocs()
		d := codec.NewDecoder(strings.NewReader(src))
		for b.Loop() {
			d.ResetWithReader(strings.NewReader(src))
			read(b, d)
		}
	})
}
