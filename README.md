# mendmark

A Go library in development for rendering Markdown as a language model writes it.

There is no usable renderer yet. The goal is to display incomplete Markdown
without changing blocks the reader has already seen and to keep the original
bytes available for copying.

- **Status:** The root package declares no API.
- **Dependencies:** The Go module has none.

From the repository root, you can inspect the module and package:

```sh
go list -m
# github.com/gosuda/mendmark
go list -f '{{.Name}}' .
# mendmark
```

## Install

There is nothing to install in an application yet. To work on the source,
use Go 1.27.5 or later, a C compiler for the race detector, `just`, and a
Unix shell with `find` (Git Bash on Windows). Install `golangci-lint` v2
for the optional lint step.

## Quick start

Run the checks from the repository root:

```sh
just check
```

## Features

The planned renderer has six requirements. None is implemented yet.

1. The same bytes must produce the same result however the stream splits them.
2. Once the renderer commits a block, later input must never change it.
3. The finished stream must match rendering the whole input at once.
4. Every input must render, including malformed and incomplete Markdown.
5. Copying must return the original source bytes, including any mistakes.
6. The renderer must bound the work it does on untrusted input.

## Usage

You can build the empty package with `go build ./...`. There is no render
function to call. For example, if a stream ends halfway through a link,
the intended behavior is to choose the most likely reading and grade its
confidence. Only very uncertain cases should appear as literal text.

## Development

`just check` checks formatting without rewriting files, runs `go vet`,
runs `golangci-lint` if available, and runs `go test -race ./...`.
It reports when it skips lint. The package has no tests yet.

### Contributing

Work on a branch, run `just check`, and open a pull request. For a change
to rendering behavior, include an input and the result you expect.

## License

[Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for attribution.
