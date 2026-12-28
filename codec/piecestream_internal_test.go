// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

// onWalk reports whether the last document was read by the walk, and not into a tree.
func (d *Decoder) onWalk() bool {
	if d.pieces != nil {
		return d.parsedFile == nil
	}

	return d.stream != nil
}
