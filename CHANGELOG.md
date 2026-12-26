# Changelog

Marksani is at v0. A minor release may change the Go API and lists the changes here. A patch release keeps the blocks of every corpus input. `DialectRevision` changes whenever a role, limit, grade or healing rule changes; see [dialect.md](dialect.md).

## Unreleased

### Fixed

- When an unresolved reference expires, the stream no longer splits the paragraph after a list or panics.

## v0.1.0

The first tagged release, with `DialectRevision` 1.

### Added

- `NewStream` with `Feed`, `Preview` and `Finish`, delivering immutable `Patch` values with sealed blocks and a replaceable live tail.
- Block roles, inline runs with byte spans for copy, grades and reasons for repaired syntax, and typed diagnostics.
- Exported dialect limits such as `ReferenceWindow`, `MaxRegionBytes` and `StepsPerByte`.
- Exported bounds of the optional packages: `diagram.MaxD2SourceBytes`, `mermaid.MaxNodes`, `mermaid.MaxEdges`, `mermaid.MaxTextBytes` and the `termmath` placement limits.
- An external consumer module under `testdata/consumer` that builds and tests the root package standalone (goldmark v2 is its only external dependency), plus public-API examples and probe tests for the delegated math, diagram and termmath packages.

### Changed

Compared with the untagged code before it:

- Markdown is published as blocks. HTML output is gone: `Render`, `Blocks`, `BlockStream`, `Snapshot`, `Stream.Write` and `Stream.Source` are removed, and `ErrFinished` replaces `ErrClosed`. Use `NewStream` and paint the blocks.
- A stream reads the message from a `SourceStore` that the host provides instead of keeping its own copy.

Compared with the draft v0 contract:

- `Span` offsets and `Patch.Through` are `int`.
- `Block` has `Kind`, `StartNumber`, `Fence` and per-cell `Align` in place of role strings, `Ordered`, `Closed`, `Alignments` and `Body`.
- `Run` has `Kind`, `Style`, `Link`, `Title` and `ImageURL` in place of role lists, `Target` and `Projected`.
- `ErrSource` and `ErrSink` also match `ErrFailed`, and a host failure unwraps to the host error.
