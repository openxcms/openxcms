package testenv

import (
	"reflect"
	"sync"
	"testing"
)

// Loaded reads something large from files once for the whole package, such as
// the form library, and gives each caller a deep copy it may change freely.
//
//	var library = testenv.Loaded(func() (*forms.Library, error) { return forms.Load(dir) })
//	lib := library(t)
func Loaded[T any](load func() (T, error)) func(testing.TB) T {
	once := sync.OnceValues(load)
	return func(t testing.TB) T {
		t.Helper()
		v, err := once()
		if err != nil {
			t.Fatal(err)
		}
		return Copy(v)
	}
}

// Copy copies a value with every pointer, slice, and map in its exported
// fields. Two pointers to one value stay pointers to one copy. Unexported
// fields are copied as they are, so what they point to is still shared, and
// so are interfaces, functions, and channels.
func Copy[T any](v T) T {
	var out T
	deepCopy(reflect.ValueOf(&out).Elem(), reflect.ValueOf(&v).Elem(), map[reflect.Value]reflect.Value{})
	return out
}

func deepCopy(to, from reflect.Value, seen map[reflect.Value]reflect.Value) {
	to.Set(from) // also unexported fields
	switch from.Kind() {
	case reflect.Pointer:
		if from.IsNil() {
			return
		}
		key := from.Elem().Addr()
		if done, ok := seen[key]; ok {
			to.Set(done.Convert(to.Type()))
			return
		}
		p := reflect.New(from.Type().Elem())
		seen[key] = p
		deepCopy(p.Elem(), from.Elem(), seen)
		to.Set(p.Convert(to.Type()))
	case reflect.Struct:
		for i := range from.NumField() {
			if from.Type().Field(i).IsExported() {
				deepCopy(to.Field(i), from.Field(i), seen)
			}
		}
	case reflect.Slice:
		if from.IsNil() {
			return
		}
		s := reflect.MakeSlice(from.Type(), from.Len(), from.Len())
		for i := range from.Len() {
			deepCopy(s.Index(i), from.Index(i), seen)
		}
		to.Set(s)
	case reflect.Array:
		for i := range from.Len() {
			deepCopy(to.Index(i), from.Index(i), seen)
		}
	case reflect.Map:
		if from.IsNil() {
			return
		}
		m := reflect.MakeMapWithSize(from.Type(), from.Len())
		for it := from.MapRange(); it.Next(); {
			v := reflect.New(from.Type().Elem()).Elem()
			src := reflect.New(from.Type().Elem()).Elem()
			src.Set(it.Value())
			deepCopy(v, src, seen)
			m.SetMapIndex(it.Key(), v)
		}
		to.Set(m)
	}
}
