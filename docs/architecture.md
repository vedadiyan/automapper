# Architecture

Automapper analyzes a pair of types once and returns a codec, which is a function that maps values.

| File | Content |
|---|---|
| `codec.go` | Codecs for structs, lists, maps and values, and custom codecs |
| `type.go` | `RType`, a type with the type its pointers lead to, and the check for recursive types |
| `value.go` | `RValue`, a value with the value its pointers lead to |

## Creating a codec

`CreateCodec` asks each factory in turn for a codec: custom, assignable, convertible, struct, list and map. The first one that supports the types is used. Structs, lists and maps ask for the codecs of their fields, items, keys and values.

Embedded structs are resolved here, so they cost nothing when values are mapped. Fields that cannot be mapped are left out.

## Mapping

A codec only follows pointers and calls the codecs created before. It has no state, so it can be used by several goroutines.

## Custom codecs

The list of custom codecs is replaced as a whole and read without a lock. A change does not affect codecs that already exist.
