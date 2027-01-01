// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"reflect"
	"strings"

	"github.com/go-openapi/go-yaml/codec/internal/structfields"
	"github.com/go-openapi/go-yaml/token"
)

// structPlan lists the fields encodeStruct writes for one struct type and one [structfields.Mode], in field order.
//
// planOf builds the plan once per type,
// so that encodeStruct does not read each field's tag,
// find the field by name with reflect.Value.FieldByName and look up its Info for every value.
type structPlan struct {
	fields *structfields.Fields
	write  []fieldPlan
	// inlineAnchor records an inline field tagged as an anchor, which anchors the whole mapping. A streamed encode
	// builds such a struct whole.
	inlineAnchor bool
}

// fieldPlan describes one field for encodeStruct to write.
type fieldPlan struct {
	// index is the field's position in the struct, for reflect.Value.Field.
	index int
	info  *structfields.Info
	// plainKey records that the field's name needs no quotes under any option but [JSON]: it holds none of the
	// characters isNeedQuoted checks in a flow collection or for a literal block, and token.IsNeedQuoted passes it.
	plainKey bool
	// streamed records a field that a streamed encode can write without checking its encoded value:
	// no alias name, no anchor, not inline, not flow, and no `json` tag carrying `,string` or `,omitempty`.
	// The encode writes the field's key and streams its value, and runs structField for any other field.
	// streamStruct also runs structField for a field with a `json` tag under the OmitEmpty option,
	// which the plan does not record.
	streamed bool
}

// structPlans caches structPlan by type, one cache per [structfields.Mode], as [structfields.Of] caches the fields.
var structPlans [structfields.ModeCount]structfields.Cache[*structPlan]

// planOf returns the plan of structType under mode, and builds it on first use.
// It returns the error of [structfields.Of] for a type with invalid tags, and caches no plan for it.
func planOf(structType reflect.Type, mode structfields.Mode) (*structPlan, error) {
	if plan, ok := structPlans[mode].Load(structType); ok {
		return plan, nil
	}

	fields, err := structfields.Of(structType, mode)
	if err != nil {
		return nil, err
	}
	plan := &structPlan{fields: fields}
	for i := range structType.NumField() {
		field := structType.Field(i)
		if structfields.Ignored(field, mode) {
			continue
		}
		info := fields.ByGoName[field.Name]
		plan.write = append(plan.write, fieldPlan{
			index:    i,
			info:     info,
			plainKey: !token.IsNeedQuoted(info.RenderName) && !strings.ContainsAny(info.RenderName, "]},'\"\n:"),
			streamed: info.AliasName == "" && info.AnchorName == "" && !info.IsAutoAnchor &&
				!info.IsInline && !info.IsFlow && !info.IsString && !info.OmitsEmptyEncoded(false),
		})
		plan.inlineAnchor = plan.inlineAnchor || (info.IsInline && info.IsAutoAnchor)
	}

	return structPlans[mode].LoadOrStore(structType, plan), nil
}
