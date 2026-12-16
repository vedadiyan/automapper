package automapper

import (
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
)

type (
	Codec        func(sourceValue RValue, targetValue RValue) error
	CodecFactory func(sourceType RType, targetType RType) Codec
)

var (
	codecs       []CodecFactory
	customCodecs atomic.Pointer[[]CodecFactory]
)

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

func AssignCodec(sourceType RType, targetType RType) Codec {
	if !sourceType.AssignableTo(targetType) {
		return nil
	}

	return func(sourceValue RValue, targetValue RValue) error {
		targetValue.SetAt(sourceValue, targetType.PointerCount())
		return nil
	}
}

func ConvertCodec(sourceType RType, targetType RType) Codec {
	if !sourceType.ConvertibleTo(targetType) {
		return nil
	}

	return func(sourceValue RValue, targetValue RValue) error {
		targetValue.SetAt(valueOf(sourceValue.Convert(targetType.GoType())), targetType.PointerCount())
		return nil
	}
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
		return func(sourceValue, targetValue RValue) error {
			return codec(valueOf(sourceValue.FieldByIndex(sourceIndex)), valueOf(targetValue.FieldByIndex(targetIndex)))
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
	n := targetElem.PointerCount()
	// The same value is reused for every element, so one that can be mapped in
	// part has to be cleared first.
	reset := mappedInPart(targetElemType)

	return func(sourceValue, targetValue RValue) error {
		if targetType.Kind() == reflect.Slice {
			if !sourceValue.IsZero() {
				targetValue.SetAt(valueOf(reflect.MakeSlice(targetType.GoType(), sourceValue.Len(), sourceValue.Len())), targetValue.PointerCount())
			}
		}
		target := valueOf(reflect.New(targetElemType.GoType()).Elem())
		targetValue = targetValue.Refresh().ConcreteValue()
		for i := range min(sourceValue.Len(), targetValue.Len()) {
			if reset {
				target.SetZero()
			}
			src := valueOf(sourceValue.Index(i))
			err := codec(src, target)
			if err != nil {
				return err
			}
			targetValue.Index(i).Set(target.Reference(n).Value)
		}
		return nil
	}
}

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

	keyN := targetKeyRawType.PointerCount()
	valueN := targetValueRawType.PointerCount()

	keyCodec := CreateCodec(sourceKeyRawType.ConcreteType(), keyType.ConcreteType())
	if keyCodec == nil {
		return nil
	}
	valueCodec := CreateCodec(sourceValueRawType.ConcreteType(), valueType.ConcreteType())
	if valueCodec == nil {
		return nil
	}

	reset := mappedInPart(valueType)

	return func(sourceValue, targetValue RValue) error {
		mapRange := sourceValue.MapRange()
		targetValue.Set(reflect.MakeMapWithSize(targetType.GoType(), sourceValue.Len()))
		key := valueOf(New(keyType).Elem())
		value := valueOf(New(valueType).Elem())
		for mapRange.Next() {
			if reset {
				value.SetZero()
			}
			if err := keyCodec(valueOf(mapRange.Key()).ConcreteValue(), key); err != nil {
				return err
			}
			if err := valueCodec(valueOf(mapRange.Value()).ConcreteValue(), value); err != nil {

				return err
			}
			targetValue.SetMapIndex(key.Reference(keyN).Value, value.Reference(valueN).Value)
		}
		return nil
	}
}

// mappedInPart reports whether mapping to t can leave some of it untouched.
func mappedInPart(t RType) bool {
	switch t.Kind() {
	case reflect.Struct, reflect.Array, reflect.Slice, reflect.Map:
		return true
	}
	return false
}

func CreateCodec(src RType, target RType) Codec {
	for _, p := range codecs {
		if fn := p(src, target); fn != nil {
			return fn
		}
	}
	return nil
}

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

func SetCustomCodecs(codecs []CodecFactory) {
	copied := append([]CodecFactory(nil), codecs...)
	customCodecs.Store(&copied)
}
