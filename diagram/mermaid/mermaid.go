package mermaid

import (
	"context"
	"fmt"

	mermaid "github.com/gosuda/elegant-mermaid"
)

const (
	// MaxNodes is the number of nodes a diagram may declare.
	MaxNodes = 1000
	// MaxEdges is the number of edges a diagram may declare.
	MaxEdges = 2000
	// MaxTextBytes is the number of label bytes a diagram may hold.
	MaxTextBytes = 64 << 10
)

type Options struct {
	Theme      string
	Background string
	Config     []byte
}

type Engine struct{}

func (Engine) SVG(ctx context.Context, source []byte, options ...Options) ([]byte, error) {
	opts := mermaid.SVGOptions{
		Profile: mermaid.ProfileVector,
		Limits:  mermaid.Limits{MaxNodes: MaxNodes, MaxEdges: MaxEdges, MaxTextBytes: MaxTextBytes},
	}
	if len(options) > 0 {
		opts.Theme = options[0].Theme
		opts.Background = options[0].Background
		opts.Config = options[0].Config
	}
	svg, err := mermaid.RenderSVGSource(ctx, source, opts)
	if err != nil {
		return nil, fmt.Errorf("draw mermaid: %w", err)
	}
	return svg, nil
}
