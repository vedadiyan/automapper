package automapper

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

type User struct {
	ID   int
	Name string
}

type UserDTO struct {
	ID   int
	Name string
}

type Nested struct {
	User User
	Age  int
}

type NestedDTO struct {
	User UserDTO
	Age  int
}

func TestCreateCodecFor_Struct(t *testing.T) {
	mapper := CreateCodecFor[User, UserDTO]()

	got, err := mapper(&User{
		ID:   42,
		Name: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &UserDTO{
		ID:   42,
		Name: "alice",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCreateCodecFor_NestedStruct(t *testing.T) {
	mapper := CreateCodecFor[Nested, NestedDTO]()

	got, err := mapper(&Nested{
		User: User{
			ID:   42,
			Name: "alice",
		},
		Age: 30,
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &NestedDTO{
		User: UserDTO{
			ID:   42,
			Name: "alice",
		},
		Age: 30,
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCreateCodecFor_Slice(t *testing.T) {
	mapper := CreateCodecFor[[]User, []UserDTO]()

	got, err := mapper(&[]User{
		{ID: 1, Name: "a"},
		{ID: 2, Name: "b"},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &[]UserDTO{
		{ID: 1, Name: "a"},
		{ID: 2, Name: "b"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCreateCodecFor_Map(t *testing.T) {
	mapper := CreateCodecFor[map[string]User, map[string]UserDTO]()

	got, err := mapper(&map[string]User{
		"one": {ID: 1, Name: "a"},
		"two": {ID: 2, Name: "b"},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &map[string]UserDTO{
		"one": {ID: 1, Name: "a"},
		"two": {ID: 2, Name: "b"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCreateCodecFor_Pointers(t *testing.T) {
	mapper := CreateCodecFor[User, *UserDTO]()

	got, err := mapper(&User{
		ID:   42,
		Name: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &UserDTO{
		ID:   42,
		Name: "alice",
	}

	if !reflect.DeepEqual(got, &want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCreateCodecFor_Convertible(t *testing.T) {
	mapper := CreateCodecFor[int, int64]()

	got, err := mapper(new(int))
	if err != nil {
		t.Fatal(err)
	}

	if *got != 0 {
		t.Fatalf("got %d, want 0", *got)
	}
}

func TestCreateCodecFor_UnmappedFieldsRemainZero(t *testing.T) {
	type Source struct {
		Name string
	}

	type Target struct {
		Name string
		Age  int
	}

	mapper := CreateCodecFor[Source, Target]()

	got, err := mapper(&Source{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	if got.Name != "alice" {
		t.Fatalf("Name = %q", got.Name)
	}

	if got.Age != 0 {
		t.Fatalf("Age = %d, want 0", got.Age)
	}
}

func TestCreateCodecFor_Unsupported(t *testing.T) {

	mapper := CreateCodecFor[complex128, int]()

	if mapper != nil {
		t.Fatal("expected nil codec")
	}
}

func TestCustomCodec(t *testing.T) {
	SetCustomCodecs([]CodecFactory{
		CreateCustomCodec[User, UserDTO](func(v RValue) (RValue, error) {
			src := v.ConcreteValue().Interface().(User)

			return ValueOf(UserDTO{
				ID:   src.ID * 10,
				Name: src.Name + "!",
			}), nil
		}),
	})

	t.Cleanup(func() {
		SetCustomCodecs(nil)
	})

	mapper := CreateCodecFor[User, UserDTO]()

	got, err := mapper(&User{
		ID:   5,
		Name: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &UserDTO{
		ID:   50,
		Name: "alice!",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCustomCodec_Error(t *testing.T) {
	expected := errors.New("conversion failed")

	SetCustomCodecs([]CodecFactory{
		CreateCustomCodec[User, UserDTO](func(RValue) (RValue, error) {
			return RValue{}, expected
		}),
	})

	t.Cleanup(func() {
		SetCustomCodecs(nil)
	})

	mapper := CreateCodecFor[User, UserDTO]()

	_, err := mapper(&User{})
	if !errors.Is(err, expected) {
		t.Fatalf("got %v, want %v", err, expected)
	}
}

func TestSetCustomCodecs_CopiesSlice(t *testing.T) {
	custom := []CodecFactory{
		CreateCustomCodec[User, UserDTO](func(v RValue) (RValue, error) {
			return ValueOf(UserDTO{ID: 1}), nil
		}),
	}

	SetCustomCodecs(custom)

	// Mutating the caller's slice must not affect the installed codecs.
	custom[0] = nil

	mapper := CreateCodecFor[User, UserDTO]()

	got, err := mapper(&User{})
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != 1 {
		t.Fatalf("got ID %d, want 1", got.ID)
	}

	SetCustomCodecs(nil)
}

func TestCustomCodecs_ConcurrentReads(t *testing.T) {
	SetCustomCodecs([]CodecFactory{
		CreateCustomCodec[User, UserDTO](func(v RValue) (RValue, error) {
			src := v.ConcreteValue().Interface().(User)
			return ValueOf(UserDTO{
				ID:   src.ID,
				Name: src.Name,
			}), nil
		}),
	})

	t.Cleanup(func() {
		SetCustomCodecs(nil)
	})

	var wg sync.WaitGroup

	for i := 0; i < 100; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			mapper := CreateCodecFor[User, UserDTO]()
			got, err := mapper(&User{ID: i})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}

			if got.ID != i {
				t.Errorf("got ID %d, want %d", got.ID, i)
			}
		}(i)
	}

	wg.Wait()
}

type (
	leakTag        struct{ Value int }
	leakTagDTO     struct{ Value int64 }
	leakSource     struct{ Tags []leakTag }
	leakTarget     struct{ Tags []leakTagDTO }
	nestedSource   struct{ Tag *leakTag }
	nestedTarget   struct{ Tag *leakTagDTO }
	pointerSource  struct{ Value *int }
	pointerTarget  struct{ Value int }
	valueSource    struct{ Value int }
	valueToPointer struct{ Value **int }
)

func TestSliceItemsDoNotShareData(t *testing.T) {
	in := []leakSource{{Tags: []leakTag{{Value: 7}}}, {}}
	out, err := CreateCodecFor[[]leakSource, []leakTarget]()(&in)
	if err != nil {
		t.Fatal(err)
	}
	if got := *out; len(got[0].Tags) != 1 || got[0].Tags[0].Value != 7 || len(got[1].Tags) != 0 {
		t.Fatalf("out = %+v", got)
	}
}

func TestMapItemsDoNotShareData(t *testing.T) {
	in := map[string]leakSource{"empty": {}}
	for i := range 20 {
		in[string(rune('a'+i))] = leakSource{Tags: []leakTag{{Value: i}}}
	}
	out, err := CreateCodecFor[map[string]leakSource, map[string]leakTarget]()(&in)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range *out {
		if len(value.Tags) != len(in[key].Tags) {
			t.Fatalf("%s = %+v, want %+v", key, value, in[key])
		}
	}
}

func TestNestedPointers(t *testing.T) {
	codec := CreateCodecFor[nestedSource, nestedTarget]()
	out, err := codec(&nestedSource{Tag: &leakTag{Value: 3}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Tag == nil || out.Tag.Value != 3 {
		t.Fatalf("out = %+v", out)
	}
	out, err = codec(&nestedSource{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Tag != nil {
		t.Fatalf("out = %+v", out)
	}

	items, err := CreateCodecFor[[]*leakTag, []*leakTagDTO]()(&[]*leakTag{{Value: 1}, nil, {Value: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if got := *items; got[0].Value != 1 || got[1] != nil || got[2].Value != 2 {
		t.Fatalf("items = %v", got)
	}
}

func TestPointerDepthsMayDiffer(t *testing.T) {
	value := 5
	out, err := CreateCodecFor[pointerSource, pointerTarget]()(&pointerSource{Value: &value})
	if err != nil {
		t.Fatal(err)
	}
	if out.Value != 5 {
		t.Fatalf("out = %+v", out)
	}
	pointer, err := CreateCodecFor[valueSource, valueToPointer]()(&valueSource{Value: 6})
	if err != nil {
		t.Fatal(err)
	}
	if **pointer.Value != 6 {
		t.Fatalf("out = %v", **pointer.Value)
	}
}

type (
	EmbeddedBase struct {
		ID    int
		Owner string
	}
	EmbeddedBaseDTO struct {
		ID    int64
		Owner string
	}
	embeddedSource struct {
		EmbeddedBase
		Name string
	}
	embeddedPointerSource struct {
		*EmbeddedBase
		Name string
	}
	embeddedTarget struct {
		EmbeddedBaseDTO
		Name string
	}
	embeddedPointerTarget struct {
		*EmbeddedBaseDTO
		Name string
	}
	flatTarget struct {
		ID    int64
		Owner string
		Name  string
	}
	shadowedSource struct {
		EmbeddedBase
		ID int
	}
)

func TestEmbeddedStructs(t *testing.T) {
	base := EmbeddedBase{ID: 7, Owner: "ann"}
	want := flatTarget{ID: 7, Owner: "ann", Name: "x"}

	flat, err := CreateCodecFor[embeddedSource, flatTarget]()(&embeddedSource{EmbeddedBase: base, Name: "x"})
	if err != nil || *flat != want {
		t.Fatalf("flat = %+v, err = %v", flat, err)
	}
	flat, err = CreateCodecFor[embeddedPointerSource, flatTarget]()(&embeddedPointerSource{EmbeddedBase: &base, Name: "x"})
	if err != nil || *flat != want {
		t.Fatalf("flat = %+v, err = %v", flat, err)
	}
	flat, err = CreateCodecFor[embeddedPointerSource, flatTarget]()(&embeddedPointerSource{Name: "x"})
	if err != nil || *flat != (flatTarget{Name: "x"}) {
		t.Fatalf("flat = %+v, err = %v", flat, err)
	}

	embedded, err := CreateCodecFor[flatTarget, embeddedTarget]()(&want)
	if err != nil || embedded.ID != 7 || embedded.Owner != "ann" || embedded.Name != "x" {
		t.Fatalf("embedded = %+v, err = %v", embedded, err)
	}
	pointer, err := CreateCodecFor[flatTarget, embeddedPointerTarget]()(&want)
	if err != nil || pointer.EmbeddedBaseDTO == nil || pointer.ID != 7 || pointer.Name != "x" {
		t.Fatalf("pointer = %+v, err = %v", pointer, err)
	}

	shadowed, err := CreateCodecFor[shadowedSource, flatTarget]()(&shadowedSource{EmbeddedBase: base, ID: 9})
	if err != nil || shadowed.ID != 9 || shadowed.Owner != "ann" {
		t.Fatalf("shadowed = %+v, err = %v", shadowed, err)
	}
}

func TestEmbeddedStructsInLists(t *testing.T) {
	in := []*embeddedPointerSource{{EmbeddedBase: &EmbeddedBase{ID: 1, Owner: "ann"}, Name: "a"}, {Name: "b"}, nil}
	out, err := CreateCodecFor[[]*embeddedPointerSource, []*flatTarget]()(&in)
	if err != nil {
		t.Fatal(err)
	}
	if got := *out; *got[0] != (flatTarget{ID: 1, Owner: "ann", Name: "a"}) || *got[1] != (flatTarget{Name: "b"}) || got[2] != nil {
		t.Fatalf("out = %+v", got)
	}

	values, err := CreateCodecFor[map[string]*embeddedSource, map[string]*flatTarget]()(&map[string]*embeddedSource{"a": {Name: "a"}, "nil": nil})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := (*values)["nil"]; !ok || got != nil || (*values)["a"].Name != "a" {
		t.Fatalf("values = %+v", *values)
	}
}
