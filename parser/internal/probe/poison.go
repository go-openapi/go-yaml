// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !yamlprobe

package probe

// ReuseReleased is true in a normal build: a chunk released by the grouper is filled again.
//
// A yamlprobe build sets released chunks aside instead.
// A cell read after its release then still holds its stamp, and the probe reports the read.
// Without the probe, such a read silently misparses the document.
const ReuseReleased = true
