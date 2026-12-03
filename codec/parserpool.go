// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"sync"

	"github.com/go-openapi/go-yaml/parser"
)

// maxPooledSource caps the source a pooled parser may have read, in bytes.
//
// A parser keeps the token and node arenas of its widest parse, and their size follows the source. Its tokens also
// keep the source alive until the next parse. A parser that read more is dropped, so one large document does not
// stay in the pool until two collections clear it.
const maxPooledSource = 64 << 10

// parsers holds the parsers of the calls that hand the caller nothing of the parser's memory: Unmarshal on the
// walk, ToJSON and ToJSONTokens. A parser.New costs more than the parse of a document of a few lines.
var parsers sync.Pool

// takeParser returns a parser from the pool, reset with opts, or a new one.
func takeParser(opts ...parser.Option) *parser.Parser {
	if p, ok := parsers.Get().(*parser.Parser); ok {
		p.ResetWithOptions(opts...)

		return p
	}

	return parser.New(opts...)
}

// putParser returns p to the pool once the call that took it has ended.
//
// Call it only when the call returns no error. An error keeps the token it points at, and the token lives in p's
// arena, which the next parse overwrites. A panic skips the call, so a parser left in an unknown state is dropped.
func putParser(p *parser.Parser, src []byte) {
	if len(src) > maxPooledSource {
		return
	}

	parsers.Put(p)
}
