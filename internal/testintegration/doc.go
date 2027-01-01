// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package testintegration holds the tests that need third-party libraries.
//
// It is a separate module, so these dependencies never reach the library's go.mod.
// go-yaml has no runtime dependencies, and go-openapi/core depends on it, so a dependency added there propagates.
//
// With the recommended workspace (recommended.go.work.txt), `go test work ./...` runs these tests with the others.
package testintegration
