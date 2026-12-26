package automapper_test

import (
	"fmt"

	mapper "github.com/vedadiyan/automapper"
)

type (
	User struct {
		UserID int `mapper:"ID"`
		Name   string
		Tags   []string
		Secret string `mapper:"-"`
	}

	UserDTO struct {
		ID     int64
		Name   string
		Tags   []string
		Secret string
	}
)

func ExampleCreateCodecFor() {
	mapUser := mapper.CreateCodecFor[User, UserDTO]()

	out, err := mapUser(&User{UserID: 42, Name: "Ann", Tags: []string{"a"}, Secret: "x"})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%+v\n", *out)
	// Output: {ID:42 Name:Ann Tags:[a] Secret:}
}
