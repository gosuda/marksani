# Marksani

Marksani turns Markdown into structured blocks or HTML in Go. Use blocks to lay out a terminal or native GUI without parsing HTML. The two outputs share Markdown rules and streaming boundaries.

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

## Read blocks without HTML

```go
package main

import (
    "fmt"

    "github.com/gosuda/marksani"
)

func main() {
    src := []byte("## Tea **&amp;** coffee\n")
    for _, block := range marksani.Blocks(src) {
        for _, run := range block.Runs {
            if run.Style&marksani.Strong != 0 {
                fmt.Println(run.Text, string(src[run.Span.Start:run.Span.End]))
            }
        }
    }
}
```

This prints `& &amp;`: the visible character and its original spelling. All spans are half-open byte ranges in the original input, not rune indexes or screen coordinates.

`Block.Kind` determines which fields a block carries:

| `Block.Kind` | Content |
| --- | --- |
| `Paragraph`, `Heading`, `Rule` | `Paragraph` and `Heading` carry `Runs`; `Heading` also has `Level`, and a rule has no content |
| `Quote`, `OrderedList`, `UnorderedList`, `ListItem` | `Children`. Lists carry `Tight`, ordered lists also carry `Start`. A list item's `Task` is `TaskOpen`, `TaskDone` or empty for an ordinary item. |
| `Table` | Contains a `TableHeader` then `TableRow` entries, with `TableCell` children each holding `Align` and `Runs`. Unescaped pipes inside matched inline code spans stay inside the cell. |
| `CodeBlock` | `Language`, `Fence` (`OpenFence` or `ClosedFence`; zero for indented code), and `Runs` without fence markers |
| `DisplayMath` | `Runs` containing the TeX formula body without `$`, `\[`, `\begin` or fence delimiters |
| `Literal` | Readable source when a limit is reached or when block ranges cannot be put in source order |

A literal block keeps the first line’s indentation but excludes an enclosing quote or list marker and its separator.

`Run.Kind` distinguishes `Text`, `InlineCode`, `InlineMath`, `SoftBreak`, `HardBreak`, `Image` and (in an unfinished preview) `PendingImage`. Combine `Strong`, `Emphasis` and `Strike` as bits in `Style`. In an unfinished preview, `Run.PendingLink` marks a `[label](...` run whose destination has not closed yet while keeping `Run.Link` empty. A terminal chooses its own wrapping and attributes. A GUI can retain the same runs for shaping, accessibility and hit testing.

Raw HTML tags do not become controls. Marksani never opens a link or fetches an image. Only absolute HTTP and HTTPS destinations can populate `Link` or `ImageURL`. Treat text and targets as data, not HTML, terminal escapes or permission to open a resource.

For a nonempty `Run.Link` (or when `Run.PendingLink` is set), group runs by `Run.LinkStart` within the document. It identifies the original opening bracket or angle bracket by byte offset. Two adjacent links can have the same destination. A single styled label can have several runs separated by markup. Preserve the offset across line wrapping and use the individual `Span` values for selection. See the [hit testing example](document_consumer_test.go).

`LinkStart` and `PendingLink` add fields to `Run`. Use keyed fields in `Run` literals. Positional literals need to be updated.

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

`Committed` is the **entire stable prefix**, not a delta. Append only the part past the previous prefix length. Replace the preview with `Tail`. While the stream is still open, `Tail` (and the one-shot `Preview` and `PreviewBlocks` helpers) applies provisional `H1`–`H24` self-healing repairs at the active frontier—closing unfinished emphasis, strikes, inline code, links, images, and math, hiding incomplete trailing HTML tags, and stabilizing tentative setext underlines, list comparisons, and header-plus-row partial tables—without altering `Source()` or any committed bytes. Snapshots stay valid after later writes. `Finish` sets `Final`, drops provisional repairs so the output matches `Render` and `Blocks`, and returns the same result on repeat calls. Further writes return `marksani.ErrClosed`.

`Write` copies the input. `Source()` returns a separate copy of all original bytes, including invalid UTF-8 and incomplete markup. Use it for copy or save, not the displayed HTML. Keep each stream on one goroutine and do not copy it after the first write. Separate streams and calls to `Render` can run concurrently.

### Stream blocks

