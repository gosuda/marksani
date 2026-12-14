package mermaid

import (
	"context"
	"fmt"

	mermaid "github.com/gosuda/elegant-mermaid"
)

type Engine struct{}

func (Engine) SVG(ctx context.Context, source []byte) ([]byte, error) {
	svg, err := mermaid.RenderSVGSource(ctx, source, mermaid.SVGOptions{
		LayoutOptions: mermaid.LayoutOptions{
			Profile: mermaid.ProfileVector,
			Limits:  mermaid.Limits{MaxNodes: 1000, MaxEdges: 2000, MaxTextBytes: 64 << 10},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("draw mermaid: %w", err)
	}
	return svg, nil
}
