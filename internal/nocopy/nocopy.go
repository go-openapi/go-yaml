// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package nocopy converts a byte slice to a string that shares its memory.
//
// A parse converts the document to a string,
// because the scanner reads a string and every token's Value is a slice of it.
// string(src) would allocate and copy the whole document: 3.7 MB for each parse of golang_source.
// That copy would live as long as the tree, which points into it.
package nocopy

import "unsafe"

// String returns b as a string that shares its memory, without a copy.
//
// Writing to b afterwards changes the string, which readers of a Go string assume cannot happen.
// Pass a slice you own, and do not write to it while the string is in use.
func String(b []byte) string {
	if len(b) == 0 {
		return ""
	}

	return unsafe.String(unsafe.SliceData(b), len(b))
}
