// export by github.com/goplus/ixgo/cmd/qexp

package expressions

import (
	q "github.com/go-openapi/go-yaml/expressions"

	"reflect"

	"github.com/goplus/ixgo"
)

func init() {
	ixgo.RegisterPackage(&ixgo.Package{
		Name: "expressions",
		Path: "github.com/go-openapi/go-yaml/expressions",
		Deps: map[string]string{
			"bytes":                                           "bytes",
			"github.com/go-openapi/go-yaml/ast":               "ast",
			"github.com/go-openapi/go-yaml/codec":             "codec",
			"github.com/go-openapi/go-yaml/internal/yamlpath": "yamlpath",
			"io": "io",
		},
		Interfaces: map[string]reflect.Type{},
		NamedTypes: map[string]reflect.Type{
			"Path":        reflect.TypeOf((*q.Path)(nil)).Elem(),
			"PathBuilder": reflect.TypeOf((*q.PathBuilder)(nil)).Elem(),
		},
		AliasTypes: map[string]reflect.Type{},
		Vars: map[string]reflect.Value{
			"ErrInvalidPath":       reflect.ValueOf(&q.ErrInvalidPath),
			"ErrInvalidPathString": reflect.ValueOf(&q.ErrInvalidPathString),
			"ErrInvalidQuery":      reflect.ValueOf(&q.ErrInvalidQuery),
			"ErrNotFoundNode":      reflect.ValueOf(&q.ErrNotFoundNode),
		},
		Funcs: map[string]reflect.Value{
			"PathString": reflect.ValueOf(q.PathString),
		},
		TypedConsts:   map[string]ixgo.TypedConst{},
		UntypedConsts: map[string]ixgo.UntypedConst{},
	})
}
