// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlcorpus_test

import (
	"math/big"
	"reflect"
	"slices"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/conformance-suites/yaml/yamlgen"
	yaml "github.com/go-openapi/go-yaml"
)

// TestTheEnumeratedShapesReadIntoAGoType runs every enumerated document through
// the reflection path as well as through the `any` path.
//
// The generator cannot write these documents.
// A merge key is the tricky one: `use: {<<: *base, b: 3}` overrides a key, and `<<: [*one, *two]` merges a sequence.
// A defect there can show in a struct alone, where the read into an `any` and go.yaml.in/yaml/v3 are both correct.
// No corpus of verdicts would find it.
//
// The `any` read is the yardstick: a document it refuses says nothing here, and
// yamlcorpus.GoYAML is what holds that half. The destination is built from what
// it read, so the type fits by construction and a disagreement is the
// destination's.
func TestTheEnumeratedShapesReadIntoAGoType(t *testing.T) {
	var structs, compared int

	for _, group := range shapeFamilies() {
		for _, s := range group {
			var loose any
			if yaml.Unmarshal(s.Src, &loose) != nil {
				continue
			}

			// Each shape is a destination a caller writes, and the same
			// document read into all three has to give one answer. A struct
			// and a map[any]any are different code in the decoder, and the
			// pointer shape is the only one that makes it allocate before it
			// fills.
			for _, shape := range []yamlgen.TargetShape{
				yamlgen.ShapePlain, yamlgen.ShapePointers, yamlgen.ShapeAnyKeyedMap,
			} {
				target := yamlgen.TargetForDecodedAs(loose, shape)
				if !target.Reached() {
					continue
				}
				structs++

				into := reflect.New(target.Type)
				err := yaml.Unmarshal(s.Src, into.Interface())

				want := yamlgen.Normalize(reflect.ValueOf(loose))
				got := yamlgen.Normalize(into.Elem())
				failed := err != nil || !sameNumerically(want, got)

				if yard, unusable := yardstickDefects[s.Name]; unusable && yard.failsFor(shape) {
					if !failed {
						t.Errorf("the two reads agree into %s now, so its yardstick entry is stale: %s -- %s",
							shape, s.Name, yard.why)
					} else {
						t.Logf("yardstick unusable -- %s into %s: %s", s.Name, shape, yard.why)
					}

					continue
				}

				defect, known := typedPathDefects[s.Name]
				known = known && defect.failsFor(shape)

				switch {
				case failed && known:
					t.Logf("still fails -- %s into %s: %s", s.Name, shape, defect.why)
				case failed:
					t.Errorf("%s: %q reads into an `any` and differently into %v (%s)\n"+
						"  as an any: %#v\n  as a type: %#v\n  error:     %v",
						s.Name, s.Src, target.Type, shape, want, got, err)
				case known:
					t.Errorf("no longer fails into %s, so its entry is stale: %s -- %s", shape, s.Name, defect.why)
				default:
					compared++
				}
			}
		}
	}

	t.Logf("%d enumerated reads reached the reflection path, %d of them read the same both ways", structs, compared)

	// A floor and not a count, since a shape added to any family may or may not be a mapping.
	// It equals the measured count, so the test fails when shapes stop reaching the path.
	// Raise the floor when a shape is added, and lower it only for a shape that leaves the path on purpose.
	require.GreaterOrEqual(t, structs, 184,
		"fewer enumerated shapes reach the reflection path than on 2026-11-28")
}

// typedDefect is one enumerated shape whose typed read is wrong, and which
// destinations it is wrong for.
type typedDefect struct {
	why string
	// fails names the destinations. Empty means all three, which is the usual
	// case: a defect in the reflection path rarely cares which type it is
	// filling.
	fails []yamlgen.TargetShape
}

func (d typedDefect) failsFor(shape yamlgen.TargetShape) bool {
	if len(d.fails) == 0 {
		return true
	}

	return slices.Contains(d.fails, shape)
}

// typedPathDefects names the enumerated documents the reflection path gets wrong, and why.
//
// It is empty. Delete an entry when its defect is fixed: the test fails on an entry whose two reads agree.
var typedPathDefects = map[string]typedDefect{}

// yardstickDefects names the enumerated shapes where the two reads differ and
// the *typed* one is right, so this test cannot use the `any` read as its
// yardstick.
//
// The inverse of typedPathDefects and worth keeping apart from it: an entry
// here is not a reason to look at the reflection path.
//
// The test fails on an entry whose two reads agree.
// It skips a document that the `any` read rejects, before it looks here.
var yardstickDefects = map[string]typedDefect{
	// "k: &a n" over "*a : 1" over "n: 2": the second and third keys collide once the alias is resolved.
	// Both reads reject the document with `mapping key "n" already defined`, so the test skips it.
	"a key colliding with one an alias resolves to": {why: "the `any` read loses an entry the typed read refuses"},
	// "{<<: {x: 1}, <<}": under the core schema the two entries are one key written "<<" twice.
	// Both reads reject the document with `mapping key "<<" already defined`, so the test skips it.
	"two merge keys, the second written as a key alone": {why: "the `any` read loses an entry the typed read refuses"},
}

// sameNumerically compares two decodes of one document, with numbers compared
// across the Go types the destination chooses: an int64 field holds 1 where an
// `any` holds uint64(1).
func sameNumerically(want, got any) bool {
	if w, isNumber := asFloat(want); isNumber {
		g, ok := asFloat(got)

		return ok && (w == g || (w != w && g != g))
	}

	switch w := want.(type) {
	case *big.Int:
		g, ok := got.(*big.Int)

		return ok && w.Cmp(g) == 0
	case *big.Float:
		g, ok := got.(*big.Float)

		return ok && w.Cmp(g) == 0
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(w) != len(g) {
			return false
		}

		for k, v := range w {
			other, found := g[k]
			if !found || !sameNumerically(v, other) {
				return false
			}
		}

		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return false
		}

		for i := range w {
			if !sameNumerically(w[i], g[i]) {
				return false
			}
		}

		return true
	default:
		return assert.ObjectsAreEqual(want, got)
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}
