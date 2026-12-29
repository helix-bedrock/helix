// Package nbtnum reads numbers and lists out of NBT that was decoded without a type, whatever
// kind of number they were saved as.
//
// API: internal (a small helper of the engine).
package nbtnum

import (
	"reflect"
)

// Int reads any NBT whole number that is known to be small.
func Int(v any) int32 {
	return int32(Long(v)) //nolint:gosec // item data values are small
}

// Long reads any NBT whole number, 0 for anything else.
func Long(v any) int64 {
	switch n := v.(type) {
	case uint8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	}
	return 0
}

// Ints reads an NBT list of whole numbers: one read from a save is a []int32, one built in memory
// may be a []any. The result may be v itself.
func Ints(v any) []int32 {
	switch l := v.(type) {
	case []int32:
		return l
	case []any:
		out := make([]int32, 0, len(l))
		for _, x := range l {
			out = append(out, Int(x))
		}
		return out
	}
	return nil
}

// IntAt is an int tag of m, and whether it is there.
func IntAt(m map[string]any, key string) (int32, bool) {
	v, ok := m[key].(int32)
	return v, ok
}

// Float reads an NBT float.
func Float(v any) float32 {
	switch n := v.(type) {
	case float32:
		return n
	case float64:
		return float32(n)
	}
	return float32(Int(v))
}

// Floats reads an NBT list of numbers.
func Floats(v any) []float32 {
	switch l := v.(type) {
	case []float32:
		return l
	case []int32:
		out := make([]float32, 0, len(l))
		for _, x := range l {
			out = append(out, float32(x))
		}
		return out
	case []any:
		out := make([]float32, 0, len(l))
		for _, x := range l {
			out = append(out, Float(x))
		}
		return out
	}
	return nil
}

// OnlyFloats reads an NBT list of floats, false for anything else.
func OnlyFloats(v any) ([]float32, bool) {
	switch l := v.(type) {
	case []float32:
		return l, true
	case []any:
		out := make([]float32, 0, len(l))
		for _, x := range l {
			f, ok := x.(float32)
			if !ok {
				return nil, false
			}
			out = append(out, f)
		}
		return out, true
	}
	return nil, false
}

// Bytes is b as the array NBT writes as a byte array.
func Bytes(b []byte) any {
	a := reflect.New(reflect.ArrayOf(len(b), reflect.TypeFor[byte]())).Elem()
	reflect.Copy(a, reflect.ValueOf(b))
	return a.Interface()
}

// ReadBytes reads a byte array out of a tag, nil if v is none.
func ReadBytes(v any) []byte {
	a := reflect.ValueOf(v)
	if !a.IsValid() || (a.Kind() != reflect.Array && a.Kind() != reflect.Slice) || a.Type().Elem().Kind() != reflect.Uint8 {
		return nil
	}
	out := make([]byte, a.Len())
	reflect.Copy(reflect.ValueOf(out), a)
	return out
}

// List reads an NBT list of any kind as a slice.
func List(v any) []any {
	switch l := v.(type) {
	case []any:
		return l
	case []map[string]any:
		out := make([]any, len(l))
		for i, m := range l {
			out[i] = m
		}
		return out
	}
	return nil
}

// Bool is a yes or no as saves hold it: 1 or 0.
func Bool(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}
