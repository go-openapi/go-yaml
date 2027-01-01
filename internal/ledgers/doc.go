// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package ledgers checks measured defects against the recorded ones, in both directions.
//
// A ledger records the known defects of a package, keyed by the case or the invariant that shows them.
// [Compare] checks a fresh measurement against a ledger.
// It fails on a defect that is not recorded,
// and on a recorded defect that no longer shows, so a fix must delete its entry.
// [CompareNames] compares the names only, for a ledger whose entries record why a case diverges.
//
// The package has one subdirectory for each package it measures (scanner, parser),
// and one for the YAML Test Suite harnesses (conformance).
// Each holds only test files, and nothing in the library imports them.
//
// The README lists every ledger, what it measures, and how to re-baseline it.
package ledgers
