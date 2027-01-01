// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

// Package yaml reads and writes YAML documents.
//
// [Marshal] and [Unmarshal] cover the ordinary case, as in the standard library's encoding packages, and take no option.
//
// [FromJSON] and [ToJSON] convert between JSON and YAML directly.
// Neither goes through a Go value, which would lose the order of the keys and the digits of the numbers.
//
// For advanced usage, explore a layer down:
//
//   - [codec] holds Encoder and Decoder, with options that steer how serialization works:
//     MapSlice, RawMessage, comments, ...
//     Use [codec.NewDecoder] to read a stream and [codec.Unmarshal] to pass an option.
//   - [github.com/go-openapi/go-yaml/ast] holds a document, whole or partial, as a tree of nodes.
//   - [github.com/go-openapi/go-yaml/parser] builds that tree from a source document.
//   - [github.com/go-openapi/go-yaml/errors] declares the errors these packages return, with their position.
//   - [github.com/go-openapi/go-yaml/expressions] navigates a document by path.
//
// # Internals
//
//   - [github.com/go-openapi/go-yaml/internal/scanner] produces tokens for the parser.
//
// # Tags
//
// The parser identifies a tag by its URI and not by its shorthand.
// "!!int", "!<tag:yaml.org,2002:int>" and "!e!int" under "%TAG !e! tag:yaml.org,2002:" are one tag.
// Read the URI of a node's tag at [github.com/go-openapi/go-yaml/ast.TagNode.URI].
//
// The seven tags of the YAML 1.2 core schema (section 10.2) are resolved:
// !!null, !!bool, !!int, !!float, !!str, !!seq and !!map.
//
// Five more come from the 1.1 type repository at https://yaml.org/type and are resolved as well, under either version:
//
//   - !!binary decodes base64 into a []byte, and into an any as a [codec.Base64]. It returns an error for a text that is
//     not base64.
//   - !!merge marks the "<<" key, which merges the entries of its mapping into the mapping that holds it.
//   - !!omap requires a sequence of one-entry mappings. It decodes into an any as a [codec.MapSliceSeq], which keeps
//     the order of the entries. Use [codec.UseOrderedMap] to keep the order of every other mapping.
//   - !!set requires a mapping and decodes as a map with nil values.
//   - !!timestamp decodes to a time.Time, and returns an error for a text in none of the formats that
//     https://yaml.org/type/timestamp.html defines.
//
// YAML 1.2 has no timestamp of its own, so !!timestamp follows two rules.
// An explicit !!timestamp resolves under either version.
// An untagged "2001-12-14" resolves to a timestamp under 1.1 only. Under 1.2 it is a string, unless the destination is
// a time.Time.
// For the same text, go.yaml.in/yaml/v3 returns a time.Time and gopkg.in/yaml.v2 a string.
//
// [github.com/go-openapi/go-yaml/parser.WithYAMLVersion] and a "%YAML" directive select how an untagged plain scalar
// resolves. Neither changes the meaning of a tag.
//
// Three tags of the 1.1 repository are not resolved: !!pairs, !!value and !!yaml.
// The parser keeps them on the node, and the value under them is read as written.
// It does the same for any other tag: a local "!thing", a handle that a "%TAG" line declares, another namespace.
// A scalar under a tag that does not resolve is text, so "!thing 12" is the string "12".
// None of these is an error, because section 6.9.1 leaves a local tag to the application.
//
// # A tag that does not fit its scalar
//
// "!!int abc" returns an error by default: cannot read "abc" as !!int.
// The same goes for !!bool, !!float, !!null, !!binary and !!timestamp.
// YAML leaves the choice to the library: section 3.1.2 does not define the value of a node whose tag does not apply.
//
// [github.com/go-openapi/go-yaml/parser.WithLaxTags] reads the text instead, so "!!int abc" is the string "abc".
// The tag stays on the node either way and a render writes it back, so a document read laxly still round-trips.
//
// Two cases stay errors under WithLaxTags.
// A tag may name another kind than its node's, as in "!!seq 5", and a text cannot replace a sequence.
// A tag may also have no production in the YAML 1.2 grammar, as "!<>" or "!!<x>", and the scanner rejects it.
//
// [github.com/go-openapi/go-yaml/ast.TagNode.Resolve] checks a tag against its node.
// [Unmarshal] and [codec.ToJSON] both call it, so they agree on every document. Call it to check a single node.
//
// # Anchors and aliases
//
// Each alias decodes to a value of its own.
// "first: *b" and "second: *b" give two maps, and writing to one leaves the other alone.
// A short document can then name far more values than it holds: 259 bytes of nested aliases name 100,000 values.
// The decoder returns [github.com/go-openapi/go-yaml/errors.ErrExcessiveAliasing] for such a document.
//
// [codec.ShareAliases] gives every alias of one anchor the same value instead.
// Use it to keep the anchors in a round trip through a Go value.
// [codec.MarshalAnchor], [codec.WithSmartAnchor] and the ",anchor" and ",alias" struct tags find an anchor by the address
// of its value, so the encoder writes "*name" only for a value that two names share.
//
// A document read into an [github.com/go-openapi/go-yaml/ast] tree and rendered keeps its anchors with or without
// ShareAliases.
package yaml
