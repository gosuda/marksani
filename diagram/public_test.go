package diagram_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gosuda/marksani/diagram"
)

type publicEngineFunc func(context.Context, []byte) ([]byte, error)

func (fn publicEngineFunc) SVG(ctx context.Context, source []byte) ([]byte, error) {
	return fn(ctx, source)
}

const publicSVG = `<svg viewBox="-12.5 0 42.5 17"></svg>`

func publicFence(language string, source []byte) diagram.Fence {
	return diagram.Fence{Language: language, Source: source, Closed: true}
}

func publicOK(context.Context, []byte) ([]byte, error) { return []byte(publicSVG), nil }

func TestPublicRendererClosedFence(t *testing.T) {
	renderer := diagram.Renderer{D2: publicEngineFunc(publicOK)}
	figure, err := renderer.Render(t.Context(), publicFence("d2", []byte("a -> b")))
	if err != nil || string(figure.SVG) != publicSVG || figure.Width != 42.5 || figure.Height != 17 {
		t.Fatalf("figure = %+v, err = %v", figure, err)
	}
}

func TestPublicRendererRejects(t *testing.T) {
	ok := publicEngineFunc(publicOK)
	for _, tc := range []struct {
		name     string
		renderer diagram.Renderer
		fence    diagram.Fence
		want     error
	}{
		{"open fence", diagram.Renderer{D2: ok}, diagram.Fence{Language: "d2", Source: []byte("a")}, diagram.ErrOpenFence},
		{"unsupported language", diagram.Renderer{D2: ok}, publicFence("plantuml", []byte("a")), diagram.ErrUnsupported},
		{"missing engine", diagram.Renderer{}, publicFence("mermaid", []byte("a")), diagram.ErrUnsupported},
		{"source over limit", diagram.Renderer{Mermaid: ok}, publicFence("mermaid", bytes.Repeat([]byte("a"), diagram.MaxSourceBytes+1)), diagram.ErrSourceLimit},
		{"d2 source over limit", diagram.Renderer{D2: ok}, publicFence("d2", bytes.Repeat([]byte("a"), diagram.MaxD2SourceBytes+1)), diagram.ErrSourceLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.renderer.Render(t.Context(), tc.fence); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPublicRendererOutputLimit(t *testing.T) {
	oversize := publicEngineFunc(func(context.Context, []byte) ([]byte, error) {
		return bytes.Repeat([]byte("a"), diagram.MaxSVGBytes+1), nil
	})
	renderer := diagram.Renderer{D2: oversize}
	if _, err := renderer.Render(t.Context(), publicFence("d2", []byte("a"))); !errors.Is(err, diagram.ErrOutputLimit) {
		t.Fatalf("err = %v, want ErrOutputLimit", err)
	}
}

func TestPublicRendererCancellation(t *testing.T) {
	started := make(chan struct{})
	engine := publicEngineFunc(func(ctx context.Context, _ []byte) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	done := make(chan error, 1)
	go func() {
		_, err := diagram.Renderer{D2: engine}.Render(ctx, publicFence("d2", []byte("a -> b")))
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("engine never started")
	}
	cancel(nil)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Render did not return after cancellation")
	}
}

func awaitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for signal")
	}
}

func awaitError(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for result")
		return nil
	}
}

func TestPublicLimitEngineCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	engine := publicEngineFunc(func(ctx context.Context, _ []byte) ([]byte, error) {
		started <- struct{}{}
		select {
		case <-release:
			return []byte(publicSVG), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	limited := diagram.Limit(engine, 1)
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	first := make(chan error, 1)
	go func() {
		_, err := limited.SVG(ctx, []byte("a"))
		first <- err
	}()
	awaitSignal(t, started)
	waiting, cancelWaiting := context.WithCancelCause(t.Context())
	defer cancelWaiting(nil)
	second := make(chan error, 1)
	go func() {
		_, err := limited.SVG(waiting, []byte("b"))
		second <- err
	}()
	cancelWaiting(nil)
	if err := awaitError(t, second); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting call err = %v, want context.Canceled", err)
	}
	close(release)
	if err := awaitError(t, first); err != nil {
		t.Fatalf("first call err = %v", err)
	}
}
