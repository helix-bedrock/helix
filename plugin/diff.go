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

// Diff is what turns the struct before into after: a change for each exported field that
// differs, looking into structs, each changed key of a map, and what was added at the end of a
// list. So two plugins that change different parts of one thing do not undo each other. Keys
// hold id and the field.
func Diff[T any](id any, before, after *T) []Edit[T] {
	d := differ[T]{id: id}
	d.value(reflect.ValueOf(before).Elem(), reflect.ValueOf(after).Elem(), nil)
	return d.out
}

type fieldKey struct {
	id   any
	path string
	// key is the key of a map.
	key any
}

type differ[T any] struct {
	id  any
	out []Edit[T]
}

// edit adds a change of the field at path. Without a key it replaces no earlier one.
func (d *differ[T]) edit(path []int, key any, keyed bool, apply func(f reflect.Value)) {
	e := Edit[T]{Apply: func(t *T) {
		f := reflect.ValueOf(t).Elem()
		for _, i := range path {
			f = f.Field(i)
		}
		apply(f)
	}}
	if keyed {
		e.Key = fieldKey{id: d.id, path: fmt.Sprint(path), key: key}
	}
	d.out = append(d.out, e)
}

func (d *differ[T]) value(a, b reflect.Value, path []int) {
	switch {
	case a.Kind() == reflect.Struct && exported(a.Type()):
		for i := range a.NumField() {
			if a.Type().Field(i).IsExported() {
				d.value(a.Field(i), b.Field(i), append(path[:len(path):len(path)], i))
			}
		}
	case same(a, b):
	case a.Kind() == reflect.Map && !a.IsNil() && !b.IsNil():
		d.mapped(a, b, path)
	case a.Kind() == reflect.Slice && b.Len() > a.Len() && same(a, b.Slice(0, a.Len())):
		added := hold(b.Slice(a.Len(), b.Len()))
		d.edit(path, nil, false, func(f reflect.Value) {
			out := reflect.MakeSlice(f.Type(), 0, f.Len()+added.Len())
			f.Set(reflect.AppendSlice(reflect.AppendSlice(out, f), added))
		})
	default:
		v := hold(b)
		d.edit(path, nil, true, func(f reflect.Value) { f.Set(v) })
	}
}

// mapped adds a change for each key of a map that differs.
func (d *differ[T]) mapped(a, b reflect.Value, path []int) {
	set := func(k, v reflect.Value) {
		d.edit(path, k.Interface(), true, func(f reflect.Value) {
			out := reflect.MakeMap(f.Type())
			for it := f.MapRange(); it.Next(); {
				out.SetMapIndex(it.Key(), it.Value())
			}
			out.SetMapIndex(k, v)
			f.Set(out)
		})
	}
	for it := b.MapRange(); it.Next(); {
		if old := a.MapIndex(it.Key()); !old.IsValid() || !same(old, it.Value()) {
			set(it.Key(), it.Value())
		}
	}
	for it := a.MapRange(); it.Next(); {
		if !b.MapIndex(it.Key()).IsValid() {
			set(it.Key(), reflect.Value{})
		}
	}
}

// hold is a copy of v that later changes to it do not reach.
func hold(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	copyInside(out)
	return out
}

// exported reports whether a struct has fields that may be set from here.
func exported(t reflect.Type) bool {
	for i := range t.NumField() {
		if t.Field(i).IsExported() {
			return true
		}
	}
	return false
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
