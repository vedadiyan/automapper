package automapper

import (
	"reflect"
)

type (
	// RType is a type together with the type its pointers lead to.
	RType struct {
		reflect.Type
		ct       reflect.Type
		ptrCount int
	}
)

// typeOf returns the RType of t.
func typeOf(t reflect.Type) RType {
	n, ct := DeReferenceType(t)
	out := RType{
		Type:     t,
		ct:       ct,
		ptrCount: n,
	}

	return out
}

// TypeFrom returns the RType of t.
func TypeFrom(t reflect.Type) RType {
	return typeOf(t)
}

// TypeOf returns the RType of the value i, which must not be nil.
func TypeOf(i any) RType {
	return typeOf(reflect.TypeOf(i))
}

// TypeFor returns the RType of T.
func TypeFor[T any]() RType {
	return typeOf(reflect.TypeFor[T]())
}

// GoType returns the type, including pointers.
func (rt RType) GoType() reflect.Type {
	return rt.Type
}

// ConcreteType returns the type without pointers.
func (rt RType) ConcreteType() RType {
	return typeOf(rt.ct)
}

// PointerCount returns the number of pointers in front of the concrete type.
func (rt RType) PointerCount() int {
	return rt.ptrCount
}

// DetectCycleLoop returns whether the type contains itself. Fields with the tag
// mapper:"-" are not considered.
func (rt RType) DetectCycleLoop() bool {
	visited := make(map[reflect.Type]bool)

	var detect func(RType) bool
	detect = func(current RType) bool {
		current = current.ConcreteType()

		if visited[current.Type] {
			return true
		}

		visited[current.Type] = true
		defer delete(visited, current.Type)

		switch current.Kind() {
		case reflect.Struct:
			for i := 0; i < current.NumField(); i++ {
				f := current.Field(i)
				if _, ignore := parseTag(f.Name, f.Tag.Get("mapper")); ignore {
					continue
				}
				if detect(typeOf(f.Type)) {
					return true
				}
			}
		case reflect.Array, reflect.Slice, reflect.Map:
			return detect(typeOf(current.Elem()))
		}

		return false
	}

	return detect(rt)
}

// DeReferenceType removes all pointers from v. It returns their number and the
// remaining type.
func DeReferenceType(v reflect.Type) (int, reflect.Type) {
	i := 0
	for ; v.Kind() == reflect.Pointer; i++ {
		v = v.Elem()
	}
	return i, v
}

// parseTag returns the name of a field according to its mapper tag, and whether
// the field is ignored.
func parseTag(fieldName, value string) (string, bool) {
	if value == "-" {
		return "", true
	}
	if value == "" {
		return fieldName, false
	}
	return value, false
}
