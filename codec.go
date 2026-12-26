// Package automapper maps values between Go types.
//
// A codec is created once for a pair of types and can then be used for any
// number of values, also concurrently. Structs are mapped by field name, which
// the mapper tag can change. Lists, maps and pointers are mapped element by
// element.
package automapper

import (
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
)

type (
	// Codec maps sourceValue to targetValue. Both must have the concrete types the
	// codec was created for, and the target must be settable.
	Codec func(sourceValue RValue, targetValue RValue) error
	// CodecFactory returns a codec for two types, or nil if it does not support
	// them.
	CodecFactory func(sourceType RType, targetType RType) Codec
)

var (
	// codecs lists the factories in the order in which they are tried.
	codecs []CodecFactory
	// customCodecs holds the factories set with SetCustomCodecs.
	customCodecs atomic.Pointer[[]CodecFactory]
)

// init sets the default factories. They cannot be set in the declaration,
// because they refer to CreateCodec.
func init() {
	codecs = []CodecFactory{
		CustomCodec,
		AssignCodec,
		ConvertCodec,
		StructCodec,
		ArrayCodec,
		MapCodec,
	}
	customCodecs.Store(&[]CodecFactory{})
}

// CustomCodec returns the codec of the first custom factory that supports the
// types.
func CustomCodec(sourceType RType, targetType RType) Codec {
	codecs := customCodecs.Load()
	if codecs == nil {
		return nil
	}
	for _, codec := range *codecs {
		if fn := codec(sourceType, targetType); fn != nil {
			return fn
		}
	}
	return nil
}

// AssignCodec assigns values without conversion. Slices, maps and pointers
// inside them are shared with the source.
func AssignCodec(sourceType RType, targetType RType) Codec {
	if !sourceType.AssignableTo(targetType) {
		return nil
	}

	return func(sourceValue RValue, targetValue RValue) error {
		targetValue.SetAt(sourceValue, targetType.PointerCount())
		return nil
	}
}

// ConvertCodec maps types that Go can convert into each other. This includes an
// integer to a string, which Go converts to a character.
func ConvertCodec(sourceType RType, targetType RType) Codec {
	if !sourceType.ConvertibleTo(targetType) {
		return nil
	}
	if sourceType.Kind() == reflect.Slice && targetType.Kind() == reflect.Array {
		return copyToArray
	}

	return func(sourceValue RValue, targetValue RValue) error {
		targetValue.SetAt(valueOf(sourceValue.Convert(targetType.GoType())), targetType.PointerCount())
		return nil
	}
}

// copyToArray copies a slice to an array with the same type of elements. Go cannot
// convert a slice that is shorter than the array, so the rest of it is set to zero.
func copyToArray(sourceValue RValue, targetValue RValue) error {
	for i := reflect.Copy(targetValue.Value, sourceValue.Value); i < targetValue.Len(); i++ {
		targetValue.Index(i).SetZero()
	}
	return nil
}

// StructCodec maps structs field by field. Embedded structs are handled the way
// encoding/json handles them: their fields are treated as fields of the outer
// struct, on both sides. If the target has a field named after the embedded
// struct itself, the embedded struct is mapped to that field as a whole.
//
// Embedding is resolved here, once, so it costs nothing when values are mapped.
func StructCodec(sourceType RType, targetType RType) Codec {
	if sourceType.Kind() != reflect.Struct || targetType.Kind() != reflect.Struct {
		return nil
	}

	out := make([]Codec, 0)

	// Embedded structs whose own fields must not be looked at.
	closed := make([][]int, 0)

	// VisibleFields lists an embedded struct before its promoted fields, and
	// leaves out fields that are shadowed or ambiguous.
	for _, f := range reflect.VisibleFields(sourceType.GoType()) {
		if hasPrefix(closed, f.Index) {
			continue
		}

		embedded := f.Anonymous && typeOf(f.Type).ConcreteType().Kind() == reflect.Struct
		name, ignore := parseTag(f.Name, f.Tag.Get("mapper"))

		if ignore {
			if embedded {
				closed = append(closed, f.Index)
			}
			continue
		}

		if !f.IsExported() {
			continue
		}

		target, ok := targetType.FieldByName(name)
		if !ok || !target.IsExported() {
			continue
		}

		codec := fieldCodec(sourceType, targetType, f, target)
		if codec == nil {
			continue
		}

		if embedded {
			closed = append(closed, f.Index)
		}
		out = append(out, codec)
	}

	return func(sourceValue, targetValue RValue) error {
		for _, o := range out {
			if err := o(sourceValue, targetValue); err != nil {
				return err
			}
		}
		return nil
	}
}

