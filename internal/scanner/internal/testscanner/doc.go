// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package testscanner provides testing utilities to the scanner package.
//
// [RunCases] compares a scan with a table of expected tokens.
// [WorkloadDocs] returns the documents that the benchmarks and the property tests read.
//
// This package does not import the scanner, so that both test packages can use it.
// plain_test.go and printable_test.go are package scanner files,
// and a scanner import here would close a cycle for them.
// [RunCases] takes the scan as a parameter for the same reason.
//
// The scanner's defect ledgers are in github.com/go-openapi/go-yaml/internal/ledgers/scanner,
// which cannot import this package.
package testscanner
