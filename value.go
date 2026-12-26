package automapper

import (
	"reflect"
	"unsafe"
)

type (
	// RValue is a value together with the value its pointers lead to.
	RValue struct {
		reflect.Value
		cv       reflect.Value
		ptrCount int
	}
)

// valueOf returns the RValue of r.
func valueOf(r reflect.Value) RValue {
	n, cv := deReference(r)
	out := RValue{}
	out.Value = r
	out.ptrCount = n
	out.cv = cv
	return out
}

// ValueFrom returns the RValue of r.
func ValueFrom(r reflect.Value) RValue {
	return valueOf(r)
}

// Reference returns a value with n pointers to the value.
func (rv RValue) Reference(n int) RValue {
	return reference(n, rv)
}

// SetAt sets the value to n pointers to x.
func (rv RValue) SetAt(x RValue, n int) {
	rv.Set(reference(n, x).Value)
}

// ConcreteValue returns the value without pointers. It is invalid if one of
// them is nil.
func (rv RValue) ConcreteValue() RValue {
	return valueOf(rv.cv)
}

// Refresh returns the value with its pointers followed again. This is needed
// after the value was changed.
func (rv RValue) Refresh() RValue {
	return valueOf(rv.Value)
}

// PointerCount returns the number of pointers in front of the concrete value.
func (rv RValue) PointerCount() int {
	return rv.ptrCount
}

// New returns a pointer to a new zero value of t.
func New(t RType) RValue {
	return valueOf(reflect.New(t.GoType()))
}

// ValueOf returns the RValue of i.
func ValueOf(i any) RValue {
	return valueOf(reflect.ValueOf(i))
}

// NewAt returns a pointer to a value of type t at the address p.
func NewAt(t RType, p unsafe.Pointer) RValue {
	return valueOf(reflect.NewAt(t.GoType(), p))
}

// reference returns a value with n pointers to v.
func reference(n int, v RValue) RValue {
	if n == 0 {
		return v
	}

	ref := New(typeOf(v.Type()))
	ref.Elem().Set(v.Value)

	for range n - 1 {
		next := New(typeOf(ref.Type()))
		next.Elem().Set(ref.Value)
		ref = next
	}

	return ref
}

// deReference follows all pointers of v. It returns their number and the value
// they lead to.
func deReference(v reflect.Value) (int, reflect.Value) {
	i := 0
	for ; v.Kind() == reflect.Pointer; i++ {
		v = v.Elem()
	}
	return i, v
}
