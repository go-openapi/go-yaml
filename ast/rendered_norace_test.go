// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package ast

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
)

// The tests of this file count allocations. The race detector makes sync.Pool drop objects at random, and allocates on
// its own, so the counts hold only without it.

func TestALeafFlattensWithoutAllocating(t *testing.T) {
	p := leaf("key")
	p.indent = 4

	assert.Zero(t, testing.AllocsPerRun(100, func() { _ = p.string() }))
}

func TestAJoinKeepsOnlyThePartsThatWrite(t *testing.T) {
	head, inline, trailing, foot := rendered{}, rendered{}, rendered{}, rendered{}
	key, colon, value := leaf("k"), leaf(":"), leaf(" v")

	var p rendered
	allocs := testing.AllocsPerRun(100, func() {
		p = join(sepNone, head, key, colon, inline, value, trailing, foot)
	})

	assert.Equal(t, 1.0, allocs, "the kept parts, and not the variadic slice")
	assert.Len(t, p.parts, 3)
	assert.Equal(t, "k: v", p.string())
}

func TestAJoinOfOnePartIsThatPart(t *testing.T) {
	text := leaf("v").indentedBy(2)

	var p rendered
	allocs := testing.AllocsPerRun(100, func() { p = join(sepNone, leaf(""), text, rendered{}) })

	assert.Zero(t, allocs)
	assert.Equal(t, text, p)
}

// TestShiftingAPieceWritesLikeAWrapper checks the shortcut in rendered.shifted against the wrapper it replaces, for
// a leaf and a join, hanging or not, and for a piece that already carries an indent.
func TestShiftingAPieceWritesLikeAWrapper(t *testing.T) {
	pieces := []rendered{
		leaf("a"), leaf("a\nb"), leaf("\na\n\nb"),
		join(sepBreak, leaf("a"), leaf("b: c")),
		leaf("a\nb").indentedBy(2),
	}
	for _, p := range pieces {
		for _, hanging := range []bool{false, true} {
			wrapped := rendered{parts: []rendered{p}, indent: 4, hanging: hanging, size: p.size, spans: p.spans, leads: p.leads}
			shifted := p.shifted(4, hanging)

			assert.Equalf(t, wrapped.string(), shifted.string(), "%q, hanging %v", p.string(), hanging)
			assert.Equalf(t, wrapped.withoutLead().string(), shifted.withoutLead().string(), "%q without its lead", p.string())

			outer := join(sepNone, leaf("- "), shifted).indentedBy(2)
			assert.Equalf(t, join(sepNone, leaf("- "), wrapped).indentedBy(2).string(), outer.string(), "%q nested", p.string())
		}
	}

	p := leaf("a\nb")
	assert.Zero(t, testing.AllocsPerRun(100, func() { _ = p.shifted(3, true) }))
}

// TestASpaceBeforeAPieceWritesLikeAJoin checks rendered.afterSpace against the join it replaces, on its own, inside a
// join, shifted and hanging, and with its lead taken off.
func TestASpaceBeforeAPieceWritesLikeAJoin(t *testing.T) {
	pieces := []rendered{
		{},
		leaf("v"), leaf("a\nb"), leaf("\na"),
		join(sepBreak, leaf("a"), leaf("b")),
		leaf("a\nb").indentedBy(2), leaf("a\nb").shifted(2, true),
		leaf("v").afterSpace(),
	}
	for _, p := range pieces {
		joined, spaced := join(sepNone, leaf(" "), p), p.afterSpace()

		assert.Equalf(t, joined.string(), spaced.string(), "%q", p.string())
		assert.Equalf(t, joined.size, spaced.size, "%q size", p.string())
		assert.Equalf(t, joined.spans, spaced.spans, "%q spans", p.string())
		assert.Equalf(t, joined.leads, spaced.leads, "%q leads", p.string())
		assert.Equalf(t, joined.withoutLead().string(), spaced.withoutLead().string(), "%q without its lead", p.string())

		for _, hanging := range []bool{false, true} {
			in := func(q rendered) string {
				return join(sepBreak, leaf("- x"), join(sepNone, leaf("k:"), q)).shifted(4, hanging).string()
			}
			assert.Equalf(t, in(joined), in(spaced), "%q in an entry, hanging %v", p.string(), hanging)
		}
	}

	p := leaf("v")
	assert.Zero(t, testing.AllocsPerRun(100, func() { _ = p.afterSpace() }))
}