Use a zero-value `BlockStream` for non-HTML output. Call `Write` as bytes arrive and `Preview` when the display is ready. Append `Patch.Sealed` once and replace the entire previous preview with `Patch.Tail`. Unlike `Snapshot.Committed`, `Sealed` contains only the new blocks since the last delivery.

Call `Finish` and apply that patch too. It has `Final` set and no tail. Reading again never repeats a sealed block. `Through` counts accepted bytes, including hidden markup. `Source()` returns a copy of those bytes. Each stream has one writer. Returned blocks belong to the caller and can outlive the stream.

For example, the first empty line in `# Title\n\n[guide][r]` lets the heading enter scrollback. A later `\n\n[r]: https://example.org/` resolves the preview link without printing the heading again.

A fence can look closed at the end of a chunk. If the next chunk adds text on that line, the apparent closer becomes code again. Keep the reading position by source byte, not by row number. For a diagram, reserve space in the preview but start layout only when a `CodeBlock` in `Sealed` has `Fence == marksani.ClosedFence`. Fit the result or the original code into that space. See the [streaming consumer tests](document_consumer_test.go).

## Markdown and limits

The renderer accepts LF, CRLF and bare CR. Ranges refer to the original bytes, including both bytes of CRLF. A trailing CR can still pair with the next byte. Ordinary paragraphs and headings can become stable after a blank line, including a line of only spaces or tabs. A comparison such as `x < y` permits a commit at that boundary. A later line can change the meaning of a list, a reference link, a multiline math block, or a code block. Marksani conservatively keeps those regions in the preview until the end of input or the size limit. An unfinished delimiter never adds characters to the source.

Inline math recognizes `$...$` (with currency, numeric, shell-variable, backtick, link, and 4 KiB guards) and `\(...\)`, rendering `<span class="math-inline">...</span>` in HTML and `InlineMath` runs in blocks. Display math recognizes `$$...$$`, `\[...\]`, `\begin{equation|equation*|align|align*|gather|gather*}...\end{...}`, and `math`, `latex`, `tex`, or `katex` fenced blocks, rendering `<div class="math-display">...</div>` in HTML and `DisplayMath` blocks.

The parser receives at most 32 KiB at once. If a pending region exceeds this limit, HTML uses escaped literal text in bounded pieces through the next empty line, while the structured reader uses literal blocks. Markdown resumes after that line. References do not cross a literal fallback. The limit applies to pending text, not the whole document.

Within a region the renderer limits the syntax tree to 128 levels, estimates at most 16,384 table cells, and allows 256 KiB of resolved reference destinations and titles. A region that exceeds these limits renders as escaped source in HTML and as a literal block in the structured reader. Each contiguous run of invalid UTF-8 becomes one replacement character for display, even across literal pieces. A continuation piece can cover original bytes without adding visible text.

`Write` scans new bytes. `Snapshot` renders the pending region on demand. Request snapshots at your display refresh rate rather than after every byte. The HTML stream retains the source and committed HTML. The block stream retains the source and undelivered seals. Limit total input in your application if you need a hard memory budget.

Raw HTML is disabled. Treat links and image locations as external content. Rendering Markdown does not grant permission to fetch a URL. Keep HTML fragments in an HTML body context, not in an attribute or script.

## Optional packages

- [Diagram fences](diagram/README.md): D2 and Mermaid adapters live in separate Go modules. Treat their SVG output as untrusted.
- [Math](math/README.md): parse and lay out math with caller-supplied fonts, or expose `Formula.Term()` for terminal linearization.
- [Terminal math](termmath/README.md): choose terminal output based on available capabilities.

The root renderer emits raw TeX inside `InlineMath` and `DisplayMath` without invoking the font layout engine; callers can pass those spans to `math.Parse` and `termmath.Linearize`. A diagram fence renders as code.

## Development

Run `just check` with a C compiler, `just`, a Unix shell with `find`, and `golangci-lint` v2.16.0. It checks formatting, runs `go vet` and the linter, and runs `go test -race ./...`. Run the [adapter checks](diagram/README.md#mermaid) separately.

Work on a branch and open a pull request. For rendering changes, include the Markdown input and its expected meaning. The [example corpus](testdata/corpus/README.md) describes the cases and how to regenerate them. To exercise real fonts, follow the [math font setup](math/README.md#drawing).

## License

Marksani is licensed under the [Apache License, Version 2.0](LICENSE). See [NOTICE](NOTICE) and [LICENSES](LICENSES) for third-party notices and license texts.
