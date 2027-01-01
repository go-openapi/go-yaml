// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform_test

import (
	"io"
	"testing"

	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/transform"
)

// TestANodeStillPointsWhereTheWalkNamedIt reads Piece.Node.GetToken() for every piece that has a node,
// and checks that the token is at the piece's offset.
//
// The parser reuses a node's cells once it has left the node.
// A piece written after that would carry another node, from another part of the document, with no crash and no nil.
//
// In walk.go, Leave therefore writes a node's own piece, and labelPart writes a part's piece before the parent is left.
func TestANodeStillPointsWhereTheWalkNamedIt(t *testing.T) {
	t.Parallel()

	var labeled, moved, missing int
	for _, src := range corpusSources(t) {
		err := transform.Walk(io.Discard, []byte(src.text), transform.Func(func(_ io.Writer, p transform.Piece) error {
			if p.Node == nil {
				return nil
			}
			labeled++

			tk := p.Node.GetToken()
			switch {
			case tk == nil:
				missing++
				t.Errorf("%s: the node on the piece at %d has no token", src.name, p.At)
			case tk.Position.Offset() != p.At:
				moved++
				t.Errorf("%s: the piece at %d carries a %T now standing at %d, with the text %q",
					src.name, p.At, p.Node, tk.Position.Offset(), tk.Value)
			}

			return nil
		}))
		if err != nil {
			continue
		}
	}

	t.Logf("read %d labeled pieces, %d moved, %d without a token", labeled, moved, missing)
	require.Positive(t, labeled)
}
