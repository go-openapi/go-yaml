// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

// FloatNames records, for each float64 the own keys of one mapping decode to, the name of the key.
//
// YAML names a float key by its digits, and a float64 holds about 17 of them. So "1.0" and
// "1.00000000000000000001" are two keys to the parse, which records no repeat, and one key of a Go map.
// So are "1e2000" and ".inf". A reader that keys an any by value asks [FloatNames.Collides] before it writes an
// entry, so the second value does not replace the first without an error.
type FloatNames map[float64]string

// Collides records name for key when key is a float64, and reports whether an earlier key of the mapping decoded
// to the same float64 under another name. A key repeated under one name does not collide: the parse records that
// repeat, and the reader refuses it from the AST.
func (n *FloatNames) Collides(key any, name string) bool {
	f, isFloat := key.(float64)
	if !isFloat {
		return false
	}
	if *n == nil {
		*n = make(FloatNames)
	}
	held, found := (*n)[f]
	if !found {
		(*n)[f] = name

		return false
	}

	return held != name
}
