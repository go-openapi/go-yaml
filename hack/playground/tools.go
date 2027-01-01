//go:build tools

// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package tools pins qexp, which writes the ixgo symbol tables under exports/.
package tools

import (
	_ "github.com/go-openapi/go-yaml/codec"
	_ "github.com/goplus/ixgo/cmd/qexp"
)

// qexp skips generic functions,
// so a snippet cannot call codec.CustomUnmarshaler, CustomMarshaler, RegisterCustomMarshaler,
// RegisterCustomUnmarshaler, token.MeasureOrigin or token.TrailingBreaksIn.
// Its -src mode would export them, but fails on two ixgo bugs.
//
// qexp writes its files executable; the find resets them to 644.
//
//go:generate go run github.com/goplus/ixgo/cmd/qexp -outdir exports github.com/go-openapi/go-yaml github.com/go-openapi/go-yaml/ast github.com/go-openapi/go-yaml/codec github.com/go-openapi/go-yaml/errors github.com/go-openapi/go-yaml/expressions github.com/go-openapi/go-yaml/parser github.com/go-openapi/go-yaml/token github.com/go-openapi/go-yaml/transform github.com/go-openapi/go-yaml/transform/colorize
//go:generate find exports -name *.go -exec chmod 644 {} +
