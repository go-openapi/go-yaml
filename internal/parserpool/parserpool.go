// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package parserpool keeps parsers for reuse by functions that need one for a single call.
//
// parser.New costs more than the parse of a document of a few lines:
// on "a: 1\nb: [x, y]\n" it takes most of a call's time and of its bytes.
// A parser reset with [parser.Parser.ResetWithOptions] keeps its arenas instead.
//
// Return a parser to the pool only if the results of the call hold no pointer into the parser's memory:
// the token arena, the node arena and the path slabs.
// A parse error holds a token from the arena, so a call that returns an error must not return its parser.
package parserpool

import (
	"sync"

	"github.com/go-openapi/go-yaml/parser"
)

// MaxSource is the length in bytes of the longest source a pooled parser may have read.
//
// A parser keeps the token and node arenas of its widest parse, and their size grows with the source.
// Its tokens also keep the source alive until the next parse.
// [Put] drops a parser that read a longer source,
// so that one large document does not stay in the pool until two collections clear it.
const MaxSource = 64 << 10

var parsers sync.Pool

// Take returns a parser from the pool, reset with opts, or a new one.
func Take(opts ...parser.Option) *parser.Parser {
	if p, ok := parsers.Get().(*parser.Parser); ok {
		p.ResetWithOptions(opts...)

		return p
	}

	return parser.New(opts...)
}

// Keeps reports whether [Put] returns a parser that read src to the pool.
// A caller that returns a pointer into the parser's memory needs to copy it only in that case:
// the memory of a dropped parser stays valid for as long as something points to it.
func Keeps(src []byte) bool {
	return len(src) <= MaxSource
}

// Put returns p to the pool once the call that took it has ended. src is the source p read.
//
// Call it only when the call returns no error.
// A panic skips it, so a parser left in an unknown state is dropped.
// Put resets p first, because an option such as [parser.WithTokens] holds a function of the caller,
// which the pool would otherwise keep alive.
func Put(p *parser.Parser, src []byte) {
	if !Keeps(src) {
		return
	}
	p.Reset()
	parsers.Put(p)
}
