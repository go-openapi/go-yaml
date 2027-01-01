// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !yamlprobe

package probe

// Enabled reports whether this build counts anything.
// It is a constant, so the compiler removes a block guarded by it when it is false.
const Enabled = false

// Count adds n to the counter named name.
func Count(_ string, _ int64) {}

// Check records one test of the invariant named name, and whether it held.
// It calls detail only for the first few failures, so a test that passes does not pay for the description.
func Check(_ string, _ bool, _ func() string) {}

// Max records the largest value seen for name.
func Max(_ string, _ int64) {}

// Counts returns the values that [Count] and [Max] recorded, by name.
func Counts() map[string]int64 { return nil }

// Checks returns the results that [Check] recorded, by name.
func Checks() map[string]Invariant { return nil }

// Reset clears everything recorded so far.
func Reset() {}
