// export by github.com/goplus/ixgo/cmd/qexp

package transform

import (
	"go/constant"
	"reflect"

	q "github.com/go-openapi/go-yaml/transform"

	"github.com/goplus/ixgo"
)

func init() {
	ixgo.RegisterPackage(&ixgo.Package{
		Name: "transform",
		Path: "github.com/go-openapi/go-yaml/transform",
		Deps: map[string]string{
			"bytes":                             "bytes",
			"errors":                            "errors",
			"fmt":                               "fmt",
			"github.com/go-openapi/go-yaml/ast": "ast",
			"github.com/go-openapi/go-yaml/internal/parserpool": "parserpool",
			"github.com/go-openapi/go-yaml/parser":              "parser",
			"github.com/go-openapi/go-yaml/token":               "token",
			"io":                                                "io",
			"math":                                              "math",
			"slices":                                            "slices",
			"strconv":                                           "strconv",
			"strings":                                           "strings",
		},
		Interfaces: map[string]reflect.Type{
			"Flusher":     reflect.TypeFor[q.Flusher](),
			"Transformer": reflect.TypeFor[q.Transformer](),
		},
		NamedTypes: map[string]reflect.Type{
			"Func":    reflect.TypeFor[q.Func](),
			"Option":  reflect.TypeFor[q.Option](),
			"Piece":   reflect.TypeFor[q.Piece](),
			"Quote":   reflect.TypeFor[q.Quote](),
			"Rewrite": reflect.TypeFor[q.Rewrite](),
			"Role":    reflect.TypeFor[q.Role](),
		},
		AliasTypes: map[string]reflect.Type{},
		Vars:       map[string]reflect.Value{},
		Funcs: map[string]reflect.Value{
			"CanonicalScalars":  reflect.ValueOf(q.CanonicalScalars),
			"Copy":              reflect.ValueOf(q.Copy),
			"Normalize":         reflect.ValueOf(q.Normalize),
			"QuoteStyle":        reflect.ValueOf(q.QuoteStyle),
			"StripComments":     reflect.ValueOf(q.StripComments),
			"Walk":              reflect.ValueOf(q.Walk),
			"WithNodePaths":     reflect.ValueOf(q.WithNodePaths),
			"WithParserOptions": reflect.ValueOf(q.WithParserOptions),
			"WithYAMLVersion":   reflect.ValueOf(q.WithYAMLVersion),
		},
		TypedConsts: map[string]ixgo.TypedConst{
			"DoubleQuote":   {Typ: reflect.TypeOf(q.DoubleQuote), Value: constant.MakeInt64(int64(q.DoubleQuote))},
			"RoleAlias":     {Typ: reflect.TypeOf(q.RoleAlias), Value: constant.MakeInt64(int64(q.RoleAlias))},
			"RoleAnchor":    {Typ: reflect.TypeOf(q.RoleAnchor), Value: constant.MakeInt64(int64(q.RoleAnchor))},
			"RoleComment":   {Typ: reflect.TypeOf(q.RoleComment), Value: constant.MakeInt64(int64(q.RoleComment))},
			"RoleDirective": {Typ: reflect.TypeOf(q.RoleDirective), Value: constant.MakeInt64(int64(q.RoleDirective))},
			"RoleFill":      {Typ: reflect.TypeOf(q.RoleFill), Value: constant.MakeInt64(int64(q.RoleFill))},
			"RoleIndicator": {Typ: reflect.TypeOf(q.RoleIndicator), Value: constant.MakeInt64(int64(q.RoleIndicator))},
			"RoleKey":       {Typ: reflect.TypeOf(q.RoleKey), Value: constant.MakeInt64(int64(q.RoleKey))},
			"RoleMarker":    {Typ: reflect.TypeOf(q.RoleMarker), Value: constant.MakeInt64(int64(q.RoleMarker))},
			"RoleTag":       {Typ: reflect.TypeOf(q.RoleTag), Value: constant.MakeInt64(int64(q.RoleTag))},
			"RoleText":      {Typ: reflect.TypeOf(q.RoleText), Value: constant.MakeInt64(int64(q.RoleText))},
			"RoleValue":     {Typ: reflect.TypeOf(q.RoleValue), Value: constant.MakeInt64(int64(q.RoleValue))},
			"SingleQuote":   {Typ: reflect.TypeOf(q.SingleQuote), Value: constant.MakeInt64(int64(q.SingleQuote))},
		},
		UntypedConsts: map[string]ixgo.UntypedConst{},
	})
}
