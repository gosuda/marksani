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

func TestClosedFence(t *testing.T) {
	const svg = `<svg viewBox="-12.5 0 42.5 17"></svg>`
	fence := Fence{Language: "mermaid", Source: bytes.Repeat([]byte("a"), 16<<10), Closed: true}
	r := Renderer{Mermaid: engineFunc(func(ctx context.Context, src []byte) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second || !bytes.Equal(src, fence.Source) {
			t.Error("missing deadline or changed input")
		}
		return []byte(svg), nil
	})}
	for range 2 {
		got, err := r.Render(t.Context(), fence)
		if err != nil || string(got.SVG) != svg || got.Width != 42.5 || got.Height != 17 {
			t.Fatalf("figure = %+v, error = %v", got, err)
		}
	}
}

func TestRefusalBeforeLayout(t *testing.T) {
	expired, cancel := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer cancel()
	engine := engineFunc(func(context.Context, []byte) ([]byte, error) {
		t.Error("refused source reached layout")
		return nil, nil
	})
	r := Renderer{D2: engine, Mermaid: engine}
	src := []byte("a -> b\r\n\xff")
	for _, tc := range []struct {
		ctx   context.Context
		fence Fence
		want  error
	}{
		{t.Context(), Fence{"d2", src, false}, ErrOpenFence},
		{t.Context(), Fence{"dot", src, true}, ErrUnsupported},
		{t.Context(), Fence{"d2", make([]byte, 16<<10+1), true}, ErrSourceLimit},
		{expired, Fence{"mermaid", src, true}, context.DeadlineExceeded},
	} {
		figure, err := r.Render(tc.ctx, tc.fence)
		checkLiteral(t, figure, err, tc.fence.Source, tc.want)
	}
}

func TestRefusalAfterLayout(t *testing.T) {
	fence := Fence{"d2", []byte("a -> b"), true}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, tc := range []struct {
		svg  []byte
		want error
	}{
		{make([]byte, 16<<20+1), ErrOutputLimit},
		{[]byte(`<svg viewBox="bad 0 42 17"/>`), ErrViewBox},
		{[]byte(`<svg viewBox="0 NaN 42 17"/>`), ErrViewBox},
		{[]byte(`<svg viewBox="-Inf 0 42 17"/>`), ErrViewBox},
		{[]byte(`<svg viewBox="0 0 42 0"/>`), ErrViewBox},
		{[]byte(`<svg viewBox="0 0 NaN 7"/>`), ErrViewBox},
		{nil, context.Canceled},
	} {
		r := Renderer{D2: engineFunc(func(context.Context, []byte) ([]byte, error) {
			if tc.svg == nil {
				cancel()
			}
			return tc.svg, nil
		})}
		figure, err := r.Render(ctx, fence)
		checkLiteral(t, figure, err, fence.Source, tc.want)
		if errors.Is(err, ErrInvalidSVG) != errors.Is(tc.want, ErrViewBox) {
			t.Errorf("unexpected SVG classification for %v", err)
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
