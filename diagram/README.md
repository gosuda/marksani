# Diagram fences

Set `Renderer.D2` to `d2.Engine{}` from the separate `diagram/d2` module.
Pass `Render` a closed fence with language `d2`. On failure, show the
original bytes from `LiteralError.Source`, which borrows the input slice.
Treat SVG as untrusted. Checking the root, closing tags and viewBox does
not sanitize it. Engines must return one SVG element without a prologue,
with no namespace or the SVG namespace. Include one unqualified `viewBox`
attribute with four decimal numbers separated by XML whitespace. Signs
and exponents are allowed. Width and height must be positive. Only XML
whitespace may follow the root.

Use `errors.Is(err, diagram.ErrInvalidSVG)` for malformed output. A bad
viewport and previously classified structural errors also match
`diagram.ErrViewBox`. Engine errors, cancellation and oversized output
remain distinct.

A successful `Engine.SVG` call transfers its output buffer to the caller.
The engine must stop writing to the buffer. If an engine pools storage,
copy the bytes before returning the storage to the pool. `Figure.SVG`
uses the transferred bytes directly.

The D2 adapter renders a single board with Dagre. Fences with multiple
boards or a different layout engine fall back to the original source.

Install the adapters you need. They are separate modules and can have different versions. To test a specific revision, use the same Git commit instead of `latest` in each command.

```sh
go get github.com/gosuda/marksani/diagram@latest
go get github.com/gosuda/marksani/diagram/d2@latest
go get github.com/gosuda/marksani/diagram/mermaid@latest
```

## Limits

`Render` rejects source over 16 KiB before layout. For D2 the limit is
8 KiB. D2 v0.11.0 produced 1,736 SVG bytes for `a`, 2,849 for `a->b`,
and 76,095 for 256 copies of `a->b` followed by a newline each. We round
the largest observed ratio up to 2,048 SVG bytes per source byte and
divide the 16 MiB output budget by it. This estimate is not a guarantee.
The engine allocates its output before `Render` can reject oversized SVG.

`Render` stops waiting after two seconds or at the caller's earlier
cancellation or deadline. It discards late results. Stopping the engine
itself is cooperative: an engine that ignores cancellation may continue
using CPU and memory indefinitely. Engines must tolerate overlapping calls.
Use process isolation for hard CPU and memory limits.

To cap active layouts, create a wrapper once with `diagram.Limit(engine, 2)`
and share it across renderers. A waiting request can time out or be canceled.
Once a call starts, its slot stays occupied until the engine returns, even
if the caller has already stopped waiting. The limit covers engine calls.
It does not cap waiting requests or SVG validation.

## Mermaid

Set `Renderer.Mermaid` to `mermaid.Engine{}` from the separate `diagram/mermaid` module. Its Go module pins an Elegant Mermaid revision. Neither adapter is required to render Markdown.

Run `go -C diagram/mermaid test -race ./...` and `go -C diagram/d2 test -race ./...` from the repository root to check the adapters.
