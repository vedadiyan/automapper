# Security self-assessment

Written by the project. It is not an independent audit.

## Metadata

| | |
|---|---|
| Software | https://github.com/vedadiyan/automapper |
| Language | Go |
| Security provider | No. Automapper is a library for converting values |
| Dependencies | `go.mod`. An SBOM is attached to each release |

## Overview

Automapper copies values between Go types. It runs inside the process of the application, with the same permissions.

### Actors

- **The application** chooses the types and is trusted.
- **Values** can come from outside and are not trusted.

### Goals

- Only fields that exist in both types are copied.
- Fields with the tag `mapper:"-"` are not copied.

### Non-goals

- Validation of values.
- Hiding fields that have the same name in both types. Leave them out of the target, or use the tag.

## Security functions

- Values cannot choose the types they are mapped to.
- Recursive types are rejected, so mapping always ends.

## Known risks

- Slices, maps and pointers of the same type are shared with the source, not copied. A change to one is visible in the other.
- Conversions follow the rules of Go: large numbers are cut off without an error.

## Development practices

Pull requests are tested with the race detector, vetted, and scanned with `govulncheck` and CodeQL. Dependabot proposes updates. CI actions are pinned to commits. Releases have a signed provenance attestation.

## Security issues

See [SECURITY.md](../SECURITY.md).
