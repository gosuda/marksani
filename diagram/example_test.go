package diagram_test

import (
	"context"
	"fmt"
	"os"

	"github.com/gosuda/marksani/diagram"
)

type exampleEngine struct{}

func (exampleEngine) SVG(context.Context, []byte) ([]byte, error) {
	return []byte(`<svg viewBox="-12.5 0 42.5 17"></svg>`), nil
}

func ExampleRenderer_Render() {
	renderer := diagram.Renderer{D2: exampleEngine{}}
	figure, err := renderer.Render(context.Background(), diagram.Fence{
		Language: "d2", Source: []byte("a -> b"), Closed: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, _ = fmt.Fprintln(os.Stdout, figure.Width, figure.Height)
	// Output:
	// 42.5 17
}
