// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package merges

import (
	"errors"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"
)

type source struct {
	name    string
	sources []*source
}

func TestFold(t *testing.T) {
	t.Parallel()

	shared := &source{name: "shared"}
	tree := []*source{
		{name: "a", sources: []*source{{name: "a1", sources: []*source{shared}}, {name: "a2"}}},
		{name: "b", sources: []*source{shared}},
	}

	t.Run("reads depth first, and a source once for each time it is named", func(t *testing.T) {
		t.Parallel()
		var read []string
		require.NoError(t, Fold(tree, func(s *source) ([]*source, error) {
			read = append(read, s.name)

			return s.sources, nil
		}))
		assert.Equal(t, []string{"a", "a1", "shared", "a2", "b", "shared"}, read)
	})

	t.Run("stops at the first error", func(t *testing.T) {
		t.Parallel()
		var read []string
		stop := errors.New("stop")
		err := Fold(tree, func(s *source) ([]*source, error) {
			read = append(read, s.name)
			if s.name == "a1" {
				return nil, stop
			}

			return s.sources, nil
		})
		require.ErrorIs(t, err, stop)
		assert.Equal(t, []string{"a", "a1"}, read)
	})
}