// fieldCodec returns a codec that takes the two structs and maps source to
// target. It picks the cheapest way to do so for the types at hand.
func fieldCodec(sourceStruct RType, targetStruct RType, source reflect.StructField, target reflect.StructField) Codec {
	sourceType, targetType := typeOf(source.Type), typeOf(target.Type)

	codec := CreateCodec(sourceType.ConcreteType(), targetType.ConcreteType())
	if codec == nil {
		return nil
	}

	sourceIndex, targetIndex := source.Index, target.Index
	noPointers := sourceType.PointerCount() == 0 && targetType.PointerCount() == 0

	// Pointers of the same type are assigned as they are.
	if !noPointers && source.Type.AssignableTo(target.Type) && CustomCodec(sourceType.ConcreteType(), targetType.ConcreteType()) == nil {
		codec = func(sourceValue, targetValue RValue) error {
			targetValue.Set(sourceValue.Value)
			return nil
		}
		noPointers = true
	}

	if noPointers && !throughPointer(sourceStruct, sourceIndex) && !throughPointer(targetStruct, targetIndex) {
		if len(sourceIndex) == 1 && len(targetIndex) == 1 {
			sourceField, targetField := sourceIndex[0], targetIndex[0]
			return func(sourceValue, targetValue RValue) error {
				return codec(plainValue(sourceValue.Field(sourceField)), plainValue(targetValue.Field(targetField)))
			}
		}
		return func(sourceValue, targetValue RValue) error {
			return codec(plainValue(sourceValue.FieldByIndex(sourceIndex)), plainValue(targetValue.FieldByIndex(targetIndex)))
		}
	}

	targetConcrete, targetPointers := targetType.ConcreteType(), targetType.PointerCount()

	return func(sourceValue, targetValue RValue) error {
		src, err := sourceValue.FieldByIndexErr(sourceIndex)
		if err != nil {
			// An embedded pointer on the way is nil, so there is no value.
			return nil
		}

		if noPointers {
			dst, err := fieldForWrite(targetValue.Value, targetIndex)
			if err != nil {
				return err
			}
			return codec(valueOf(src), valueOf(dst))
		}

		for src.Kind() == reflect.Pointer {
			if src.IsNil() {
				return nil
			}
			src = src.Elem()
		}

		dst, err := fieldForWrite(targetValue.Value, targetIndex)
		if err != nil {
			return err
		}

		if targetPointers == 0 {
			return codec(valueOf(src), valueOf(dst))
		}

		value := valueOf(reflect.New(targetConcrete.GoType()).Elem())
		if err := codec(valueOf(src), value); err != nil {
			return err
		}
		dst.Set(value.Reference(targetPointers).Value)
		return nil
	}
}

