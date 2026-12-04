// export by github.com/goplus/ixgo/cmd/qexp

package colorize

import (
	q "github.com/go-openapi/go-yaml/transform/colorize"

	"reflect"

	"github.com/goplus/ixgo"
)

func init() {
	ixgo.RegisterPackage(&ixgo.Package{
		Name: "colorize",
		Path: "github.com/go-openapi/go-yaml/transform/colorize",
		Deps: map[string]string{
			"github.com/go-openapi/go-yaml/ast":   "ast",
			"github.com/go-openapi/go-yaml/token": "token",
			"io":                                  "io",
		},
		Interfaces: map[string]reflect.Type{},
		NamedTypes: map[string]reflect.Type{
			"Style": reflect.TypeOf((*q.Style)(nil)).Elem(),
			"Theme": reflect.TypeOf((*q.Theme)(nil)).Elem(),
		},
		AliasTypes: map[string]reflect.Type{},
		Vars:       map[string]reflect.Value{},
		Funcs: map[string]reflect.Value{
			"Default": reflect.ValueOf(q.Default),
			"New":     reflect.ValueOf(q.New),
		},
		TypedConsts:   map[string]ixgo.TypedConst{},
		UntypedConsts: map[string]ixgo.UntypedConst{},
	})
}
