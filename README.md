# Marksani

Marksani turns Markdown into structured blocks in Go while the text arrives. Use the blocks to lay out a terminal, a native GUI or a web view. It produces no HTML, and the root package runs no engine and opens no link.

## Install

Use the latest stable Go release (minimum 1.27.5). In an application with a `go.mod`, run:

```sh
go get github.com/gosuda/marksani@latest
```

## Quick start

Retain the bytes of a message, then feed them to a stream. The sink receives the finished blocks before `Finish` returns.

```go
package main

import (
    "bytes"
    "fmt"

    "github.com/gosuda/marksani"
)

func main() {
    src := []byte("## Tea **&amp;** coffee\n")
    sink := func(p marksani.Patch) error {
        for _, block := range p.Sealed {
            for _, run := range block.Runs {
                if run.Style&marksani.Strong != 0 {
                    fmt.Println(run.Text, string(src[run.Span.Start:run.Span.End]))
                }
            }
        }
        return nil
    }
    stream := marksani.NewStream("message-1", bytes.NewReader(src), sink)
    if err := stream.Feed(src); err != nil {
        panic(err)
    }
    if err := stream.Finish(); err != nil {
        panic(err)
    }
}
```

This prints `& &amp;`: the visible character and its original spelling. All spans are half-open byte ranges in the original bytes, not rune indexes or screen coordinates.

`NewStream` takes a generation, a source store and a sink. The generation names the message in every patch; use a new one for each message or replacement. The source store reads the message by byte offset and must already hold a chunk before that chunk is fed. The sink accepts one patch at a time on the calling goroutine.

A fourth argument, one `marksani.Options`, says what the host can present:

```go
stream := marksani.NewStream("message-1", store, sink, marksani.Options{Mermaid: true})
```

`Images`, `D2` and `Mermaid` only decide whether a diagram carries `ReasonEngineAbsent` or `ReasonImagesAbsent`. Without options the host is assumed to have no rasterizer and no diagram engine. No option changes parsing, limits or which targets are allowed: only validated absolute HTTP(S) targets can be opened.

## Read a patch

A view is the sealed blocks followed by the live tail. A patch changes a view in three steps.

1. Check `Generation` and `Base`. `Base` is the revision of the view the patch applies to, and `Revision` is `Base` plus one. The first patch of a generation has base zero. Drop a patch of another generation.
2. Append `Sealed` to the sealed blocks, once, in order. A sealed block never changes and is never delivered again.
3. Replace the whole previous tail with `Tail`. A tail can grow, shrink, change kind or disappear as more text arrives.

`Through` is the number of bytes the view accounts for. It never decreases. The top-level blocks of the view cover every byte up to `Through`, with `Trivia` blocks owning blank lines and link definitions. The final patch has `Final` set, no tail, and covers every byte that was fed. For an empty message it is the only patch and carries no blocks.

Each top-level block has an `ID`: the generation, `#`, and the byte where the block starts. Use it to keep layout and selection when a tail block grows or is sealed.

## Show text while it arrives

`Feed` publishes only sealed blocks. To display the unfinished tail, call `Preview` when the display is ready:

```go
for _, chunk := range chunks {
    if err := stream.Feed(chunk); err != nil {
        panic(err)
    }
    if err := stream.Preview(); err != nil {
        panic(err)
    }
}
```

Each `Preview` parses the unsealed bytes again, so request it at the display refresh rate, not after every byte. It reads at most 8 KiB as Markdown and shows the rest of the tail as literal source. A `Preview` delivers nothing only when the last patch already covers every fed byte. A `Feed` that seals can publish a patch that stops short of the last fed byte; a `Preview` then publishes the rest, even with no byte fed in between. The runnable examples in `example_test.go` show the patches of a whole feed, of chunked previews, and of a failing store or sink.

## Blocks

`Block.Kind` determines which fields a block carries:

