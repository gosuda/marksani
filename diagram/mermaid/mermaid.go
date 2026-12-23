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

type Engine struct{}

func (Engine) SVG(ctx context.Context, source []byte) ([]byte, error) {
	svg, err := mermaid.RenderSVGSource(ctx, source, mermaid.SVGOptions{
		Profile: mermaid.ProfileVector,
		Limits:  mermaid.Limits{MaxNodes: MaxNodes, MaxEdges: MaxEdges, MaxTextBytes: MaxTextBytes},
	})
	if err != nil {
		return nil, fmt.Errorf("draw mermaid: %w", err)
	}
	return svg, nil
}
