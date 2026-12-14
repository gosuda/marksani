# Marksani

Marksani renders Markdown to HTML in Go. Use `Render` for a complete document or `Stream` to display text as it arrives. Both produce the same final HTML for the same bytes, regardless of where you split the input.

## Install

Use the latest stable Go release (minimum 1.27.5). In an application with a `go.mod`, run:

```sh
go get github.com/gosuda/marksani@latest
```

## Quick start

```go
package main

import (
    "fmt"

    "github.com/gosuda/marksani"
)

func main() {
    fmt.Print(marksani.Render([]byte("# Notes\n")))
}
```

This prints `<h1>Notes</h1>` followed by a newline. The root package uses Goldmark. It needs no server, credentials, fonts, or diagram engine.

## Display a stream

```go
package main

import (
    "fmt"

    "github.com/gosuda/marksani"
)

func main() {
    var stream marksani.Stream
    for _, chunk := range []string{"# Notes\n\nOne **it", "em**."} {
        if _, err := stream.Write([]byte(chunk)); err != nil {
            panic(err)
        }
        view := stream.Snapshot()
        fmt.Printf("Stable: %q Preview: %q\n", view.Committed, view.Tail)
    }
    fmt.Print(stream.Finish().Committed)
    fmt.Printf("Original: %q\n", stream.Source())
}
```

`Committed` is the **entire stable prefix**, not a delta. Append only the part past the previous prefix length. Replace the preview with `Tail`. Snapshots stay valid after later writes. `Finish` sets `Final` and returns the same result on repeat calls. Further writes return `marksani.ErrClosed`.

`Write` copies the input. `Source()` returns a separate copy of all original bytes, including invalid UTF-8 and incomplete markup. Use it for copy or save, not the displayed HTML. Keep each stream on one goroutine and do not copy it after the first write. Separate streams and calls to `Render` can run concurrently.

## Markdown and limits

Ordinary paragraphs and headings can become stable after an empty line. A later line can change the meaning of a list, a reference link, or a code block. Marksani conservatively keeps those regions in the preview until the end of input or the size limit. An unfinished delimiter never adds characters to the source.

The parser receives at most 32 KiB at once. If a pending region exceeds this limit, Marksani emits escaped literal text in bounded pieces through the next empty line. Markdown resumes after that line. References do not cross a literal fallback. The limit applies to pending text, not the whole document.

Within a region the renderer limits the syntax tree to 128 levels, estimates at most 16,384 table cells, and allows 256 KiB of resolved reference destinations and titles. A region that exceeds these limits renders as escaped source. Invalid UTF-8 becomes replacement characters for display only.

`Write` scans new bytes. `Snapshot` renders the pending region on demand. Request snapshots at your display refresh rate rather than after every byte. The stream retains the source and committed HTML. Limit total input in your application if you need a hard memory budget.

Raw HTML is disabled. Treat links and image locations as external content. Rendering Markdown does not grant permission to fetch a URL. Keep HTML fragments in an HTML body context, not in an attribute or script.

## Optional packages

- [Diagram fences](diagram/README.md): D2 and Mermaid adapters live in separate Go modules. Treat their SVG output as untrusted.
- [Math](math/README.md): parse and lay out math with caller-supplied fonts.
- [Terminal math](termmath/README.md): choose terminal output based on available capabilities.

The root renderer does not invoke these packages. A diagram fence renders as code.

## Development

Run `just check` with a C compiler, `just`, a Unix shell with `find`, and `golangci-lint` v2.16.0. It checks formatting, runs `go vet` and the linter, and runs `go test -race ./...`. Run the [adapter checks](diagram/README.md#mermaid) separately.

Work on a branch and open a pull request. For rendering changes, include the input and the expected result.

## License

[Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for attribution.