| `Block.Kind` | Content |
| --- | --- |
| `Paragraph`, `Heading`, `Rule` | `Paragraph` and `Heading` carry `Runs`; `Heading` also has `Level`, and a rule has no content |
| `Quote`, `OrderedList`, `UnorderedList`, `ListItem` | `Children`. Lists carry `Tight`, ordered lists also carry `StartNumber`. A list item's `Task` is `TaskOpen`, `TaskDone` or empty for an ordinary item. |
| `Table` | Contains a `TableHeader` then `TableRow` entries, with `TableCell` children each holding `Align` and `Runs` |
| `CodeBlock` | `Language`, `Fence` (`OpenFence` or `ClosedFence`; zero for indented code), and `Runs` without fence markers |
| `Diagram` | A closed `mermaid` or `d2` fence of at most 16 KiB with its fence lines: `Language`, `Fence` and source `Runs` |
| `Formula` | Display math on its own: `Fence` and the TeX source in `Runs` |
| `Literal` | Readable source for a raw HTML block, for a definition beyond its limit, when a limit is reached or when block ranges cannot be put in source order |
| `Trivia` | No content. It owns blank lines and link reference definitions. |

`Run.Kind` distinguishes `Text`, `InlineCode`, `SoftBreak`, `HardBreak`, `Image` and `InlineFormula`. Combine `Strong`, `Emphasis`, `Strike` and `Linked` as bits in `Style`. A terminal chooses its own wrapping and attributes. A GUI can retain the same runs for shaping, accessibility and hit testing.

Block `Diagnostics` explain limit and fallback decisions with a `Reason` and a byte span. A table keeps cells beyond its header width and reports `ReasonExcessCells`.

Raw HTML is shown as written and never interpreted: an HTML block is a `Literal` block and inline HTML is a `Text` run. Escape it like any other text. Marksani never opens a link or fetches an image. Only absolute HTTP and HTTPS destinations can populate `Link` or `ImageURL`. Treat text and targets as data, not HTML, terminal escapes or permission to open a resource.

For a nonempty `Run.Link`, group runs by `Run.LinkStart` within the block. It identifies the original opening bracket or angle bracket by byte offset. Two adjacent links can have the same destination. A single styled label can have several runs separated by markup. Preserve the offset across line wrapping and use the individual `Span` values for selection. The hit-testing code in [document_consumer_test.go](document_consumer_test.go) groups runs this way.

Use keyed fields in `Run` and `Block` literals. `Run` holds a slice, so compare runs with `reflect.DeepEqual`.

## Repairs

Unfinished syntax keeps its most plausible reading, in the live tail and after `Finish`. Every run has a `Grade`: `Exact` for authored syntax, `High` for a single supported completion, `Medium` for a plausible reading and `Unsure` for a delimiter left as literal text. A grade above `Exact` comes with a `Reason`, such as `ReasonUnclosedEmphasis`, `ReasonIncompleteLink` or `ReasonUnclosedFence`. A repair never adds source bytes, a link target or a closing fence. An unfinished link shows its label and has no target.

## Copy

`Run.Text` is for display only. Copy from the original bytes that the host retained, using spans:

- A run copies as `src[run.Span.Start:run.Span.End]`. The span covers the original spelling: both bytes of a CRLF ending, the whole entity or escape, and the marker of a line break.
- Inside a text run, each character owns the bytes it displays. Selecting `ell` in `hello world` copies `ell`. A selection endpoint inside an entity, an escape, a line ending shown as one newline, an invalid byte or a replaced character moves to the edge of that unit, which copies whole.
- A code span, formula, line break or image run copies whole. When `Run.Body` is set, the content is the concatenation of those ranges, without quote prefixes or indentation.
- The source of a code block, diagram or formula block is the concatenation of its run spans.
- A selection across runs copies from the first byte it maps to, to the last, including the markup between them.
- A block copies by `Block.Span`, which includes its markers and other hidden syntax. A message copies as all of its bytes.

## Markdown and limits

