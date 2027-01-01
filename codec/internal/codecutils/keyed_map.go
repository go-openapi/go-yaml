// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

// KeyedMap builds a mapping for an `any` destination.
//
// It holds a map[string]any while every key is a string, as in nearly every mapping.
// The first key that resolves to anything else widens it to a map[any]any:
// an integer, a float, a null, a Base64, a time.Time.
// Each key keeps its resolved value, and not its text, so "1: a" and "\"1\": b" stay two entries.
//
// The codec's buildFrame does the same on the walk.
// The two must agree, so that a document decodes to the same value on either path.
type KeyedMap struct {
	byName map[string]any
	byKey  map[any]any
	// Floats records the name of each own key that decoded to a float64, and FloatErr the first collision.
	// See [FloatNames].
	Floats   FloatNames
	FloatErr error
}

// NewKeyedMap returns an empty KeyedMap with room for size string keys.
func NewKeyedMap(size int) *KeyedMap {
	return &KeyedMap{byName: make(map[string]any, size)}
}

// Holds reports whether the mapping already has an entry for key.
//
// The decoder writes a mapping's own entries before the merged ones, and skips a merged key that Holds reports.
// A timestamp key matches its instant in any zone, and a wide number matches its value.
// A Go map lookup finds neither, so Holds also calls SameKeyIn.
func (k *KeyedMap) Holds(key any) bool {
	if k.byKey != nil {
		if _, stands := k.byKey[key]; stands {
			return true
		}
		_, stands := SameKeyIn(k.byKey, key)

		return stands
	}
	name, isString := key.(string)
	if !isString {
		return false
	}
	_, stands := k.byName[name]

	return stands
}

// Put writes value under key.
// It widens the mapping when the key is not a string.
func (k *KeyedMap) Put(key any, value any) {
	if name, isString := key.(string); isString && k.byKey == nil {
		k.byName[name] = value

		return
	}
	if k.byKey == nil {
		k.widen()
	}
	k.byKey[key] = value
}

// Value returns the mapping: a map[string]any, or a map[any]any once a key that is not a string widened it.
func (k *KeyedMap) Value() any {
	if k.byKey != nil {
		return k.byKey
	}

	return k.byName
}

// widen copies the mapping to a map[any]any.
// The keys already written are strings, and keep their value.
func (k *KeyedMap) widen() {
	k.byKey = make(map[any]any, len(k.byName)+1)
	for name, value := range k.byName {
		k.byKey[name] = value
	}
	k.byName = nil
}
