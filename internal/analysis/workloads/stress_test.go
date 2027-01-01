// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package workloads_test

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/internal/analysis/workloads"
	"github.com/go-openapi/go-yaml/parser"
)

// TestEveryStressDocumentParsesAndSettles checks the stress documents as TestEveryWorkloadParsesAndSettles checks
// the ordinary ones.
//
// A change to the token store is most likely to break these documents first.
func TestEveryStressDocumentParsesAndSettles(t *testing.T) {
	all, err := workloads.Stress()
	require.NoError(t, err)
	require.Len(t, all, 8)

	for _, workload := range all {
		t.Run(workload.Name, func(t *testing.T) {
			require.NotEmpty(t, workload.Data)

			file, err := parser.ParseBytes(workload.Data, parser.WithComments())
			require.NoError(t, err)
			require.Len(t, file.Docs, 1)

			rendered := file.String()
			reread, err := parser.ParseBytes([]byte(rendered), parser.WithComments())
			require.NoError(t, err, "the rendered document does not read back")
			assert.Equal(t, rendered, reread.String(), "rendering does not settle")

			t.Logf("%d bytes, renders to %d", len(workload.Data), len(rendered))
		})
	}
}
