// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package conformance measures [github.com/go-openapi/go-yaml/ast.Renderer] against the YAML Test Suite.
//
// Its tests render every case the parser accepts.
// They check that the output reads back, that rendering it again does not change it,
// and that it keeps the indentation, blank lines and comments of the source.
//
// internal/ledgers/conformance holds the harnesses that score the parser, the decoder,
// ToJSON, ToJSONTokens and rendering through String against the same suite.
package conformance
