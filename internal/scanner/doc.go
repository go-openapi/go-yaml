// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package scanner turns the bytes of a YAML stream into tokens.
//
// [Scanner] is the library's only byte-level reader.
// The parser calls it, and every other package works on tokens or on the tree built from them.
//
// [Scanner.Init] sets the source,
// [Scanner.NextToken] returns one [github.com/go-openapi/go-yaml/token.Token] at a time,
// and [Scanner.Tokens] does the same as an iterator.
// A scanner reads the source once, from its first byte.
//
// [Scanner.Init] does not copy the source, and tokens hold slices of it.
// Do not write to the source while its tokens are in use.
//
// An error ends the scan.
// The scanner returns the tokens read before the error,
// then the token that carries it, and [Scanner.Err] returns the error.
package scanner
