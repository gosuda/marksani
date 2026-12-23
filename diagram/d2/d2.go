package d2

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"

	"github.com/d2lang/d2/d2graph"
	"github.com/d2lang/d2/d2layouts/d2dagrelayout"
	"github.com/d2lang/d2/d2lib"
	"github.com/d2lang/d2/d2renderers/d2svg"
	"github.com/d2lang/d2/d2target"
)

type Engine struct{}

type deniedFS struct{}

func (deniedFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

func (Engine) SVG(ctx context.Context, source []byte) ([]byte, error) {
	board, _, err := d2lib.Compile(ctx, string(source), &d2lib.CompileOptions{
		InputPath: "figure.d2",
		FS:        deniedFS{},
		Logger:    slog.New(slog.DiscardHandler),
		LayoutResolver: func(name string) (d2graph.LayoutGraph, error) {
			if !strings.EqualFold(name, "dagre") {
				return nil, fmt.Errorf("unsupported D2 layout engine %q", name)
			}
			return d2dagrelayout.DefaultLayout, nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("compile d2: %w", err)
	}
	if len(board.Layers)+len(board.Scenarios)+len(board.Steps)+len(board.TweenFrames) != 0 {
		return nil, fmt.Errorf("cannot render multiple boards in one D2 figure")
	}
	if cause := ctx.Err(); cause != nil {
		return nil, fmt.Errorf("layout d2: %w", cause)
	}
	return draw(ctx, board)
}

func draw(ctx context.Context, board *d2target.Diagram) ([]byte, error) {
	options := &d2svg.RenderOpts{NoXMLTag: new(true), OmitVersion: new(true)}
	svg, err := d2svg.RenderContext(ctx, board, options)
	if err != nil {
		return nil, fmt.Errorf("draw d2: %w", err)
	}
	return svg, nil
}
