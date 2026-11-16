package toolhost

// execute_bind.go: binds the typed Go functions of execute's `doc` object to
// moejs host functions. A script's arguments are converted to the parameter
// types, a missing argument is the zero value, and a returned error is thrown.

import (
	"fmt"
	"reflect"

	"github.com/MoeForge/moejs"
)

var (
	errorType  = reflect.TypeFor[error]()
	anyType    = reflect.TypeFor[any]()
	stringsTyp = reflect.TypeFor[[]string]()
)

// bindFunc turns fn, a Go func returning (T) or (T, error), into a host
// function of rt. Parameters may be string, float64, int, bool, any, []string,
// []any or map[string]any, the last one variadic.
func bindFunc(rt *moejs.Runtime, name string, fn any) moejs.NativeFunc {
	fv := reflect.ValueOf(fn)
	ft := fv.Type()
	return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		in := make([]reflect.Value, 0, max(ft.NumIn(), len(args)))
		for i := range ft.NumIn() {
			if ft.IsVariadic() && i == ft.NumIn()-1 {
				for j := i; j < len(args); j++ {
					v, err := convertArg(rt, name, j, args[j], ft.In(i).Elem())
					if err != nil {
						return moejs.Undefined(), err
					}
					in = append(in, v)
				}
				break
			}
			arg := moejs.Undefined()
			if i < len(args) {
				arg = args[i]
			}
			v, err := convertArg(rt, name, i, arg, ft.In(i))
			if err != nil {
				return moejs.Undefined(), err
			}
			in = append(in, v)
		}
		out := fv.Call(in)
		if n := len(out); n > 0 && ft.Out(n-1) == errorType {
			if err, _ := out[n-1].Interface().(error); err != nil {
				return moejs.Undefined(), err
			}
			out = out[:n-1]
		}
		if len(out) == 0 {
			return moejs.Undefined(), nil
		}
		return rt.FromGo(out[0].Interface())
	}
}

// convertArg converts a script value to a parameter of type t. undefined and
// null are the zero value.
func convertArg(rt *moejs.Runtime, fn string, i int, arg moejs.Value, t reflect.Type) (reflect.Value, error) {
	goVal, err := rt.ToGo(arg)
	if err != nil {
		return reflect.Value{}, fmt.Errorf("doc.%s: argument %d: %w", fn, i+1, err)
	}
	if goVal == nil {
		return reflect.Zero(t), nil
	}
	mismatch := func(want string) (reflect.Value, error) {
		return reflect.Value{}, fmt.Errorf("doc.%s: argument %d must be %s", fn, i+1, want)
	}
	switch {
	case t == anyType:
		return reflect.ValueOf(&goVal).Elem(), nil
	case t.Kind() == reflect.String:
		if s, ok := goVal.(string); ok {
			return reflect.ValueOf(s), nil
		}
		return mismatch("a string")
	case t.Kind() == reflect.Bool:
		if b, ok := goVal.(bool); ok {
			return reflect.ValueOf(b), nil
		}
		return mismatch("a boolean")
	case t.Kind() == reflect.Float64:
		switch n := goVal.(type) {
		case int64:
			return reflect.ValueOf(float64(n)), nil
		case float64:
			return reflect.ValueOf(n), nil
		}
		return mismatch("a number")
	case t.Kind() == reflect.Int:
		switch n := goVal.(type) {
		case int64:
			return reflect.ValueOf(int(n)), nil
		case float64:
			return reflect.ValueOf(int(n)), nil
		}
		return mismatch("a number")
	case t == stringsTyp:
		items, ok := goVal.([]any)
		if !ok {
			return mismatch("an array of strings")
		}
		strs := make([]string, len(items))
		for j, item := range items {
			if strs[j], ok = item.(string); !ok {
				return mismatch("an array of strings")
			}
		}
		return reflect.ValueOf(strs), nil
	}
	if v := reflect.ValueOf(goVal); v.Type().AssignableTo(t) {
		return v, nil
	}
	return mismatch("an " + map[reflect.Kind]string{reflect.Slice: "array", reflect.Map: "object"}[t.Kind()])
}
