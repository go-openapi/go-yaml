// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !yamlprobe

package ast

// scrub does nothing.
// Build with -tags yamlprobe to make a rewind clear the cells it makes available again.
// A read of a node the walk has finished with then gives an empty node, and not the data left in the cell.
func scrub[T any](_ [][]T, _, _, _, _ int) {}
