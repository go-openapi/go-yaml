// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlgen_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/go-openapi/conformance-suites/yaml/yamlgen"
	"github.com/go-openapi/go-yaml/codec"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
)

// TestToJSONWritesWhatTheDocumentMeans converts a drawn document with codec.ToJSON and compares the JSON it writes
// with yamlgen.MeaningJSON of what the document means.
//
// MeaningJSON sets the boundary. Where it has no JSON for the meaning -- json.Marshal refuses an infinity and a NaN
// -- ToJSON must refuse the document with ErrNotJSON, and where ToJSON refuses with ErrNotJSON, the meaning must hold
// something JSON cannot spell: such a number, or a collection used as a key. Otherwise the two must write the same
// JSON value: the same members under the same names, with no name twice in one object, and the same numbers by
// value, so "1.0" and "1" agree and "0x1F" reads as 31.
//
// A meaning keyed by a yamlgen.Inexact float is left out and counted: yamlgen.NamedKeys names such a key with %v.
//
// codec/tojson_test.go holds ToJSON to the converter it replaced over stored documents. This draws the documents.
func TestToJSONWritesWhatTheDocumentMeans(t *testing.T) {
	var converted, refused, inexactKeys int

	rapid.Check(t, func(rt *rapid.T) {
		value := yamlgen.Values().Draw(rt, "value")
		style := yamlgen.Styles().Draw(rt, "style")

		w := yamlgen.Write(value, style)
		if w.MeansUnclear {
			// The generator states no meaning for this document, so there is nothing to compare. See Written.
			return
		}

		if holdsAnInexactKey(w.Means) {
			// yamlgen.NamedKeys names a yamlgen.Inexact key with %v, "{1.00000000000000000007 1}", where ToJSON names
			// the float by its float64 value, "1.0". The fault is in yamlgen, so there is no name to compare.
			inexactKeys++

			return
		}

		want, wantErr := yamlgen.MeaningJSON(w.Means)
		got, gotErr := codec.ToJSON([]byte(w.Text))

		switch {
		case errors.Is(gotErr, yamlerrors.ErrNotJSON):
			if wantErr == nil && !yamlgen.HoldsACollectionKey(value) {
				rt.Fatalf("ToJSON refuses a document whose meaning is JSON:\n%s\n---\nToJSON: %v\nmeaning: %s", w.Text, gotErr, want)
			}
			refused++

			return
		case gotErr != nil:
			rt.Fatalf("ToJSON refuses:\n%s\n---\n%v", w.Text, gotErr)
		case wantErr != nil:
			rt.Fatalf("ToJSON writes %s for a meaning JSON cannot hold:\n%s\n---\n%v", got, w.Text, wantErr)
		}

		gotValue, err := readJSONValue(got)
		if err != nil {
			rt.Fatalf("ToJSON writes %s, which does not read as JSON: %v\n%s", got, err, w.Text)
		}
		wantValue, err := readJSONValue(want)
		if err != nil {
			rt.Fatalf("MeaningJSON writes %s, which does not read as JSON: %v", want, err)
		}
		if path, differ := jsonValuesDiffer(wantValue, gotValue, "$"); differ {
			rt.Fatalf("ToJSON writes another value at %s:\n%s\n---\nToJSON:  %s\nmeaning: %s", path, w.Text, got, want)
		}
		converted++
	})

	t.Logf("%d documents converted, %d refused as not JSON, %d left out for an inexact float key", converted, refused, inexactKeys)
}

// holdsAnInexactKey reports whether a mapping in the meaning v is keyed by a yamlgen.Inexact float.
func holdsAnInexactKey(v any) bool {
	switch n := v.(type) {
	case map[any]any:
		for key, value := range n {
			if _, inexact := key.(yamlgen.Inexact); inexact || holdsAnInexactKey(value) {
				return true
			}
		}
	case map[string]any:
		for _, value := range n {
			if holdsAnInexactKey(value) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(n, holdsAnInexactKey)
	case yamlgen.OrderedMap:
		for key, value := range n.All() {
			if _, inexact := key.(yamlgen.Inexact); inexact || holdsAnInexactKey(value) {
				return true
			}
		}
	}

	return false
}

// jsonNumber is a JSON number, read at 256 bits so two spellings of one number compare equal.
type jsonNumber struct{ v *big.Float }

// readJSONValue reads one JSON value: an object as a map, which is an error where a name repeats, an array as a
// slice, and a number as a jsonNumber.
func readJSONValue(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := readJSONFrom(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("text after the value: %w", err)
	}

	return v, nil
}

func readJSONFrom(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			out := map[string]any{}
			for dec.More() {
				name, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := name.(string)
				if _, repeated := out[key]; repeated {
					return nil, fmt.Errorf("the name %q stands twice in one object", key)
				}
				if out[key], err = readJSONFrom(dec); err != nil {
					return nil, err
				}
			}
			_, err := dec.Token()

			return out, err
		case '[':
			out := []any{}
			for dec.More() {
				item, err := readJSONFrom(dec)
				if err != nil {
					return nil, err
				}
				out = append(out, item)
			}
			_, err := dec.Token()

			return out, err
		}

		return nil, fmt.Errorf("unexpected %v", t)
	case json.Number:
		f, _, err := big.ParseFloat(string(t), 10, 256, big.ToNearestEven)
		if err != nil {
			return nil, err
		}

		return jsonNumber{f}, nil
	default:
		return tok, nil
	}
}

// jsonValuesDiffer reports the path of the first place where want and got differ.
func jsonValuesDiffer(want, got any, path string) (string, bool) {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return path, true
		}
		if len(w) != len(g) {
			return path, true
		}
		for key, wv := range w {
			gv, found := g[key]
			if !found {
				return fmt.Sprintf("%s[%q]", path, key), true
			}
			if p, differ := jsonValuesDiffer(wv, gv, fmt.Sprintf("%s[%q]", path, key)); differ {
				return p, true
			}
		}

		return "", false
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return path, true
		}
		for i := range w {
			if p, differ := jsonValuesDiffer(w[i], g[i], fmt.Sprintf("%s[%d]", path, i)); differ {
				return p, true
			}
		}

		return "", false
	case jsonNumber:
		g, ok := got.(jsonNumber)

		return path, !ok || w.v.Cmp(g.v) != 0
	default:
		return path, want != got
	}
}
