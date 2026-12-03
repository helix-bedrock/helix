package plugin

import (
	"fmt"
	"reflect"
	"unsafe"
)

// Copy is a copy of a struct whose slices and maps may be changed without changing v's.
// Pointers and functions stay shared.
func Copy[T any](v T) T {
	out := v
	copyInside(reflect.ValueOf(&out).Elem())
	return out
}

func copyInside(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() {
				copyInside(f)
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(out, v)
		for i := range out.Len() {
			copyInside(out.Index(i))
		}
		v.Set(out)
	case reflect.Map:
		if v.IsNil() {
			return
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(it.Key(), it.Value())
		}
		v.Set(out)
	}
}

// Diff is what turns the struct before into after: a change for each field that differs,
// looking into structs. So two plugins that change different fields of one thing do not undo
// each other. Keys hold id and the field.
func Diff[T any](id any, before, after *T) []Edit[T] {
	var out []Edit[T]
	diff(reflect.ValueOf(before).Elem(), reflect.ValueOf(after).Elem(), nil, func(path []int, v reflect.Value) {
		out = append(out, Edit[T]{Key: fieldKey{id: id, path: fmt.Sprint(path)}, Apply: func(t *T) {
			f := reflect.ValueOf(t).Elem()
			for _, i := range path {
				f = f.Field(i)
			}
			f.Set(v)
		}})
	})
	return out
}

type fieldKey struct {
	id   any
	path string
}

func diff(a, b reflect.Value, path []int, found func(path []int, v reflect.Value)) {
	if a.Kind() == reflect.Struct && open(a.Type()) {
		for i := range a.NumField() {
			diff(a.Field(i), b.Field(i), append(path[:len(path):len(path)], i), found)
		}
		return
	}
	if same(a, b) {
		return
	}
	v := reflect.New(b.Type()).Elem()
	v.Set(b)
	copyInside(v)
	found(path, v)
}

// open reports whether every field of a struct may be set from here.
func open(t reflect.Type) bool {
	for i := range t.NumField() {
		if !t.Field(i).IsExported() {
			return false
		}
	}
	return t.NumField() > 0
}

// same reports whether two fields hold the same. Functions are the same only if they are one
// and the same: two closures of the same code may differ in what they hold.
func same(a, b reflect.Value) bool {
	if a.Kind() == reflect.Func {
		return funcWord(a) == funcWord(b)
	}
	return reflect.DeepEqual(a.Interface(), b.Interface())
}

// funcWord tells functions apart; reflect's Pointer is the same for every closure of one
// piece of code. It is only compared.
func funcWord(v reflect.Value) uintptr {
	f := reflect.New(v.Type())
	f.Elem().Set(v)
	return *(*uintptr)(f.UnsafePointer())
}

// SameFunc reports whether two functions are one and the same. Both must be of one function type.
func SameFunc[F any](a, b F) bool {
	return *(*uintptr)(unsafe.Pointer(&a)) == *(*uintptr)(unsafe.Pointer(&b)) //nolint:gosec // compared only
}
