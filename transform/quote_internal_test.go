// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform

import (
	"testing"

	"github.com/go-openapi/testify/v2/assert"
)

func TestSingleQuotable(t *testing.T) {
	assert.True(t, singleQuotable("it's\ta é 𝄞"))
	assert.False(t, singleQuotable("a\nb"))
	assert.False(t, singleQuotable("\x01"))
	assert.False(t, singleQuotable("\ufeff"))
	assert.False(t, singleQuotable("\x7f"))
}
