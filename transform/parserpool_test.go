// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/transform"
)

// TestWalkServesConcurrentCalls copies documents from many goroutines at once. Walk takes its parser from a pool,
// so two calls must never share one. Run it with -race.
func TestWalkServesConcurrentCalls(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Go(func() {
			for i := range 200 {
				src := fmt.Sprintf("k: g%d-%d # c\nl: [g%d, %d]\n", g, i, g, i)
				var out bytes.Buffer
				if !assert.NoError(t, transform.Walk(&out, []byte(src), transform.Func(transform.Copy))) {
					return
				}
				assert.Equal(t, src, out.String())
			}
		})
	}
	wg.Wait()
}

// TestWalkCopiesAfterATransformFailed runs walks after one whose transform returned an error midway. A call that
// fails does not return its parser to the pool.
func TestWalkCopiesAfterATransformFailed(t *testing.T) {
	stop := errors.New("stop")
	err := transform.Walk(io.Discard, []byte("a: [1, 2]\nb: {c: d}\n"), transform.Func(func(w io.Writer, p transform.Piece) error {
		if p.Node != nil && p.Node.GetToken().Value == "2" {
			return stop
		}

		return transform.Copy(w, p)
	}))
	require.ErrorIs(t, err, stop)

	for _, src := range []string{"x: 1\n", "- [a, b]\n- {c: d}\n", "a: [1, 2]\nb: {c: d}\n"} {
		var out bytes.Buffer
		require.NoError(t, transform.Walk(&out, []byte(src), transform.Func(transform.Copy)))
		assert.Equal(t, src, out.String())
	}
}
