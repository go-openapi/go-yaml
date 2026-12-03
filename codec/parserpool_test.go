// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/go-openapi/testify/v2/assert"
	"github.com/go-openapi/testify/v2/require"

	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
)

// churn runs calls that take a parser from the pool and fill its arenas with other tokens.
func churn(t *testing.T) {
	t.Helper()

	for i := range 50 {
		src := []byte(fmt.Sprintf("other%d: [z%d, %d]\nmore: {q: w%d}\n", i, i, i, i))

		var v any
		require.NoError(t, codec.Unmarshal(src, &v))
		_, err := codec.ToJSON(src)
		require.NoError(t, err)
		tokens := codec.ToJSONTokens(src)
		for range tokens.Tokens() {
		}
		require.NoError(t, tokens.Err())
	}
}

// TestAPooledParserLeavesWhatACallReturnedAlone holds Unmarshal, ToJSON and ToJSONTokens to values and errors that
// later calls do not change. The three take their parser from a pool, and the next call overwrites its arenas.
func TestAPooledParserLeavesWhatACallReturnedAlone(t *testing.T) {
	t.Run("a decoded value", func(t *testing.T) {
		var v any
		require.NoError(t, codec.Unmarshal([]byte("name: first\nlist: [a, b]\n"), &v))
		churn(t)
		assert.Equal(t, map[string]any{"name": "first", "list": []any{"a", "b"}}, v)
	})

	t.Run("the text an Unmarshaler keeps", func(t *testing.T) {
		var v struct {
			K keptText `yaml:"k"`
		}
		require.NoError(t, codec.Unmarshal([]byte("k: first text\n"), &v))
		churn(t)
		assert.Equal(t, "first text", string(v.K.data))
	})

	t.Run("the tokens of ToJSONTokens", func(t *testing.T) {
		tokens := codec.ToJSONTokens([]byte("name: first\nn: 0x1F\n"))
		var got []codec.JSONToken
		for tk := range tokens.Tokens() {
			got = append(got, tk)
		}
		require.NoError(t, tokens.Err())
		want := fmt.Sprint(got)
		churn(t)
		assert.Equal(t, want, fmt.Sprint(got))
	})

	for name, call := range map[string]func([]byte) error{
		"an Unmarshal error": func(src []byte) error {
			var v struct {
				A int `yaml:"a"`
			}

			return codec.Unmarshal(src, &v)
		},
		"a ToJSON error": func(src []byte) error {
			_, err := codec.ToJSON(src)

			return err
		},
		"a ToJSONTokens error": func(src []byte) error {
			tokens := codec.ToJSONTokens(src)
			for range tokens.Tokens() {
			}

			return tokens.Err()
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := call([]byte("a: !!int notanint\n"))
			require.Error(t, err)
			var yerr *yamlerrors.Error
			require.True(t, errors.As(err, &yerr), "%T", err)
			tk := yerr.GetToken()
			require.NotNil(t, tk)
			message, value, at := err.Error(), tk.Value, tk.Position

			churn(t)
			assert.Equal(t, message, err.Error())
			assert.Equal(t, value, yerr.GetToken().Value)
			assert.Equal(t, at, yerr.GetToken().Position)
		})
	}
}

// TestAPooledParserServesConcurrentCalls runs the pooled calls from many goroutines. Run it with -race.
func TestAPooledParserServesConcurrentCalls(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Go(func() {
			for i := range 200 {
				want := fmt.Sprintf("g%d-%d", g, i)
				src := []byte("k: " + want + "\nl: [" + want + "]\n")

				var v map[string]any
				if !assert.NoError(t, codec.Unmarshal(src, &v)) {
					return
				}
				assert.Equal(t, want, v["k"])

				out, err := codec.ToJSON(src)
				if !assert.NoError(t, err) {
					return
				}
				assert.JSONEq(t, `{"k":"`+want+`","l":["`+want+`"]}`, string(out))
			}
		})
	}
	wg.Wait()
}

// TestAPanicInADecodeLeavesThePoolSound runs calls after an Unmarshaler panicked in the middle of a walk. The parser
// that walk held is never returned to the pool.
func TestAPanicInADecodeLeavesThePoolSound(t *testing.T) {
	func() {
		defer func() { _ = recover() }()

		var v struct {
			P panicky `yaml:"p"`
		}
		_ = codec.Unmarshal([]byte("p: x\n"), &v)
	}()

	churn(t)
	var v any
	require.NoError(t, codec.Unmarshal([]byte("a: [1, 2]\n"), &v))
	assert.Equal(t, map[string]any{"a": []any{uint64(1), uint64(2)}}, v)
}

// keptText keeps the slice its UnmarshalYAML receives.
type keptText struct{ data []byte }

func (k *keptText) UnmarshalYAML(data []byte) error {
	k.data = data

	return nil
}

// panicky panics in UnmarshalYAML.
type panicky struct{}

func (*panicky) UnmarshalYAML([]byte) error { panic(strings.Repeat("boom", 1)) }
