// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package structfields

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

const (
	// structTagName names the struct tag read by Marshal and Unmarshal: `yaml:"name,flags"`.
	structTagName = "yaml"
	// jsonTagName names the tag read by encoding/json.
	// [github.com/go-openapi/go-yaml/codec.UseJSONTags] reads it where a field has no `yaml` tag.
	jsonTagName = "json"
)

// Mode selects the encoding/json rules the codec adds to the `yaml` tag, as a pair of independent bits.
//
// Every mode reads the `yaml` tag first.
// The two bits add rules that a `yaml` tag cannot express:
//
//   - encoding/json promotes the fields of an untagged embedded struct into the outer one.
//     YAML needs an explicit `yaml:",inline"` for that.
//   - encoding/json names an untagged field after its Go name. go.yaml.in/yaml/v3 lowercases the name.
//
// A type tagged for JSON alone, such as those of go-openapi/spec, has no inline marker.
// Without encoding/json's embedding rule, a decode would leave its embedded structs empty.
type Mode uint8

const (
	// YAMLTags reads the `yaml` tag alone,
	// and inlines an embedded struct only when a tag requests it, as go.yaml.in/yaml/v3 does.
	// It is the default, with neither bit set.
	YAMLTags Mode = 0
	// JSONTags reads `json` where a field carries no `yaml` tag, and promotes an
	// untagged embedded struct, as encoding/json does. [github.com/go-openapi/go-yaml/codec.UseJSONTags] sets it.
	JSONTags Mode = 1 << 0
	// InferredNames names a field without a tag name after its Go name, verbatim.
	// Without this bit, the name is lowercased.
	// [github.com/go-openapi/go-yaml/codec.UseInferredNames] sets it.
	InferredNames Mode = 1 << 1
	// ModeCount sizes the per-mode caches, one for each pair of bits.
	ModeCount = (JSONTags | InferredNames) + 1
)

// readsJSONTags reports whether m reads the `json` tag and selects fields as encoding/json does.
func (m Mode) readsJSONTags() bool { return m&JSONTags != 0 }

// infersNames reports whether m names a field without a tag after its Go name, verbatim and not lowercased.
func (m Mode) infersNames() bool { return m&InferredNames != 0 }

// tagSource records which tag gave a field its name.
//
// dominant uses it in two of its rules for a conflict:
//
//   - at the same depth, a field named by a tag beats a field named after its Go name;
//   - a conflict over a name that a `yaml` tag wrote is an error, and encoding/json's rule does not settle it.
type tagSource uint8

const (
	// nameFromGo marks a field with no name in a tag, which takes its Go name.
	nameFromGo tagSource = iota
	// nameFromYAML marks a field named by its `yaml` tag.
	nameFromYAML
	// nameFromJSON marks a field named by its `json` tag, under [github.com/go-openapi/go-yaml/codec.UseJSONTags].
	nameFromJSON
)

// Info holds the tag information of one struct field: its key name, and its flags.
//
// The flags follow the `yaml` tag: `omitempty`, `omitzero`, `flow` and `inline`, then `anchor`, `anchor=name`,
// `alias` and `alias=name`, which set IsAutoAnchor, AnchorName, IsAutoAlias and AliasName.
type Info struct {
	// Index gives the field's position in the struct, for reflect.Value.Field.
	// FieldByName walks the type's fields and compares names on every call.
	Index        int
	FieldName    string
	RenderName   string
	AnchorName   string
	AliasName    string
	IsAutoAnchor bool
	IsAutoAlias  bool
	IsOmitEmpty  bool
	IsOmitZero   bool
	// IsJSONTag records that the field's tag is a `json` tag, so its flags follow encoding/json/v2.
	// `json:",omitempty"`, and the OmitEmpty encode option on such a field, drop the field when it encodes as null,
	// an empty string, an empty mapping or an empty sequence.
	IsJSONTag bool
	IsFlow    bool
	IsInline  bool
	// IsString records `json:",string"`: the field's number is written inside a string, as encoding/json/v2 writes it.
	// Only a `json` tag sets it. [StringTakesNumber] tells whether the field's type allows it.
	IsString bool
	// namedBy records which tag wrote RenderName, for the conflict rule.
	namedBy tagSource
}

