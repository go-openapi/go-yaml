// export by github.com/goplus/ixgo/cmd/qexp

package errors

import (
	"reflect"

	q "github.com/go-openapi/go-yaml/errors"

	"github.com/goplus/ixgo"
)

func init() {
	ixgo.RegisterPackage(&ixgo.Package{
		Name: "errors",
		Path: "github.com/go-openapi/go-yaml/errors",
		Deps: map[string]string{
			"errors":                            "errors",
			"fmt":                               "fmt",
			"github.com/go-openapi/go-yaml/ast": "ast",
			"github.com/go-openapi/go-yaml/internal/excerpt": "excerpt",
			"github.com/go-openapi/go-yaml/internal/nocopy":  "nocopy",
			"github.com/go-openapi/go-yaml/token":            "token",
			"reflect":                                        "reflect",
		},
		Interfaces: map[string]reflect.Type{},
		NamedTypes: map[string]reflect.Type{
			"Error":  reflect.TypeFor[q.Error](),
			"Source": reflect.TypeFor[q.Source](),
		},
		AliasTypes: map[string]reflect.Type{},
		Vars: map[string]reflect.Value{
			"ErrDecodeRequiredPointerType":  reflect.ValueOf(&q.ErrDecodeRequiredPointerType),
			"ErrDocumentTooLarge":           reflect.ValueOf(&q.ErrDocumentTooLarge),
			"ErrDuplicateKey":               reflect.ValueOf(&q.ErrDuplicateKey),
			"ErrExceededMaxDepth":           reflect.ValueOf(&q.ErrExceededMaxDepth),
			"ErrExcessiveAliasing":          reflect.ValueOf(&q.ErrExcessiveAliasing),
			"ErrInvalidCommentMapValue":     reflect.ValueOf(&q.ErrInvalidCommentMapValue),
			"ErrMultipleDocuments":          reflect.ValueOf(&q.ErrMultipleDocuments),
			"ErrNotAJSONObject":             reflect.ValueOf(&q.ErrNotAJSONObject),
			"ErrNotJSON":                    reflect.ValueOf(&q.ErrNotJSON),
			"ErrNotJSONSyntax":              reflect.ValueOf(&q.ErrNotJSONSyntax),
			"ErrOverflow":                   reflect.ValueOf(&q.ErrOverflow),
			"ErrRecursiveAlias":             reflect.ValueOf(&q.ErrRecursiveAlias),
			"ErrSyntax":                     reflect.ValueOf(&q.ErrSyntax),
			"ErrTypeMismatch":               reflect.ValueOf(&q.ErrTypeMismatch),
			"ErrUnexpectedNodeType":         reflect.ValueOf(&q.ErrUnexpectedNodeType),
			"ErrUnhashableKey":              reflect.ValueOf(&q.ErrUnhashableKey),
			"ErrUnknownAnchor":              reflect.ValueOf(&q.ErrUnknownAnchor),
			"ErrUnknownCommentPositionType": reflect.ValueOf(&q.ErrUnknownCommentPositionType),
			"ErrUnknownField":               reflect.ValueOf(&q.ErrUnknownField),
			"ErrUnmarshaler":                reflect.ValueOf(&q.ErrUnmarshaler),
			"ErrValidation":                 reflect.ValueOf(&q.ErrValidation),
		},
		Funcs: map[string]reflect.Value{
			"FormatError":           reflect.ValueOf(q.FormatError),
			"FormatErrorAtToken":    reflect.ValueOf(q.FormatErrorAtToken),
			"NewDuplicateKey":       reflect.ValueOf(q.NewDuplicateKey),
			"NewDuplicateKeyOf":     reflect.ValueOf(q.NewDuplicateKeyOf),
			"NewExceededMaxDepth":   reflect.ValueOf(q.NewExceededMaxDepth),
			"NewExcessiveAliasText": reflect.ValueOf(q.NewExcessiveAliasText),
			"NewExcessiveAliasing":  reflect.ValueOf(q.NewExcessiveAliasing),
			"NewExcessiveMerging":   reflect.ValueOf(q.NewExcessiveMerging),
			"NewNotJSON":            reflect.ValueOf(q.NewNotJSON),
			"NewNotJSONSyntax":      reflect.ValueOf(q.NewNotJSONSyntax),
			"NewOverflow":           reflect.ValueOf(q.NewOverflow),
			"NewRecursiveAlias":     reflect.ValueOf(q.NewRecursiveAlias),
			"NewSyntax":             reflect.ValueOf(q.NewSyntax),
			"NewTypeMismatch":       reflect.ValueOf(q.NewTypeMismatch),
			"NewUnexpectedNodeType": reflect.ValueOf(q.NewUnexpectedNodeType),
			"NewUnhashableKey":      reflect.ValueOf(q.NewUnhashableKey),
			"NewUnknownAnchor":      reflect.ValueOf(q.NewUnknownAnchor),
			"NewUnknownField":       reflect.ValueOf(q.NewUnknownField),
			"NewUnmarshaler":        reflect.ValueOf(q.NewUnmarshaler),
			"NewUnnamedKey":         reflect.ValueOf(q.NewUnnamedKey),
			"NewValidation":         reflect.ValueOf(q.NewValidation),
			"WithSource":            reflect.ValueOf(q.WithSource),
		},
		TypedConsts:   map[string]ixgo.TypedConst{},
		UntypedConsts: map[string]ixgo.UntypedConst{},
	})
}
