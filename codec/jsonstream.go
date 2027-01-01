// SPDX-FileCopyrightText: Copyright 2027 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"iter"

	lexer "github.com/go-openapi/core/json/lexers/default-lexer"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec/internal/docsplit"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/parser"
)

// jsonChunk is the size of the JSON text gathered before a write, in bytes.
const jsonChunk = 4 << 10

// maxEmptyReads is the number of reads in a row that may return nothing, as in bufio.
const maxEmptyReads = 100

// writeToJSON implements [WriteToJSON].
func writeToJSON(w io.Writer, r io.Reader, opts ...parser.Option) error {
	docs := docsplit.New(r, 0)
	doc, err := firstDocument(docs, opts)
	if err != nil {
		return err
	}

	tokens := ToJSONTokens(doc.Text, opts...).OneDocument()
	tokens.bounded = true
	tokens.firstLine = doc.Line

	out := make([]byte, 0, jsonChunk)
	comma := false
	for tok := range tokens.Tokens() {
		out, comma = appendJSONToken(out, tok, comma)
		if len(out) < jsonChunk {
			continue
		}
		if _, err := w.Write(out); err != nil {
			return err
		}
		out = out[:0]
	}
	if err := tokens.Err(); err != nil {
		return err
	}
	if _, err := w.Write(out); err != nil {
		return err
	}

	line, err := docs.More()
	if err != nil {
		return err
	}
	if line > 0 {
		return fmt.Errorf("%w: found content at line %d, after the first document", yamlerrors.ErrMultipleDocuments, line)
	}

	return nil
}

// firstDocument returns the first document of the stream. A stream that holds none gives an empty one, which converts
// to null.
//
// It converts the comments above a "..." on their own, for the errors they may hold, such as a byte that is not UTF-8.
func firstDocument(docs *docsplit.Reader, opts []parser.Option) (docsplit.Document, error) {
	for {
		doc, err := docs.Next()
		if errors.Is(err, io.EOF) {
			return docsplit.Document{Line: 1}, nil
		}
		if err != nil || !doc.Empty() {
			return doc, err
		}

		comments := ToJSONTokens(doc.Text, opts...)
		comments.firstLine = doc.Line
		for range comments.Tokens() {
		}
		if err := comments.Err(); err != nil {
			return doc, err
		}
	}
}

// writeFromJSON implements [WriteFromJSON].
func writeFromJSON(w io.Writer, r io.Reader, opts ...ast.RenderOption) error {
	src := &sourceReader{r: r}
	l, release := lexer.BorrowLexerWithReader(src)
	defer release()

	err := writeFromJSONTokens(w, coreJSONTokens(l, nil), jsonLexerErr(l), opts...)
	if src.err != nil {
		// The lexer stops where the reader fails, and may report the text before it as cut short.
		return src.err
	}

	return notOneJSONValue(err)
}

// writeFromJSONTokens implements [WriteFromJSONTokens]. sourceErr, when set, returns the error that stopped the source.
func writeFromJSONTokens(
	w io.Writer, tokens iter.Seq[JSONToken], sourceErr func() error, opts ...ast.RenderOption,
) error {
	out := bufio.NewWriter(w)
	if err := writeJSONTokens(out, tokens, sourceErr, true, opts...); err != nil {
		return err
	}

	return out.Flush()
}

// sourceReader keeps the error that stopped r, so that it is not mistaken for a fault of the document.
//
// It counts the empty reads itself, because the lexer reports [io.ErrNoProgress] as an error in the JSON text.
type sourceReader struct {
	r io.Reader
	// err holds the error that ended r, unless it is io.EOF.
	err error
}

func (s *sourceReader) Read(p []byte) (int, error) {
	for range maxEmptyReads {
		n, err := s.r.Read(p)
		if err != nil && !errors.Is(err, io.EOF) {
			s.err = err
		}
		if n > 0 || err != nil || len(p) == 0 {
			return n, err
		}
	}
	s.err = io.ErrNoProgress

	return 0, s.err
}