// OmitsEmptyEncoded reports whether the encoder applies omitempty to the encoded value of sf, as encoding/json/v2 does.
// That holds when sf has a `json` tag, and either the tag carries `,omitempty` or the OmitEmpty option is set.
func (sf *Info) OmitsEmptyEncoded(omitEmptyOption bool) bool {
	return sf.IsJSONTag && (sf.IsOmitEmpty || omitEmptyOption)
}

// getTag returns the tag that applies to field under mode, and whether it is the `yaml` tag.
//
// The `yaml` tag always takes precedence.
// The default mode reads no other tag, as go.yaml.in/yaml/v3 does,
// so every field of a type tagged for encoding/json alone takes its lowercased Go name.
// [github.com/go-openapi/go-yaml/codec.UseJSONTags] adds the `json` tag for a field with no `yaml` tag.
//
// Callers need to know which tag they got, because an undefined flag has two outcomes:
// v3 rejects the type, and encoding/json ignores the flag.
func getTag(field reflect.StructField, mode Mode) (string, bool) {
	if tag := field.Tag.Get(structTagName); tag != "" {
		return tag, true
	}
	if mode.readsJSONTags() {
		return field.Tag.Get(jsonTagName), false
	}

	return "", true
}

// promotesUntaggedEmbedded reports whether mode inlines field, an embedded struct with no inline flag.
//
// As in encoding/json, it holds for an anonymous field of struct type with no name in its tag.
// An anonymous field of any other kind is an ordinary field.
func promotesUntaggedEmbedded(field reflect.StructField, name string, mode Mode) bool {
	if !mode.readsJSONTags() || !field.Anonymous || name != "" {
		return false
	}
	t := field.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t.Kind() == reflect.Struct
}

// inlineTarget classifies the type held by a `,inline` field.
type inlineTarget uint8

const (
	// notInlinable marks a type that `,inline` cannot apply to.
	notInlinable inlineTarget = iota
	// inlinedStruct marks a struct, whose fields are promoted into the outer struct.
	inlinedStruct
	// inlinedMap marks a map, which takes the entries that match no field of the outer struct.
	inlinedMap
)

// inlineTargetOf returns how `,inline` applies to a field of type t, as in go.yaml.in/yaml/v3.
// It accepts a struct, a chain of pointers ending in one, or a map.
// v3 does not follow a pointer to a map, so `*map[string]any` is rejected.
func inlineTargetOf(t reflect.Type) inlineTarget {
	if t.Kind() == reflect.Map {
		return inlinedMap
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		return inlinedStruct
	}

	return notInlinable
}

// InlineTakesUnclaimedEntries reports whether a `,inline` field of type t collects the entries
// that match no other field of the struct.
// Only a map does.
//
// go.yaml.in/yaml/v3 fills such a map with the keys missing from its FieldsMap, and leaves it nil when there is none.
// Here, Fields.flat holds the same names as FieldsMap:
// the struct's own fields, and the fields its embedded structs promote.
func InlineTakesUnclaimedEntries(t reflect.Type) bool {
	return inlineTargetOf(t) == inlinedMap
}

// selfDecoding holds the interfaces of the types that decode their own node.
// See [SelfDecoding].
var selfDecoding []reflect.Type

// SelfDecoding sets the interfaces of the types that decode their own node, which are the decoder's unmarshalers.
// A `,inline` field whose type implements one reads the mapping itself, and its fields are not promoted.
//
// The decoder calls it once, at init, before any type is read: the fields read for a type are cached, so a later
// call would not change them.
func SelfDecoding(interfaces ...reflect.Type) { selfDecoding = interfaces }

// InlineReadsItsOwnNode reports whether a `,inline` field of type t decodes the whole mapping itself.
//
// It does when t implements one of the unmarshalers passed to [SelfDecoding].
// Such a field gets no entry in Fields.flat, and the decoder's decodeInlineFields passes it the whole mapping.
// The decoder fills the other fields of the struct from the same mapping, as go.yaml.in/yaml/v3 does.
func InlineReadsItsOwnNode(t reflect.Type) bool {
	pointer := reflect.PointerTo(t)
	for _, iface := range selfDecoding {
		if t.Implements(iface) || pointer.Implements(iface) {
			return true
		}
	}

	return false
}

const (
	anchorFlag = "anchor="
	aliasFlag  = "alias="
)

