// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package probe counts internal events of the library, for tests that cannot check them from its output.
//
// [Check] records whether an invariant holds, such as two fields that should always hold the same number.
// [Count] records how much work a parse did, for a test that asserts linear behavior.
// A count does not vary with the machine, unlike a duration:
// the timing tests it replaces failed about one run in three with nothing wrong.
//
// Only a build with the yamlprobe tag counts anything.
// Without it [Enabled] is a constant false, so this code
//
//	if probe.Enabled {
//		probe.Check("cursor.offset", s.offset == ctx.idx, func() string { ... })
//	}
//
// compiles to nothing: the compiler removes the block, and a normal build pays for neither the call nor its arguments.
//
//	go test -tags yamlprobe ./...
package probe

// Invariant holds the results of [Check] for one name:
// the number of tests, the number of failures, and a description of the first few failures.
type Invariant struct {
	Tested  int64
	Failed  int64
	Samples []string
}
