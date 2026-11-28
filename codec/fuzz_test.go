// SPDX-FileCopyrightText: Copyright 2026 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"encoding/json"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	"github.com/go-openapi/go-yaml/internal/fuzzseeds"
	"github.com/go-openapi/go-yaml/parser"
)

// FuzzToJSON converts each input with [codec.ToJSON].
//
// A converted document is valid JSON, and a document the parser refuses is not converted. JSON is YAML 1.2, so the
// output converts again to the same bytes.
func FuzzToJSON(f *testing.F) {
	seeds, err := fuzzseeds.All()
	require.NoError(f, err)

	for _, src := range seeds {
		f.Add(src)
	}

	f.Fuzz(func(t *testing.T, src string) {
		out, err := codec.ToJSON([]byte(src))
		if err != nil {
			return
		}

		require.Truef(t, json.Valid(out), "%q converts to JSON that does not parse: %s", src, out)

		_, parseErr := parser.ParseBytes([]byte(src))
		require.NoErrorf(t, parseErr, "the parser refuses %q and ToJSON converts it to %s", src, out)

		again, err := codec.ToJSON(out)
		require.NoErrorf(t, err, "%q converts to %s, which does not convert again", src, out)
		assert.Equalf(t, string(out), string(again), "%q: the JSON does not convert to itself", src)
	})
}