// structField reads the name and the flags from one field's tag.
//
// Each tag has its own flags.
// A `yaml` tag takes v3's flags and the five this library adds, and any other flag is an error.
// A `json` tag takes the three flags encoding/json defines, and any other flag is ignored.
//
// `json:",inline"` therefore inlines nothing, because encoding/json has no such option.
// Under [github.com/go-openapi/go-yaml/codec.UseJSONTags], promotesUntaggedEmbedded promotes an anonymous struct without a flag.
func structField(field reflect.StructField, index int, mode Mode) (*Info, error) {
	tag, fromYAML := getTag(field, mode)
	fieldName := strings.ToLower(field.Name)
	if mode.infersNames() {
		fieldName = field.Name
	}
	options := strings.Split(tag, ",")
	if options[0] != "" {
		fieldName = options[0]
	}
	sf := &Info{
		Index:      index,
		FieldName:  field.Name,
		RenderName: fieldName,
		namedBy:    nameSource(options[0], fromYAML),
	}
	if promotesUntaggedEmbedded(field, options[0], mode) {
		sf.IsInline = true
	}

	if !fromYAML {
		sf.IsJSONTag = tag != ""
		readJSONFlags(sf, options[1:])

		return sf, nil
	}

	return sf, readYAMLFlags(sf, tag, options[1:])
}

// nameSource returns the source of a field's name:
// nameFromGo when the tag has no name, and otherwise the tag getTag read.
func nameSource(name string, fromYAML bool) tagSource {
	switch {
	case name == "":
		return nameFromGo
	case fromYAML:
		return nameFromYAML
	default:
		return nameFromJSON
	}
}

// readYAMLFlags applies the flags of a `yaml` tag, and returns an error for an unknown one.
//
// `omitempty`, `flow` and `inline` come from go.yaml.in/yaml/v3, and `omitzero` from encoding/json since Go 1.24.
// This library adds `anchor`, `anchor=name`, `alias` and `alias=name`, for a YAML feature that v3's tags do not cover.
// Any other flag is an error, as in v3.
// An empty flag is one too, so "a," and "a,,flow" are both rejected.
func readYAMLFlags(sf *Info, tag string, flags []string) error {
	for _, opt := range flags {
		switch {
		case opt == "omitempty":
			sf.IsOmitEmpty = true
		case opt == "omitzero":
			sf.IsOmitZero = true
		case opt == "flow":
			sf.IsFlow = true
		case opt == "inline":
			sf.IsInline = true
		case opt == "anchor":
			sf.IsAutoAnchor = true
		case opt == "alias":
			sf.IsAutoAlias = true
		case len(opt) > len(anchorFlag) && strings.HasPrefix(opt, anchorFlag):
			sf.AnchorName = opt[len(anchorFlag):]
		case len(opt) > len(aliasFlag) && strings.HasPrefix(opt, aliasFlag):
			sf.AliasName = opt[len(aliasFlag):]
		default:
			// "anchor=" and "alias=" also end here, because the two cases above need a name after the "=".
			return fmt.Errorf("unsupported flag %q in tag %q", opt, tag)
		}
	}

	return nil
}

// readJSONFlags applies the flags of a `json` tag, and ignores an unknown one, as encoding/json does.
//
// It reads `omitempty`, `omitzero` and `string`, with the same meaning as in encoding/json/v2.
func readJSONFlags(sf *Info, flags []string) {
	for _, opt := range flags {
		switch opt {
		case "omitempty":
			sf.IsOmitEmpty = true
		case "omitzero":
			sf.IsOmitZero = true
		case "string":
			sf.IsString = true
		}
	}
}

