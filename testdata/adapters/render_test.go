package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/diagram"
	"github.com/gosuda/marksani/diagram/d2"
	"github.com/gosuda/marksani/diagram/mermaid"
)

type counted struct {
	diagram.Engine
	calls atomic.Int32
}

func (e *counted) SVG(ctx context.Context, source []byte) ([]byte, error) {
	e.calls.Add(1)
	return e.Engine.SVG(ctx, source)
}

func TestSealedDiagrams(t *testing.T) {
	for _, tc := range []struct {
		lang, source, refused string
		engine                diagram.Engine
	}{
		{"d2", "incoming -> outgoing\n", "a; steps: { next: { b } }\n", d2.Engine{}},
		{"mermaid", "flowchart LR\n incoming --> outgoing\n", "not a diagram\n", mermaid.Engine{}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			engine := &counted{Engine: tc.engine}
			var renderer diagram.Renderer
			if tc.lang == "d2" {
				renderer.D2 = engine
			} else {
				renderer.Mermaid = engine
			}
			fence := seal(t, tc.lang, tc.source)
			first := draw(t, renderer, fence)
			if engine.calls.Load() != 1 {
				t.Fatal("expected one layout for one seal")
			}
			saved := bytes.Clone(first.SVG)
			t.Run("overlap", func(t *testing.T) {
				for _, label := range []string{"sourceA", "sourceB"} {
					t.Run(label, func(t *testing.T) {
						t.Parallel()
						next := fence
						next.Source = bytes.ReplaceAll(fence.Source, []byte("incoming"), []byte(label))
						draw(t, renderer, next)
					})
				}
			})
			if !bytes.Equal(saved, first.SVG) {
				t.Fatal("later layout changed the first SVG")
			}
			bad := seal(t, tc.lang, tc.refused)
			fig, err := renderer.Render(t.Context(), bad)
			var literal *diagram.LiteralError
			if !errors.As(err, &literal) || string(literal.Source) != tc.refused || fig.SVG != nil || fig.Width != 0 || fig.Height != 0 {
				t.Fatalf("expected literal refusal, got %d SVG bytes and %v", len(fig.SVG), err)
			}
		})
	}
}

func seal(t *testing.T, lang, source string) diagram.Fence {
	t.Helper()
	text := []byte("~~~" + lang + "\n" + source + "~~~")
	var sealed []marksani.Block
	var tail []marksani.Block
	stream := marksani.NewStream("fence", bytes.NewReader(text), func(p marksani.Patch) error {
		sealed = append(sealed, p.Sealed...)
		tail = p.Tail
		return nil
	})
	for _, step := range []struct {
		input string
		state marksani.Fence
	}{
		{"~~~" + lang + "\n" + source, marksani.OpenFence},
		{"~~~", marksani.OpenFence},
	} {
		if err := stream.Feed([]byte(step.input)); err != nil {
			t.Fatal(err)
		}
		if err := stream.Preview(); err != nil {
			t.Fatal(err)
		}
		if len(sealed) != 0 || len(tail) != 1 || tail[0].Fence != step.state {
			t.Fatalf("unexpected preview %+v", tail)
		}
	}
	if err := stream.Finish(); err != nil {
		t.Fatal(err)
	}
	if len(sealed) != 1 || !errors.Is(stream.Finish(), marksani.ErrFinished) {
		t.Fatal("expected a single delivery at EOF")
	}
	block := sealed[0]
	var body strings.Builder
	for _, run := range block.Runs {
		body.WriteString(run.Text)
	}
	if block.Kind != marksani.Diagram || block.Fence != marksani.ClosedFence || block.Language != lang || body.String() != source {
		t.Fatalf("wrong sealed diagram %+v", block)
	}
	return diagram.Fence{Language: block.Language, Source: []byte(body.String()), Closed: true}
}

func draw(t *testing.T, r diagram.Renderer, f diagram.Fence) diagram.Figure {
	t.Helper()
	fig, err := r.Render(t.Context(), f)
	if err != nil || len(fig.SVG) == 0 || !(fig.Width > 0 && fig.Height > 0) || math.IsInf(fig.Width, 0) || math.IsInf(fig.Height, 0) {
		t.Fatalf("invalid figure %g by %g, %d bytes, %v", fig.Width, fig.Height, len(fig.SVG), err)
	}
	return fig
}