// fieldForWrite returns the field of v at index, creating the embedded pointers
// on the way that are nil.
func fieldForWrite(v reflect.Value, index []int) (reflect.Value, error) {
	for n, i := range index {
		if n > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !v.CanSet() {
					return reflect.Value{}, fmt.Errorf("cannot set embedded pointer to unexported type %s", v.Type().Elem())
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v, nil
}

// throughPointer reports whether the path index in struct t goes through an
// embedded pointer.
func throughPointer(t RType, index []int) bool {
	current := t.ConcreteType().GoType()
	for _, i := range index[:len(index)-1] {
		current = current.Field(i).Type
		if current.Kind() == reflect.Pointer {
			return true
		}
	}
	return false
}

// hasPrefix reports whether index starts with one of prefixes.
func hasPrefix(prefixes [][]int, index []int) bool {
	for _, p := range prefixes {
		if len(index) > len(p) && slices.Equal(p, index[:len(p)]) {
			return true
		}
	}
	return false
}

// ArrayCodec maps slices and arrays element by element. If the target is a
// shorter array, the remaining elements are left out.
func ArrayCodec(sourceType RType, targetType RType) Codec {
	if (sourceType.Kind() != reflect.Slice && sourceType.Kind() != reflect.Array) || (targetType.Kind() != reflect.Slice && targetType.Kind() != reflect.Array) {
		return nil
	}

	targetElem := typeOf(targetType.Elem())
	targetElemType := targetElem.ConcreteType()
	codec := CreateCodec(typeOf(sourceType.Elem()).ConcreteType(), targetElemType)
	if codec == nil {
		return nil
	}
	set := elementCodec(codec, typeOf(sourceType.Elem()), targetElem)

	return func(sourceValue, targetValue RValue) error {
		if targetType.Kind() == reflect.Slice {
			if !sourceValue.IsZero() {
				targetValue.SetAt(valueOf(reflect.MakeSlice(targetType.GoType(), sourceValue.Len(), sourceValue.Len())), targetValue.PointerCount())
			}
		}
		targetValue = targetValue.Refresh().ConcreteValue()
		for i := range min(sourceValue.Len(), targetValue.Len()) {
			if err := set(sourceValue.Index(i), targetValue.Index(i)); err != nil {
				return err
			}
		}
		return nil
	}
}

// MapCodec maps the keys and values of maps.
func MapCodec(sourceType RType, targetType RType) Codec {
	if sourceType.Kind() != reflect.Map || targetType.Kind() != reflect.Map {
		return nil
	}

	targetKeyRawType := typeOf(targetType.Key())
	targetValueRawType := typeOf(targetType.Elem())

	sourceKeyRawType := typeOf(sourceType.Key())
	sourceValueRawType := typeOf(sourceType.Elem())

	keyType := targetKeyRawType.ConcreteType()
	valueType := targetValueRawType.ConcreteType()

	keyCodec := CreateCodec(sourceKeyRawType.ConcreteType(), keyType.ConcreteType())
	if keyCodec == nil {
		return nil
	}
	valueCodec := CreateCodec(sourceValueRawType.ConcreteType(), valueType.ConcreteType())
	if valueCodec == nil {
		return nil
	}

	setKey := elementCodec(keyCodec, sourceKeyRawType, targetKeyRawType)
	setValue := elementCodec(valueCodec, sourceValueRawType, targetValueRawType)

	return func(sourceValue, targetValue RValue) error {
		mapRange := sourceValue.MapRange()
		targetValue.Set(reflect.MakeMapWithSize(targetType.GoType(), sourceValue.Len()))
		// The same key and value are reused for every entry, so they have to be
		// cleared first.
		key := reflect.New(targetKeyRawType.GoType()).Elem()
		value := reflect.New(targetValueRawType.GoType()).Elem()
		for mapRange.Next() {
			key.SetZero()
			value.SetZero()
			if err := setKey(mapRange.Key(), key); err != nil {
				return err
			}
			if err := setValue(mapRange.Value(), value); err != nil {
				return err
			}
			targetValue.SetMapIndex(key, value)
		}
		return nil
	}
}

// elementCodec returns a function that maps an element of a list or a map to
// target, which must be zero. A nil pointer leaves it that way. It picks the
// cheapest way to do so for the types at hand.
func elementCodec(codec Codec, sourceType RType, targetType RType) func(source reflect.Value, target reflect.Value) error {
	targetConcrete, targetPointers := targetType.ConcreteType(), targetType.PointerCount()

	if sourceType.PointerCount() == 0 && targetPointers == 0 {
		return func(source, target reflect.Value) error {
			return codec(plainValue(source), plainValue(target))
		}
	}

	// Pointers of the same type are assigned as they are.
	if sourceType.AssignableTo(targetType.GoType()) && CustomCodec(sourceType.ConcreteType(), targetConcrete) == nil {
		return func(source, target reflect.Value) error {
			target.Set(source)
			return nil
		}
	}

	return func(source, target reflect.Value) error {
		_, concrete := deReference(source)
		if !concrete.IsValid() {
			return nil
		}
		if targetPointers == 0 {
			return codec(plainValue(concrete), plainValue(target))
		}
		value := plainValue(reflect.New(targetConcrete.GoType()).Elem())
		if err := codec(plainValue(concrete), value); err != nil {
			return err
		}
		target.Set(value.Reference(targetPointers).Value)
		return nil
	}
}

// plainValue is valueOf without following pointers. It is for values that are not
// pointers, or that are assigned as they are.
func plainValue(v reflect.Value) RValue {
	return RValue{Value: v, cv: v}
}

// CreateCodec returns a codec for two concrete types, or nil if they cannot be
// mapped. Fields of a struct that cannot be mapped are left out. It does not
// end for recursive types; check them with DetectCycleLoop.
func CreateCodec(src RType, target RType) Codec {
	for _, p := range codecs {
		if fn := p(src, target); fn != nil {
			return fn
		}
	}
	return nil
}

// CreateCodecFor returns a function that maps a T to an R. It returns nil if
// the types cannot be mapped. If R is recursive, the function always returns an
// error.
func CreateCodecFor[T any, R any]() func(in *T) (*R, error) {
	src := TypeFor[T]()
	target := TypeFor[R]()

	if target.DetectCycleLoop() {
		return func(in *T) (*R, error) {
			return nil, fmt.Errorf("cycle loop detected")
		}
	}

	fn := CreateCodec(src.ConcreteType(), target.ConcreteType())
	if fn == nil {
		return nil
	}
	return func(in *T) (*R, error) {
		targetValue := New(target.ConcreteType())
		if err := fn(ValueOf(in).ConcreteValue(), targetValue.ConcreteValue()); err != nil {
			return nil, err
		}
		return targetValue.Reference(target.PointerCount()).Interface().(*R), nil
	}
}

// CreateCustomCodec returns a factory that maps T to R with codec. Pass it to
// SetCustomCodecs.
func CreateCustomCodec[T any, R any](codec func(RValue) (RValue, error)) CodecFactory {
	src := TypeFor[T]()
	tgt := TypeFor[R]()
	if tgt.DetectCycleLoop() {
		return func(sourceType, targetType RType) Codec {
			return func(sourceValue, targetValue RValue) error {
				return fmt.Errorf("cycle loop detected")
			}
		}
	}

	return func(sourceType RType, targetType RType) Codec {
		if sourceType.ConcreteType() != src.ConcreteType() || targetType.ConcreteType() != tgt.ConcreteType() {
			return nil
		}
		return func(sourceValue RValue, targetValue RValue) error {
			r, err := codec(sourceValue)
			if err != nil {
				return err
			}
			targetValue.SetAt(r.ConcreteValue(), targetType.PointerCount())
			return nil
		}
	}
}

// SetCustomCodecs replaces all custom factories. They take precedence over the
// built-in ones, but do not affect codecs that already exist.
func SetCustomCodecs(codecs []CodecFactory) {
	copied := append([]CodecFactory(nil), codecs...)
	customCodecs.Store(&copied)
}
