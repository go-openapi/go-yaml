// export by github.com/goplus/ixgo/cmd/qexp

package yaml

import (
	q "github.com/go-openapi/go-yaml"

	"reflect"

	"github.com/goplus/ixgo"
)

func init() {
	ixgo.RegisterPackage(&ixgo.Package{
		Name: "yaml",
		Path: "github.com/go-openapi/go-yaml",
		Deps: map[string]string{
			"github.com/go-openapi/go-yaml/codec": "codec",
		},
		Interfaces: map[string]reflect.Type{},
		NamedTypes: map[string]reflect.Type{},
		AliasTypes: map[string]reflect.Type{},
		Vars:       map[string]reflect.Value{},
		Funcs: map[string]reflect.Value{
			"FromJSON":  reflect.ValueOf(q.FromJSON),
			"Marshal":   reflect.ValueOf(q.Marshal),
			"ToJSON":    reflect.ValueOf(q.ToJSON),
			"Unmarshal": reflect.ValueOf(q.Unmarshal),
		},
		TypedConsts:   map[string]ixgo.TypedConst{},
		UntypedConsts: map[string]ixgo.UntypedConst{},
	})
}
