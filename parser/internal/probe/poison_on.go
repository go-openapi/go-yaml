// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build yamlprobe

package probe

// ReuseReleased is false in a yamlprobe build: a released chunk is set aside and not filled again.
//
// A cell read after its release still carries its stamp, so the probe reports every such read,
// and not only those that happen before the chunk is reused.
const ReuseReleased = false
