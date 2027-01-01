// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

import (
	"fmt"

	"github.com/go-openapi/go-yaml/token"
)

// FloatNames maps each float64 key of one mapping to the YAML name of the key.
//
// YAML names a float key by its digits, and a float64 holds about 17 of them.
// So "1.0" and "1.00000000000000000001" are two keys to the parse, which records no repeat, and one key of a Go map.
// So are "1e2000" and ".inf".
//
// A reader that keys an any by value calls [FloatNames.Collision] before it writes an entry,
// so that the second value does not replace the first without an error.
// It also calls it for an entry a "<<" brings in:
// a merged key that rounds to the float64 of a key with another name is not the same key.
type FloatNames map[float64]string

// Collision records name for key when key is a float64.
// It returns the name of an earlier key of the mapping that decoded to the same float64 under another name,
// and whether there is one.
//
// Two keys of one name do not collide.
// The parse records the repeat of an own key, and the reader rejects it from the AST.
// An own key overrides a merged key of the same name.
func (n *FloatNames) Collision(key any, name string) (string, bool) {
	f, isFloat := key.(float64)
	if !isFloat {
		return "", false
	}
	if *n == nil {
		*n = make(FloatNames)
	}
	held, found := (*n)[f]
	if !found {
		(*n)[f] = name

		return "", false
	}

	return held, held != name
}

// NameOf returns the name recorded for f, or the canonical name of f when none is recorded.
func (n FloatNames) NameOf(f float64) string {
	if name, found := n[f]; found {
		return name
	}

	return token.KeyNameOfFloat(f, 64)
}

// HoldsMoreDigits reports whether a recorded name has digits that its float64 does not keep.
// Keep the names of such a mapping for a later "<<".
// For any other mapping, NameOf gives the same name from the float64.
func (n FloatNames) HoldsMoreDigits() bool {
	for f, name := range n {
		if name != token.KeyNameOfFloat(f, 64) {
			return true
		}
	}

	return false
}

// FloatCollision returns the message for two keys that decode to one float64. It names them in sorted order, so
// that the walk, which may meet the merged key first, and the tree, which meets the own key first, agree.
func FloatCollision(one, other string) string {
	if other < one {
		one, other = other, one
	}

	return fmt.Sprintf("keys %q and %q decode to one float64", one, other)
}
