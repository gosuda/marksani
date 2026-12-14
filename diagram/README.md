# Diagram fences

Set `Renderer.D2` to `d2.Engine{}` from the separate `diagram/d2` module.
Pass `Render` a closed fence with language `d2`. On failure, show the
original bytes from `LiteralError.Source`, which borrows the input slice.
Treat SVG as untrusted. Checking the root, closing tags and viewBox does
not sanitize it. Engines must return one SVG element without a prologue,
with a space-separated numeric viewBox and only whitespace after the root.

The D2 adapter renders a single board with Dagre. Fences with multiple
boards or a different layout engine fall back to the original source.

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

## Mermaid release prerequisite

`diagram/mermaid` is a separate module excluded from the root build. It is not released or verified against a published engine.

`github.com/gosuda/elegant-mermaid` v0.1.0 must tag the root module at `de93064fa5b6c586ea001ae9752bb9ede5bcb338` or a compatible commit with `go.mod`, root package `mermaid`, all internal packages and embedded assets, `RenderSVGSource(context.Context, []byte, SVGOptions) ([]byte, error)`, `SVGOptions.LayoutOptions`, `LayoutOptions.Profile`, `LayoutOptions.Limits`, `ProfileVector`, `Limits.MaxNodes`, `Limits.MaxEdges`, `Limits.MaxTextBytes` and SVG output retaining a numeric `viewBox`.

After the owner publishes the tag, require v0.1.0 in `diagram/mermaid`,
run `go mod tidy` and test that module separately.
