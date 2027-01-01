// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codecutils

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/token"
)

// CastToFloatValue converts the value a "!!float" node decoded to a float64.
//
// A *big.Float or a string that float64 cannot hold keeps its width. A value of any other type converts to 0.
func CastToFloatValue(v any) any {
	switch vv := v.(type) {
	case int:
		return float64(vv)
	case int8:
		return float64(vv)
	case int16:
		return float64(vv)
	case int32:
		return float64(vv)
	case int64:
		return float64(vv)
	case uint:
		return float64(vv)
	case uint8:
		return float64(vv)
	case uint16:
		return float64(vv)
	case uint32:
		return float64(vv)
	case uint64:
		return float64(vv)
	case float32:
		return float64(vv)
	case float64:
		return vv
	case *big.Int:
		f, _ := new(big.Float).SetInt(vv).Float64()

		return f
	case *big.Float:
		if f, exact := floatOf(vv); exact {
			return f
		}

		// The number is outside float64's range, so keep the *big.Float.
		// A float64 would give +Inf for "!!float 1e+310", and zero for "!!float 1e-400".
		// The codec's taggedInteger keeps a *big.Int the same way, and so does the same number without a tag.
		return vv
	case string:
		// The resolver may have left the node under "!!float" as a string:
		// under a "%YAML 1.1" directive, "1e-330" is a string, because 1.1 requires a "." in the exponent form.
		f, err := strconv.ParseFloat(vv, 64)
		if err == nil && (f != 0 || spellsZero(vv)) {
			return f
		}
		// The text is outside float64's range.
		// strconv returns ErrRange and an infinity for an overflow, but a plain zero and no error for an underflow.
		// token.ParseBigFloat reads the digits, and handles both.
		if b, ok := token.ParseBigFloat(vv, token.ScalarType(vv, token.Schema12)); ok {
			return b
		}

		return f
	}
	return 0
}

// spellsZero reports whether text writes the number zero, and not a number too small for a float64.
// strconv.ParseFloat returns zero and no error for both.
func spellsZero(text string) bool {
	for _, r := range text {
		if r >= '1' && r <= '9' {
			return false
		}
	}

	return true
}

// floatOf converts v to a float64.
// It returns false when float64 cannot hold the number, which would give an infinity or a zero.
func floatOf(v *big.Float) (float64, bool) {
	f, _ := v.Float64()
	if math.IsInf(f, 0) && !v.IsInf() {
		return 0, false
	}
	if f == 0 && v.Sign() != 0 {
		return 0, false
	}

	return f, true
}

// IsPointer reports whether rv holds a pointer a decode can write through.
// It returns false for the invalid Value of a nil target, whose type reflect cannot read without a panic.
func IsPointer(rv reflect.Value) bool {
	return rv.IsValid() && rv.Kind() == reflect.Pointer
}

// HashableKey reports whether a decoded key can be a Go map key.
//
// It calls reflect.Type.Comparable.
// Do not switch on the kind:
// Go cannot hash a slice, a map or a func, nor a struct or an array that holds one,
// and the kind of such a struct is only "struct".
// A MapSlice is one.
// Under UseOrderedMap, a mapping used as a key is a MapSlice, and comparing two of them panics.
func HashableKey(key any) bool {
	if key == nil {
		return true
	}

	return reflect.TypeOf(key).Comparable()
}

