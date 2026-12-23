package diagram

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

type engineFunc func(context.Context, []byte) ([]byte, error)

func (fn engineFunc) SVG(ctx context.Context, src []byte) ([]byte, error) {
	return fn(ctx, src)
}

const sampleSVG = `<svg viewBox="-12.5 0 42.5 17"></svg>`

var languages = []string{"d2", "mermaid"}

func renderer(language string, engine Engine) Renderer {
	if language == "d2" {
		return Renderer{D2: engine}
	}
	return Renderer{Mermaid: engine}
}

func fence(language string, source []byte) Fence {
	return Fence{Language: language, Source: source, Closed: true}
}

func budget(language string) int {
	if language == "d2" {
		return MaxSVGBytes / 2048
	}
	return MaxSourceBytes
}

func deadlineEngine(t *testing.T, language string, source []byte) engineFunc {
	return engineFunc(func(ctx context.Context, got []byte) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > Timeout || !bytes.Equal(got, source) {
			t.Errorf("%s: missing deadline or changed input", language)
		}
		return []byte(sampleSVG), nil
	})
}

func TestClosedFence(t *testing.T) {
	for _, language := range languages {
		source := bytes.Repeat([]byte("a"), budget(language))
		r := renderer(language, deadlineEngine(t, language, source))
		for range 2 {
			got, err := r.Render(t.Context(), fence(language, source))
			if err != nil || string(got.SVG) != sampleSVG || got.Width != 42.5 || got.Height != 17 {
				t.Fatalf("%s: figure = %+v, error = %v", language, got, err)
			}
		}
	}
}

func TestSourceBudgets(t *testing.T) {
	reached := 0
	engine := engineFunc(func(context.Context, []byte) ([]byte, error) {
		reached++
		return []byte(sampleSVG), nil
	})
	for _, tc := range []struct {
		language string
		size     int
		refused  bool
	}{
		{"d2", budget("d2"), false},
		{"d2", budget("d2") + 1, true},
		{"mermaid", budget("d2") + 1, false},
		{"mermaid", budget("mermaid"), false},
		{"mermaid", budget("mermaid") + 1, true},
	} {
		source := make([]byte, tc.size)
		figure, err := renderer(tc.language, engine).Render(t.Context(), fence(tc.language, source))
		if !tc.refused {
			if err != nil || string(figure.SVG) != sampleSVG {
				t.Errorf("%s with %d bytes: figure = %+v, error = %v", tc.language, tc.size, figure, err)
			}
			continue
		}
		checkLiteral(t, figure, err, source, ErrSourceLimit)
	}
	if reached != 3 {
		t.Errorf("layout ran %d times, want 3", reached)
	}
}

func TestRefusalBeforeLayout(t *testing.T) {
	expired, cancel := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer cancel()
	engine := engineFunc(func(context.Context, []byte) ([]byte, error) {
		t.Error("refused source reached layout")
		return nil, nil
	})
	src := []byte("a -> b\r\n\xff")
	for _, language := range languages {
		for _, tc := range []struct {
			ctx   context.Context
			fence Fence
			want  error
		}{
			{t.Context(), Fence{language, src, false}, ErrOpenFence},
			{t.Context(), fence(language, make([]byte, MaxSourceBytes+1)), ErrSourceLimit},
			{expired, fence(language, src), context.DeadlineExceeded},
		} {
			figure, err := renderer(language, engine).Render(tc.ctx, tc.fence)
			checkLiteral(t, figure, err, tc.fence.Source, tc.want)
		}
		figure, err := (Renderer{}).Render(t.Context(), fence(language, src))
		checkLiteral(t, figure, err, src, ErrUnsupported)
		figure, err = (Renderer{D2: engine, Mermaid: engine}).Render(t.Context(), Fence{"dot", src, true})
		checkLiteral(t, figure, err, src, ErrUnsupported)
	}
}

func TestRefusalAfterLayout(t *testing.T) {
	for _, language := range languages {
		for _, tc := range []struct {
			svg  []byte
			want error
		}{
			{make([]byte, MaxSVGBytes+1), ErrOutputLimit},
			{[]byte(`<svg viewBox="bad 0 42 17"/>`), ErrViewBox},
			{[]byte(`<svg viewBox="0 NaN 42 17"/>`), ErrViewBox},
			{[]byte(`<svg viewBox="-Inf 0 42 17"/>`), ErrViewBox},
			{[]byte(`<svg viewBox="0 0 42 0"/>`), ErrViewBox},
			{[]byte(`<svg viewBox="0 0 NaN 7"/>`), ErrViewBox},
			{nil, context.Canceled},
		} {
			ctx, cancel := context.WithCancel(t.Context())
			r := renderer(language, engineFunc(func(context.Context, []byte) ([]byte, error) {
				if tc.svg == nil {
					cancel()
				}
				return tc.svg, nil
			}))
			source := []byte("a -> b")
			figure, err := r.Render(ctx, fence(language, source))
			checkLiteral(t, figure, err, source, tc.want)
			if errors.Is(err, ErrInvalidSVG) != errors.Is(tc.want, ErrViewBox) {
				t.Errorf("%s: unexpected SVG classification for %v", language, err)
			}
			cancel()
		}
	}
}

func checkLiteral(t *testing.T, figure Figure, err error, src []byte, want error) {
	t.Helper()
	literal, ok := errors.AsType[*LiteralError](err)
	if !ok || !bytes.Equal(literal.Source, src) || !errors.Is(err, want) || figure.SVG != nil {
		t.Fatalf("want literal source and %v, got %v", want, err)
	}
}
