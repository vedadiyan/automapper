package automapper

import (
	"errors"
	"reflect"
	"testing"
	"unsafe"
)

type (
	failItem    struct{ Value int }
	failItemDTO struct{ Value string }
	failNested  struct {
		Item *failItem
	}
	failNestedDTO struct {
		Item **failItemDTO
	}
	hiddenBase struct{ ID int }
	hiddenDTO  struct {
		*hiddenBase
	}
	withIgnored struct {
		EmbeddedBase `mapper:"-"`
		Name         string
		hidden       int
	}
	wholeSource struct {
		EmbeddedBase
	}
	wholeTarget struct {
		EmbeddedBase EmbeddedBaseDTO
	}
	unmappable struct {
		Value func()
		Name  string
	}
	unmappableDTO struct {
		Value int
		Name  string
	}
	cycle struct {
		Next *cycle
	}
)

var errItem = errors.New("item failed")

// useFailingCodec makes the mapping of failItem fail for the time of a test.
func useFailingCodec(t *testing.T) {
	t.Helper()
	SetCustomCodecs([]CodecFactory{CreateCustomCodec[failItem, failItemDTO](func(RValue) (RValue, error) {
		return RValue{}, errItem
	})})
	t.Cleanup(func() { SetCustomCodecs(nil) })
}

func TestErrorsAreReturned(t *testing.T) {
	useFailingCodec(t)
	item := failItem{Value: 1}
	if _, err := CreateCodecFor[failItem, failItemDTO]()(&item); !errors.Is(err, errItem) {
		t.Errorf("value: %v", err)
	}
	if _, err := CreateCodecFor[failNested, failNestedDTO]()(&failNested{Item: &item}); !errors.Is(err, errItem) {
		t.Errorf("field: %v", err)
	}
	if _, err := CreateCodecFor[[]failItem, []failItemDTO]()(&[]failItem{item}); !errors.Is(err, errItem) {
		t.Errorf("list: %v", err)
	}
	if _, err := CreateCodecFor[[]*failItem, []*failItemDTO]()(&[]*failItem{&item}); !errors.Is(err, errItem) {
		t.Errorf("list of pointers: %v", err)
	}
	if _, err := CreateCodecFor[map[string]failItem, map[string]failItemDTO]()(&map[string]failItem{"a": item}); !errors.Is(err, errItem) {
		t.Errorf("map value: %v", err)
	}
	if _, err := CreateCodecFor[map[failItem]int, map[failItemDTO]int]()(&map[failItem]int{item: 1}); !errors.Is(err, errItem) {
		t.Errorf("map key: %v", err)
	}
}

func TestTypesThatCannotBeMapped(t *testing.T) {
	if CreateCodecFor[[]func(), []int]() != nil {
		t.Error("list")
	}
	if CreateCodecFor[map[string]func(), map[string]int]() != nil {
		t.Error("map value")
	}
	if CreateCodecFor[map[chan int]int, map[int]int]() != nil {
		t.Error("map key")
	}
	out, err := CreateCodecFor[unmappable, unmappableDTO]()(&unmappable{Name: "n"})
	if err != nil || out.Name != "n" {
		t.Errorf("got %+v, %v", out, err)
	}
	if _, err := CreateCodecFor[cycle, cycle]()(&cycle{}); err == nil {
		t.Error("expected an error for a recursive type")
	}
	if _, err := CreateCodecFor[struct{ ID int }, hiddenDTO]()(&struct{ ID int }{1}); err == nil {
		t.Error("expected an error for an embedded pointer that cannot be set")
	}
}

func TestEmbeddedStructTags(t *testing.T) {
	out, err := CreateCodecFor[withIgnored, flatTarget]()(&withIgnored{EmbeddedBase: EmbeddedBase{ID: 1}, Name: "n", hidden: 2})
	if err != nil || *out != (flatTarget{Name: "n"}) {
		t.Errorf("got %+v, %v", out, err)
	}
	whole, err := CreateCodecFor[wholeSource, wholeTarget]()(&wholeSource{EmbeddedBase{ID: 1, Owner: "o"}})
	if err != nil || whole.EmbeddedBase != (EmbeddedBaseDTO{ID: 1, Owner: "o"}) {
		t.Errorf("got %+v, %v", whole, err)
	}
}

func TestSharedPointersInLists(t *testing.T) {
	item := &failItem{Value: 1}
	out, err := CreateCodecFor[[]*failItem, [1]*failItem]()(&[]*failItem{item})
	if err != nil || out[0] != item {
		t.Errorf("got %v, %v", out, err)
	}
	values, err := CreateCodecFor[[]*int, []int64]()(&[]*int{&item.Value})
	if err != nil || !reflect.DeepEqual(*values, []int64{1}) {
		t.Errorf("got %v, %v", values, err)
	}
}

func TestTypesAndValues(t *testing.T) {
	value := 5
	pointer := &value
	if rt := TypeOf(&pointer); rt.PointerCount() != 2 || rt.ConcreteType().Kind() != reflect.Int {
		t.Errorf("TypeOf: %v", rt)
	}
	if rt := TypeFrom(reflect.TypeOf(pointer)); rt.PointerCount() != 1 || rt.GoType() != reflect.TypeOf(pointer) {
		t.Errorf("TypeFrom: %v", rt)
	}
	if rv := ValueFrom(reflect.ValueOf(&pointer)); rv.PointerCount() != 2 || rv.ConcreteValue().Int() != 5 {
		t.Errorf("ValueFrom: %v", rv)
	}
	if rv := NewAt(TypeFor[int](), unsafe.Pointer(&value)); rv.ConcreteValue().Int() != 5 {
		t.Errorf("NewAt: %v", rv)
	}
}

func TestShortSlicesToArrays(t *testing.T) {
	type (
		source struct{ Values []int }
		target struct{ Values [3]int }
	)
	codec := CreateCodecFor[source, target]()
	for _, tt := range []struct {
		in   []int
		want [3]int
	}{
		{nil, [3]int{}}, {[]int{1}, [3]int{1}}, {[]int{1, 2, 3}, [3]int{1, 2, 3}}, {[]int{1, 2, 3, 4}, [3]int{1, 2, 3}},
	} {
		out, err := codec(&source{Values: tt.in})
		if err != nil || out.Values != tt.want {
			t.Errorf("%v: got %v, %v", tt.in, out, err)
		}
	}

	used := [3]int{7, 8, 9}
	if err := copyToArray(ValueOf([]int{1}), ValueOf(&used).ConcreteValue()); err != nil || used != [3]int{1} {
		t.Errorf("used array: got %v, %v", used, err)
	}
	pointers, err := CreateCodecFor[[]*[]int, []*[2]int]()(&[]*[]int{{5}, nil})
	if err != nil || *(*pointers)[0] != [2]int{5} || (*pointers)[1] != nil {
		t.Errorf("pointers: got %v, %v", pointers, err)
	}
}