// StringTakesNumber reports whether `json:",string"` applies to a field of type t: a number, or a pointer to one
// at any depth, as in encoding/json/v2. v2 also rejects the option on a bool or a string, which v1 accepted.
func StringTakesNumber(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

// Ignored reports whether the codec skips field: an unexported field that is not embedded,
// or a field whose tag under mode is "-".
func Ignored(field reflect.StructField, mode Mode) bool {
	if field.PkgPath != "" && !field.Anonymous {
		// An unexported field that is not embedded.
		return true
	}
	tag, _ := getTag(field, mode)

	return tag == "-"
}

// InfoMap holds the Info of each field of a struct, keyed by Go field name.
type InfoMap map[string]*Info

// HasMergeProperty reports whether a field is tagged `,omitempty,inline,alias`.
// The tree decoder then skips the "<<" key of the mapping it reads into the struct.
func (m InfoMap) HasMergeProperty() bool {
	for _, v := range m {
		if v.IsOmitEmpty && v.IsInline && v.IsAutoAlias {
			return true
		}
	}
	return false
}

// structFieldMaps holds the fields of each struct type read so far, one map per
// Mode and each keyed by reflect.Type.
//
// A type gives different fields under different modes, and a decoder must get those of its own mode.
// With one map per mode, the key is the reflect.Type, which is already an interface.
// A struct holding the type and the mode would be boxed at every lookup.
var structFieldMaps [ModeCount]Cache[*Fields]

// Fields holds the fields of one type, or the error its tags give.
// Caching the error too makes a type with a duplicated field name fail fast every time.
type Fields struct {
	// ByGoName holds every field, keyed by Go field name.
	ByGoName InfoMap
	// byRenderName maps a key name to its field, for a decode.
	// ByGoName is keyed by Go field name, for an encode.
	// It leaves out an embedded field, which takes the whole mapping and not the entry with its own name.
	byRenderName map[string]*Info
	// Inline lists the embedded fields, which the tree decoder reads after the others.
	Inline []*Info
	// flat maps a key name to its field, through any embedded structs.
	// Both decode paths read it, so both write an entry to the same field.
	// It is nil when the type embeds nothing.
	flat map[string]Flat
	// dropped holds the names that select no field, because the conflict rule selected none.
	// A name missing from flat is not enough to tell:
	// it may also be a name no field declares, such as a key in the `,inline` map of an embedded struct.
	dropped map[string]struct{}
	err     error
}

// MapOf returns the fields of structType, keyed by Go field name.
//
// A type's fields never change, so MapOf reads them once and returns the same map afterwards.
// Reading them for every decoded value would be the largest single cost of decoding into Go types:
// 73,708 of the 243,679 allocations for citm_catalog, and 21,627 calls to strings.Split.
//
// Every decode and encode of the type shares the map and its Info values, so do not write to them.
func MapOf(structType reflect.Type, mode Mode) (InfoMap, error) {
	r, err := Of(structType, mode)

	return r.ByGoName, err
}

// Of returns the [Fields] of structType: its fields by Go name and by key name, and its embedded fields.
func Of(structType reflect.Type, mode Mode) (*Fields, error) {
	cache := &structFieldMaps[mode]
	if r, read := cache.Load(structType); read {
		return r, r.err
	}

	r := cache.LoadOrStore(structType, readType(structType, mode))

	return r, r.err
}

// Lookup returns the field for a mapping key, and whether there is one.
//
// The key must match the name exactly, in every mode, as in go.yaml.in/yaml/v3 and encoding/json/v2.
// The result's At is nil for a type that embeds nothing.
func (r *Fields) Lookup(name string) (Flat, bool) {
	if r.flat == nil {
		if own, named := r.byRenderName[name]; named {
			return Flat{SF: own, Ord: own.Index}, true
		}
	} else if ff, named := r.flat[name]; named {
		return ff, true
	}

	return Flat{}, false
}

// Claims reports whether the type has a field for the key name.
func (r *Fields) Claims(name string) bool {
	_, ok := r.Lookup(name)

	return ok
}

// WritesPromoted reports whether the encoder writes the entry name of the embedded struct at index into the outer
// mapping.
//
// It returns false for a name that flat gives to a field under another index,
// because that field already writes the name.
// It also returns false for a name in dropped, for which the conflict rule selected no field.
// Writing either name would put a key in the document that a decode then ignores or rejects.
//
// It returns true for a name in neither map:
// a key that no struct field declares, such as one from the `,inline` map of an embedded struct.
func (r *Fields) WritesPromoted(name string, index int) bool {
	if ff, known := r.flat[name]; known {
		return len(ff.At) > 0 && ff.At[0] == index
	}
	_, gone := r.dropped[name]

	return !gone
}

// RenderNameOf returns the key name of the Go field called fieldName, in the type or in its embedded structs.
//
// A validator names a rejected field by its Go name, and the decoder finds the field's entry by its key name.
// ByGoName holds only the type's own fields, so RenderNameOf also reads flat for a promoted field.
func (r *Fields) RenderNameOf(fieldName string) (string, bool) {
	if sf, own := r.ByGoName[fieldName]; own && !sf.IsInline {
		return sf.RenderName, true
	}
	for _, ff := range r.flat {
		if ff.SF.FieldName == fieldName {
			return ff.SF.RenderName, true
		}
	}

	return "", false
}

func readType(structType reflect.Type, mode Mode) *Fields {
	fields, err := readStructFields(structType, mode)
	if err != nil {
		return &Fields{err: err}
	}

	r := &Fields{ByGoName: fields, byRenderName: make(map[string]*Info, len(fields))}
	for _, sf := range fields {
		if sf.IsInline {
			r.Inline = append(r.Inline, sf)

			continue
		}
		r.byRenderName[sf.RenderName] = sf
	}
	slices.SortFunc(r.Inline, func(a, b *Info) int { return a.Index - b.Index })
	if len(r.Inline) > 0 {
		f := &flattener{
			root:       structType,
			candidates: map[string][]flatCandidate{},
			onPath:     map[reflect.Type]bool{structType: true},
			mode:       mode,
		}
		if err := f.walk(structType, fields, r.Inline, nil); err != nil {
			return &Fields{err: err}
		}
		flat, dropped, err := f.resolve()
		if err != nil {
			return &Fields{err: err}
		}
		r.flat, r.dropped = flat, dropped
	}
	return r
}

// Flat describes the field that a key name selects.
//
// At is the index path of the field, SF its tag information, and Ord the number of its key name in the type, from 0.
//
// The decoders use Ord as a bit position:
// they set one bit for each field a mapping writes, so that a later "<<" does not overwrite it.
// The field's own Index cannot be the position, because two embedded structs can both have a field at index 0.
type Flat struct {
	At  []int
	SF  *Info
	Ord int
}

// flatCandidate describes one field that a key name could select, and the tag that gave the field its name.
// Its depth is the length of at.
type flatCandidate struct {
	at      []int
	sf      *Info
	namedBy tagSource
}

// flattener collects the candidate fields of each key name, through the embedded structs.
// walk adds the candidates, and resolve selects one field for each name.
type flattener struct {
	root       reflect.Type
	candidates map[string][]flatCandidate
	onPath     map[reflect.Type]bool
	mode       Mode
}

// walk records the fields of t as candidates, under the index path at, then walks the structs t inlines.
//
// It follows every path, so a type embedded in two branches adds its fields twice, and resolve finds the conflict.
// encoding/json walks such a type once and records each of its fields twice, which gives the same result.
//
// It must read each embedded type with readStructFields, and not with Of.
// Of calls walk, and the type being read is not in the cache yet,
// so two types embedding one another would never finish.
// onPath breaks that cycle: it holds the types from the root to t, and walk removes each one as it returns.
func (f *flattener) walk(t reflect.Type, fields InfoMap, inline []*Info, at []int) error {
	for _, sf := range fields {
		if sf.IsInline {
			continue
		}
		f.candidates[sf.RenderName] = append(f.candidates[sf.RenderName], flatCandidate{
			at:      append(append([]int{}, at...), sf.Index),
			sf:      sf,
			namedBy: sf.namedBy,
		})
	}

	for _, sf := range inline {
		embedded := t.Field(sf.Index).Type
		if embedded.Kind() == reflect.Pointer {
			embedded = embedded.Elem()
		}
		if embedded.Kind() != reflect.Struct || f.onPath[embedded] {
			continue
		}
		if InlineReadsItsOwnNode(t.Field(sf.Index).Type) {
			// The type decodes its own fields, so they are not candidates.
			continue
		}
		f.onPath[embedded] = true

		under, err := readStructFields(embedded, f.mode)
		if err != nil {
			return err
		}
		var deeper []*Info
		for _, sfe := range under {
			if sfe.IsInline {
				deeper = append(deeper, sfe)
			}
		}
		slices.SortFunc(deeper, func(a, b *Info) int { return a.Index - b.Index })
		if err := f.walk(embedded, under, deeper, append(at, sf.Index)); err != nil {
			return err
		}
		delete(f.onPath, embedded)
	}

	return nil
}

// resolve returns the field of each key name, and the names with no field, once walk has added every candidate.
//
// For a name with more than one candidate, it calls dominant.
// It calls dominant in sorted name order, so a type with two conflicts always fails on the same one.
func (f *flattener) resolve() (map[string]Flat, map[string]struct{}, error) {
	out := make(map[string]Flat, len(f.candidates))
	contested := make([]string, 0, len(f.candidates))
	for name, cs := range f.candidates {
		if len(cs) == 1 {
			out[name] = Flat{At: cs[0].at, SF: cs[0].sf}

			continue
		}
		contested = append(contested, name)
	}
	slices.Sort(contested)

	var dropped map[string]struct{}
	for _, name := range contested {
		won, err := f.dominant(name, f.candidates[name])
		if err != nil {
			return nil, nil, err
		}
		if won == nil {
			if dropped == nil {
				dropped = map[string]struct{}{}
			}
			dropped[name] = struct{}{}

			continue
		}
		out[name] = Flat{At: won.at, SF: won.sf}
	}

	// Number the names in sorted order, so that every read of the type gives the same numbers.
	numbered := make([]string, 0, len(out))
	for name := range out {
		numbered = append(numbered, name)
	}
	slices.Sort(numbered)
	for i, name := range numbered {
		ff := out[name]
		ff.Ord = i
		out[name] = ff
	}

	return out, dropped, nil
}

// dominant selects one of the candidate fields of name, or returns an error for the type.
//
// Two rules run before encoding/json's:
//
//   - go.yaml.in/yaml/v3 rejects a type where one name reaches two fields, so the default mode rejects it here.
//   - A contested name that a `yaml` tag wrote is an error in every mode.
//     Neither v3 nor encoding/json defines a type that mixes the two vocabularies,
//     and dominant rejects it instead of inventing an answer.
//
// encoding/json's rule then applies, in three clauses:
//
//   - the shallowest candidate wins;
//   - at equal depth, the candidate named by a tag wins, if exactly one is;
//   - otherwise the name reaches no field, and dominant returns nil.
func (f *flattener) dominant(name string, cs []flatCandidate) (*flatCandidate, error) {
	refused := fmt.Errorf("duplicated key %q in struct %s", name, f.root)
	if !f.mode.readsJSONTags() {
		return nil, refused
	}
	for _, c := range cs {
		if c.namedBy == nameFromYAML {
			return nil, refused
		}
	}

	shallowest := len(cs[0].at)
	for _, c := range cs[1:] {
		shallowest = min(shallowest, len(c.at))
	}

	var top, tagged []flatCandidate
	for _, c := range cs {
		if len(c.at) == shallowest {
			top = append(top, c)
			if c.namedBy != nameFromGo {
				tagged = append(tagged, c)
			}
		}
	}
	switch {
	case len(top) == 1:
		return &top[0], nil
	case len(tagged) == 1:
		return &tagged[0], nil
	default:
		return nil, nil
	}
}

// checkInlineTarget returns an error for a `,inline` field that go.yaml.in/yaml/v3 rejects:
// a field that is neither a struct nor a map, a map whose keys are not exactly string,
// and a second map in the same struct.
//
// inlineMaps counts the inline maps seen so far in structType, and checkInlineTarget increments it.
// Only one map can take the entries that match no field, because no rule could share them between two.
func checkInlineTarget(structType reflect.Type, field reflect.StructField, inlineMaps *int) error {
	switch inlineTargetOf(field.Type) {
	case inlinedStruct:
		return nil
	case inlinedMap:
		if field.Type.Key() != reflect.TypeFor[string]() {
			return fmt.Errorf("option ,inline needs a map with string keys in struct %s", structType)
		}
		*inlineMaps++
		if *inlineMaps > 1 {
			return fmt.Errorf("multiple ,inline maps in struct %s", structType)
		}

		return nil
	default:
		return fmt.Errorf(
			"option ,inline may only be used on a struct or map field: %s.%s is %s",
			structType, field.Name, field.Type,
		)
	}
}

func readStructFields(structType reflect.Type, mode Mode) (InfoMap, error) {
	fieldMap := InfoMap{}
	renderNameMap := map[string]struct{}{}
	inlineMaps := 0
	for i := range structType.NumField() {
		field := structType.Field(i)
		if Ignored(field, mode) {
			continue
		}
		sf, err := structField(field, i, mode)
		if err != nil {
			return nil, fmt.Errorf("%w of type %s", err, structType)
		}
		if sf.IsInline {
			if err := checkInlineTarget(structType, field, &inlineMaps); err != nil {
				return nil, err
			}
		}
		if _, exists := renderNameMap[sf.RenderName]; exists {
			return nil, fmt.Errorf("duplicated key %q in struct %s", sf.RenderName, structType)
		}
		fieldMap[sf.FieldName] = sf
		renderNameMap[sf.RenderName] = struct{}{}
	}
	return fieldMap, nil
}