// NumberKey returns the kind and the canonical name of a Go number as a YAML key, and whether v is a number.
//
// The parser gives the same names to the same numbers in a document:
// [token.KeyNameOfFloat] and [token.KeyNameOfBigFloat] for a float, and the decimal digits for an integer.
func NumberKey(v any) (token.KeyKind, string, bool) {
	switch n := v.(type) {
	case *big.Int:
		if n == nil {
			return token.KeyOther, "", false
		}

		return token.KeyInt, n.String(), true
	case *big.Float:
		if n == nil {
			return token.KeyOther, "", false
		}

		return token.KeyFloat, token.KeyNameOfBigFloat(n), true
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return token.KeyInt, strconv.FormatInt(rv.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return token.KeyInt, strconv.FormatUint(rv.Uint(), 10), true
	case reflect.Float32:
		return token.KeyFloat, token.KeyNameOfFloat(rv.Float(), 32), true
	case reflect.Float64:
		return token.KeyFloat, token.KeyNameOfFloat(rv.Float(), 64), true
	default:
		return token.KeyOther, "", false
	}
}

// ByteArray reports whether t is an array of bytes, which can receive a "!!binary" as a byte slice does.
func ByteArray(t reflect.Type) bool {
	return t.Kind() == reflect.Array && t.Elem().Kind() == reflect.Uint8
}

// CopyIntoByteArray copies b into a byte array.
// It returns an error, and writes nothing, when their lengths differ.
func CopyIntoByteArray(dst reflect.Value, b []byte, src ast.Node) error {
	if len(b) != dst.Len() {
		return yamlerrors.NewSyntax(
			fmt.Sprintf("a %d byte array cannot hold the %d bytes this !!binary carries", dst.Len(), len(b)),
			src.GetToken(),
		)
	}
	reflect.Copy(dst, reflect.ValueOf(b))

	return nil
}

// ByteSlice reports whether t is a slice type a []byte converts to.
// It returns false for a []MyByte, because Go converts between slice types only when the element types are identical.
func ByteSlice(t reflect.Type) bool {
	return t.Kind() == reflect.Slice && reflect.TypeFor[[]byte]().ConvertibleTo(t)
}

// IsBigNumber reports whether v holds a number wider than a native type.
func IsBigNumber(v reflect.Value) bool {
	switch v.Interface().(type) {
	case *big.Int, *big.Float:
		return true
	default:
		return false
	}
}

// IsFloatKind reports whether k is float32 or float64.
func IsFloatKind(k reflect.Kind) bool { return k == reflect.Float32 || k == reflect.Float64 }

// ConvertBigNumber converts v, a [big.Int] or a [big.Float], to a float or a string type.
//
// A float destination gets the nearest float64.
// ConvertBigNumber returns false when that float64 is an infinity, or a zero for a number that is not zero:
// a document holding 1e400 then gives an error, and not a field holding +Inf.
// Decode into a *big.Int or a *big.Float to get the exact number.
//
// A document can still write an infinity.
// ".inf" resolves to an ast.InfinityNode, which holds a float64 and never reaches this function.
//
// A string destination gets the digits.
// ConvertBigNumber returns false for any other type, and the codec's convertValue then returns a type mismatch.
func ConvertBigNumber(v reflect.Value, typ reflect.Type) (reflect.Value, bool) {
	var (
		f    float64
		text string
	)
	switch n := v.Interface().(type) {
	case *big.Int:
		f, _ = new(big.Float).SetInt(n).Float64()
		text = n.String()
	case *big.Float:
		f, _ = n.Float64()
		text = n.Text('g', -1)
	default:
		return reflect.Value{}, false
	}

	switch typ.Kind() {
	case reflect.Float32, reflect.Float64:
		if outOfFloatRange(f, text) {
			return reflect.Value{}, false
		}

		return reflect.ValueOf(f).Convert(typ), true
	case reflect.String:
		return reflect.ValueOf(text).Convert(typ), true
	default:
		return reflect.Value{}, false
	}
}

// outOfFloatRange reports whether f, the float64 nearest to the finite number in text, is an infinity,
// or a zero for a number that is not zero.
func outOfFloatRange(f float64, text string) bool {
	if math.IsInf(f, 0) {
		return true
	}

	return f == 0 && strings.ContainsFunc(text, func(r rune) bool {
		return r >= '1' && r <= '9'
	})
}

// ConvertToKind converts v to typ, a type that is not a string kind.
//
// A string converts to a float kind when strconv.ParseFloat accepts it,
// so a quoted "1e3" fills a float field. The result has typ itself, so a
// named float type such as `type Ratio float64` is filled as well.
func ConvertToKind(v reflect.Value, typ reflect.Type, src ast.Node) (reflect.Value, error) {
	if v.Type().ConvertibleTo(typ) {
		return v.Convert(typ), nil
	}
	if IsFloatKind(typ.Kind()) && v.Kind() == reflect.String {
		if f, err := strconv.ParseFloat(v.String(), 64); err == nil {
			return reflect.ValueOf(f).Convert(typ), nil
		}
	}

	return reflect.Zero(typ), yamlerrors.NewTypeMismatch(typ, v.Type(), src.GetToken())
}

// CastToAssignableValue returns value in a form assignable to the type target:
// value itself, or a pointer to it, with up to five levels of pointers.
// Otherwise, it returns a type mismatch at src.
// Under ShareAliases, an alias reuses its anchor's value through it.
func CastToAssignableValue(value reflect.Value, target reflect.Type, src ast.Node) (reflect.Value, error) {
	if target.Kind() != reflect.Pointer {
		if !value.Type().AssignableTo(target) {
			return reflect.Value{}, yamlerrors.NewTypeMismatch(target, value.Type(), src.GetToken())
		}
		return value, nil
	}

	const maxAddrCount = 5

	for range maxAddrCount {
		if value.Type().AssignableTo(target) {
			break
		}
		if !value.CanAddr() {
			break
		}
		value = value.Addr()
	}
	if !value.Type().AssignableTo(target) {
		return reflect.Value{}, yamlerrors.NewTypeMismatch(target, value.Type(), src.GetToken())
	}
	return value, nil
}

// SetDecoded writes v, a value from the codec's Decoder.createDecodedNewValue, into dst.
// An invalid v means that nothing was decoded, and dst keeps its value.
func SetDecoded(dst, v reflect.Value) {
	if v.IsValid() {
		dst.Set(v)
	}
}

// ReadAll returns everything r holds.
// It does not copy the content of a reader backed by a slice.
//
// Unmarshal wraps the caller's slice in a bytes.Buffer, and the parser keeps slices of its input,
// so passing it the caller's own bytes saves every copy of the document.
//
// ReadAll reads any other reader into a buffer that grows by doubling,
// so the slice it returns may have spare capacity, which the tree keeps alive.
// Trimming it would cost the copy that ReadAll avoids.
func ReadAll(r io.Reader) ([]byte, error) {
	switch b := r.(type) {
	case *bytes.Buffer:
		return b.Bytes(), nil
	case *bytes.Reader:
		src := make([]byte, b.Len())
		if _, err := io.ReadFull(b, src); err != nil {
			return nil, err
		}

		return src, nil
	}

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// DynamicTypeOf returns the type of the value inside an interface, or v's own type when v is not an interface.
// An error about a map[any]any uses it to name the type of a key.
func DynamicTypeOf(v reflect.Value) reflect.Type {
	if v.Kind() == reflect.Interface && !v.IsNil() {
		return v.Elem().Type()
	}

	return v.Type()
}

// AppendPointerToken appends one segment of a JSON pointer to dst,
// and escapes "~" and "/", as RFC 6901 section 3 requires.
func AppendPointerToken(dst []byte, s string) []byte {
	if !strings.ContainsAny(s, "~/") {
		return append(dst, s...)
	}
	for i := range len(s) {
		switch s[i] {
		case '~':
			dst = append(dst, '~', '0')
		case '/':
			dst = append(dst, '~', '1')
		default:
			dst = append(dst, s[i])
		}
	}

	return dst
}

// NamesOrderedMap reports whether uri is the "!!omap" tag, whatever handle the document writes it with.
func NamesOrderedMap(uri string) bool {
	keyword, ok := token.ReservedTagOf(uri)

	return ok && keyword == token.OrderedMapTag
}

// NamesScalarType reports whether uri is one of the reserved tags that fix a scalar's type:
// "!!str", "!!int", "!!float", "!!bool", "!!null", "!!binary" or "!!timestamp".
func NamesScalarType(uri string) bool {
	keyword, ok := token.ReservedTagOf(uri)
	if !ok {
		return false
	}

	switch keyword {
	case token.StringTag, token.IntegerTag, token.FloatTag, token.BooleanTag,
		token.NullTag, token.BinaryTag, token.TimestampTag:
		return true
	default:
		return false
	}
}

// CustomArg returns v as the T a custom (un)marshaler was registered for.
//
// The custom (un)marshaler maps are keyed by the reflect.Type of T,
// and looked up by the type of the value, so v is always a T.
func CustomArg[T any](v any) T {
	return v.(T) //nolint:forcetypeassert // the maps are keyed by T's type and looked up by v's
}

// UnusableKey returns the error for a key that a Go map cannot hold.
func UnusableKey(key any) error {
	return fmt.Errorf("cannot use %T as a key: %w", key, yamlerrors.ErrUnhashableKey)
}

// SetZero sets dst to the zero value of its type.
// It does nothing when dst is invalid or cannot be set.
func SetZero(dst reflect.Value) {
	if dst.IsValid() && dst.CanSet() {
		dst.Set(reflect.Zero(dst.Type()))
	}
}

// HoldsAnything reports whether v is an interface with no methods, which can hold any decoded value.
func HoldsAnything(v reflect.Value) bool {
	return v.Kind() == reflect.Interface && v.Type().NumMethod() == 0
}

// PointedKind returns the kind of the type t points to, through any number of pointers.
func PointedKind(t reflect.Type) reflect.Kind {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t.Kind()
}

// FieldAt returns the field of v at an index path through embedded structs, and allocates the nil pointers on the way.
// A document can write to a field behind a nil embedded pointer,
// where reflect.Value.FieldByIndex panics and FieldByIndexErr returns an error.
//
// It returns false when a pointer on the way cannot be set, or does not point to a struct.
func FieldAt(v reflect.Value, at []int) (reflect.Value, bool) {
	for i, step := range at {
		if i > 0 {
			for v.Kind() == reflect.Pointer {
				if v.IsNil() {
					if !v.CanSet() {
						return reflect.Value{}, false
					}
					v.Set(reflect.New(v.Type().Elem()))
				}
				v = v.Elem()
			}
			if v.Kind() != reflect.Struct {
				return reflect.Value{}, false
			}
		}
		v = v.Field(step)
	}

	return v, true
}

// IsMapValue reports whether v is a mapping the walk built.
func IsMapValue(v any) bool {
	switch v.(type) {
	case map[string]any, map[any]any:
		return true
	default:
		return false
	}
}
