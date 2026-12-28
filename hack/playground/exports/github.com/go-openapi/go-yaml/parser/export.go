// export by github.com/goplus/ixgo/cmd/qexp

package parser

import (
	"go/constant"
	"reflect"

	q "github.com/go-openapi/go-yaml/parser"

	"github.com/goplus/ixgo"
)

func init() {
	ixgo.RegisterPackage(&ixgo.Package{
		Name: "parser",
		Path: "github.com/go-openapi/go-yaml/parser",
		Deps: map[string]string{
			"errors":                               "errors",
			"fmt":                                  "fmt",
			"github.com/go-openapi/go-yaml/ast":    "ast",
			"github.com/go-openapi/go-yaml/errors": "errors",
			"github.com/go-openapi/go-yaml/internal/nocopy":       "nocopy",
			"github.com/go-openapi/go-yaml/internal/probe":        "probe",
			"github.com/go-openapi/go-yaml/internal/scanner":      "scanner",
			"github.com/go-openapi/go-yaml/internal/tokenarena":   "tokenarena",
			"github.com/go-openapi/go-yaml/parser/internal/arena": "arena",
			"github.com/go-openapi/go-yaml/parser/internal/group": "group",
			"github.com/go-openapi/go-yaml/parser/internal/key":   "key",
			"github.com/go-openapi/go-yaml/token":                 "token",
			"slices":                                              "slices",
			"strings":                                             "strings",
		},
		Interfaces: map[string]reflect.Type{
			"Closing":         reflect.TypeFor[q.Closing](),
			"Cursor":          reflect.TypeFor[q.Cursor](),
			"DocumentVisitor": reflect.TypeFor[q.DocumentVisitor](),
			"Visitor":         reflect.TypeFor[q.Visitor](),
		},
		NamedTypes: map[string]reflect.Type{
			"Kind":        reflect.TypeFor[q.Kind](),
			"Option":      reflect.TypeFor[q.Option](),
			"Parser":      reflect.TypeFor[q.Parser](),
			"YAMLVersion": reflect.TypeFor[q.YAMLVersion](),
		},
		AliasTypes: map[string]reflect.Type{},
		Vars: map[string]reflect.Value{
			"ErrKeepNode":     reflect.ValueOf(&q.ErrKeepNode),
			"ErrParserReused": reflect.ValueOf(&q.ErrParserReused),
			"ErrSkipNode":     reflect.ValueOf(&q.ErrSkipNode),
			"ErrStopWalk":     reflect.ValueOf(&q.ErrStopWalk),
		},
		Funcs: map[string]reflect.Value{
			"New":                      reflect.ValueOf(q.New),
			"ParseBytes":               reflect.ValueOf(q.ParseBytes),
			"WithAllowDuplicateMapKey": reflect.ValueOf(q.WithAllowDuplicateMapKey),
			"WithAnchors":              reflect.ValueOf(q.WithAnchors),
			"WithChunkSize":            reflect.ValueOf(q.WithChunkSize),
			"WithComments":             reflect.ValueOf(q.WithComments),
			"WithFirstLine":            reflect.ValueOf(q.WithFirstLine),
			"WithJSONCompatible":       reflect.ValueOf(q.WithJSONCompatible),
			"WithJSONSyntax":           reflect.ValueOf(q.WithJSONSyntax),
			"WithLaxIndent":            reflect.ValueOf(q.WithLaxIndent),
			"WithLaxTags":              reflect.ValueOf(q.WithLaxTags),
			"WithMergeKeys":            reflect.ValueOf(q.WithMergeKeys),
			"WithNodePaths":            reflect.ValueOf(q.WithNodePaths),
			"WithOmitNodePaths":        reflect.ValueOf(q.WithOmitNodePaths),
			"WithOnComplete":           reflect.ValueOf(q.WithOnComplete),
			"WithTokens":               reflect.ValueOf(q.WithTokens),
			"WithYAMLVersion":          reflect.ValueOf(q.WithYAMLVersion),
		},
		TypedConsts: map[string]ixgo.TypedConst{
			"KindAnchor":   {Typ: reflect.TypeOf(q.KindAnchor), Value: constant.MakeInt64(int64(q.KindAnchor))},
			"KindKey":      {Typ: reflect.TypeOf(q.KindKey), Value: constant.MakeInt64(int64(q.KindKey))},
			"KindMapping":  {Typ: reflect.TypeOf(q.KindMapping), Value: constant.MakeInt64(int64(q.KindMapping))},
			"KindNone":     {Typ: reflect.TypeOf(q.KindNone), Value: constant.MakeInt64(int64(q.KindNone))},
			"KindSequence": {Typ: reflect.TypeOf(q.KindSequence), Value: constant.MakeInt64(int64(q.KindSequence))},
			"KindTag":      {Typ: reflect.TypeOf(q.KindTag), Value: constant.MakeInt64(int64(q.KindTag))},
			"YAML10":       {Typ: reflect.TypeOf(q.YAML10), Value: constant.MakeString(string(q.YAML10))},
			"YAML11":       {Typ: reflect.TypeOf(q.YAML11), Value: constant.MakeString(string(q.YAML11))},
			"YAML12":       {Typ: reflect.TypeOf(q.YAML12), Value: constant.MakeString(string(q.YAML12))},
			"YAML13":       {Typ: reflect.TypeOf(q.YAML13), Value: constant.MakeString(string(q.YAML13))},
		},
		UntypedConsts: map[string]ixgo.UntypedConst{},
	})
}
