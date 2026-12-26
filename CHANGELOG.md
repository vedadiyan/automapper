# Changelog

## 1.1.0 - 2026-12-27

### Added

- More tests, an example, CI and project documents.

### Fixed

- A slice that is shorter than a target array with the same type of items no longer causes a panic. The rest of the array is set to zero.

## 1.0.0 - 2026-12-27

### Added

- Fields of embedded structs are mapped like fields of the outer struct.
- Documentation comments.

### Changed

- Lists and maps are mapped faster.

### Fixed

- Items of a list or a map could share data with each other.
- Pointers in fields, lists and maps, including nil, are mapped correctly.