The dialect is CommonMark with tables, task lists, `~~strikethrough~~`, CJK-aware emphasis and math. Math is `$x$`, `$$x$$`, `\(x\)` or `\[x\]`, so `\[` does not show a literal bracket. Display math cannot contain a blank line. Footnotes, extended autolinks and math code fences are not read. The [dialect](dialect.md) states every reading rule, limit and the v0 compatibility promise; the [changelog](CHANGELOG.md) records each release.

The stream accepts LF, CRLF and bare CR. Ranges refer to the original bytes. A blank line seals paragraphs, headings and rules, and a closing fence seals a top-level code block. Lists, quotes, tables and HTML blocks stay in the tail until a later line shows they ended, and a reference link waits for its definition for up to 16 KiB.

Each boundary is checked against the parser. After a disagreement nothing more is sealed until `Finish`: later blocks stay in the tail and in memory, so the 64 KiB split bounds the parsing but not what is held. The first held block carries `ReasonBoundaryDisagreement`.

| Limit | Value | When it is reached |
| --- | --- | --- |
| Unsealed source | 64 KiB | Split at the last complete line or character, with `ReasonRegionLimit`. A long line continues literally and an open code fence continues as code. After a boundary disagreement the parts stay unsealed until `Finish`. |
| Forward reference | 16 KiB from the opening bracket | The label stays text. |
| Link definitions | 1,024 labels or 64 KiB | Later definitions show as `Literal` blocks. |
| Nesting, nodes, table columns, table cells, diagnostics | 32, 16,384, 256, 4,096, 256 | The region is one `Literal` block with the matching reason. |
| Work | 128 steps per byte plus 1,024 per region, and 48 more per byte when reference links resolve | The region is one `Literal` block with `ReasonStepLimit`. |
| Rich preview | 8 KiB | The rest of the tail is literal. |
| Diagram fence with its fence lines, or formula body | 16 KiB | The source is not offered for rendering. |

A region whose reference links resolve is read twice and gets 48 more steps per byte for the second reading, so messages with citations measure up to about 160 steps per byte. Unfinished syntax is repaired only while the repair leaves 8 steps per byte for the rest of the region; otherwise the delimiter stays text, which can happen in a large paragraph. Each value is an exported constant, such as `marksani.MaxRegionBytes`, and belongs to `DialectRevision`.

## Errors

After `Finish` succeeds, every call returns `marksani.ErrFinished`. A failing source store or sink ends the stream: the call returns an error that matches `ErrSource` or `ErrSink` and `ErrFailed`, unwraps to the host error, and comes back from every later call. To resume, start a stream with a new generation on the same source store, feed the retained bytes as one chunk and call `Finish`. Replace the old view with the new one. A host that cannot replace what it showed, such as one that printed rows, skips as many leading blocks as it has printed: sealed blocks never change, so only their IDs differ.

## Optional packages

- [Diagram fences](diagram/README.md): D2 and Mermaid adapters live in separate Go modules. Treat their SVG output as untrusted.
- [Math](math/README.md): parse and lay out math with caller-supplied fonts.
- [Terminal math](termmath/README.md): choose terminal output based on available capabilities.

The root package does not invoke these packages. Start diagram layout for a sealed `Diagram` block. Start formula layout for a sealed `Formula` block with `Fence == marksani.ClosedFence`, or an `InlineFormula` run whose `Reason` is not `marksani.ReasonUnclosedFormula`.

## Development

Run `just check` with a C compiler, `just`, a Unix shell with `find`, and `golangci-lint` v2.16.0. It checks formatting, runs `go vet` and the linter, and runs `go test -race ./...`. The dependency, licence and replace gates also cover the delegated math, termmath and diagram packages and both nested diagram modules, and `just check` runs the [external consumer module](testdata/consumer/README.md), which proves the root package from a clean module with goldmark v2 as its only external dependency. Run the [adapter checks](diagram/README.md#mermaid) separately.

Work on a branch and open a pull request. For rendering changes, include the Markdown input and its expected meaning. The [example corpus](testdata/corpus/README.md) describes the cases and how to regenerate them. To exercise real fonts, follow the [math font setup](math/README.md#drawing).

## License

[Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for attribution.
