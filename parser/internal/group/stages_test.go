// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"testing"

	"github.com/go-openapi/testify/v2/require"
)

// TestStageIndicesMatchTheChain checks that alwaysLooking is the index of the stage it names.
//
// alwaysLooking is an index into a slice built in init.
// Inserting a stage before stageExplicitKeys moves that stage,
// and the short way would then skip a stage that has to count the brackets around it.
func TestStageIndicesMatchTheChain(t *testing.T) {
	require.Equal(t, "stageExplicitKeys", stageNameAt(alwaysLooking),
		"alwaysLooking names the first stage that has to see every token",
	)

	require.Equal(t, "stageMapKeysByValue", stageNameAt(alwaysLooking+1),
		"the stage after it holds the key window and has to see every token too",
	)
}
