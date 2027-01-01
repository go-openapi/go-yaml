// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package transform rewrites a YAML document a piece at a time: [Walk] reads the document and calls a
// [Transformer], which writes each piece unchanged or rewritten.
//
// A document reaches a Transformer as a run of [Piece] values, in the order the document wrote them. The pieces
// tile the source: [Copy] on every one of them writes the file back byte for byte, comments, blank lines and
// spelling included. A transform writes some of them differently; see the example of [Walk], which upper-cases
// every mapping key.
//
// # The pieces come from the tokens
//
// The scanner's tokens cover the whole document, and the parser's nodes do not.
// In a real file, a fifth to nearly half of the bytes are outside every node:
// the comments, the "-" and ":" indicators, the indentation,
// the "---", the words of a directive and the body of a block scalar.
// So each piece is a token.
// [Piece.Token] is set on every piece but the text after the last token of a document,
// and [Piece.Node] only where the parse opened a node on the token.
//
// [Piece.Role] classifies every piece, from its node where there is one and from its token otherwise,
// so a transform can switch on it without reading either.
//
// # Known limitations
//
// [Walk] holds one token at a time and passes nothing else, so a transform keeps the state it needs.
// It cannot look ahead, read a parent, or reach the node an alias names.
// To do that, write the document to a buffer and parse it with [github.com/go-openapi/go-yaml/parser].
//
// [github.com/go-openapi/go-yaml/transform/colorize] draws a document in color through the renderer of package
// [github.com/go-openapi/go-yaml/ast], not through this package.
//
// A transform that copies every piece copies the document. TestIdentityRebuildsTheCorpus checks it over every
// corpus document the parse accepts.
package transform
