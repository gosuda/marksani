package d2_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/d2lang/d2/d2target"
	"github.com/gosuda/marksani/diagram/d2"
)

func publicDraw(t *testing.T, ctx context.Context, source string, options ...d2.Options) ([]byte, error) {
	t.Helper()
	done := make(chan struct {
		svg []byte
		err error
	}, 1)
	go func() {
		svg, err := (d2.Engine{}).SVG(ctx, []byte(source), options...)
		done <- struct {
			svg []byte
			err error
		}{svg, err}
	}()
	select {
	case out := <-done:
		return out.svg, out.err
	case <-time.After(30 * time.Second):
		t.Fatal("engine did not return within 30s")
		return nil, nil
	}
}

func TestPublicEngineDrawsLabel(t *testing.T) {
	svg, err := publicDraw(t, t.Context(), "incoming -> outgoing")
	if err != nil || !bytes.HasPrefix(svg, []byte("<svg ")) || !bytes.Contains(svg, []byte("incoming")) {
		t.Fatalf("svg prefix = %.20q, err = %v", svg, err)
	}
}

func TestPublicEngineCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(nil)
	svg, err := publicDraw(t, ctx, "a -> b")
	if err == nil || len(svg) != 0 {
		t.Fatalf("expected refusal and no SVG, got %d bytes, err = %v", len(svg), err)
	}
}

func TestPublicEngineRejectsImport(t *testing.T) {
	svg, err := publicDraw(t, t.Context(), "other: @other.d2")
	if err == nil || len(svg) != 0 {
		t.Fatalf("expected import refusal and no SVG, got %d bytes, err = %v", len(svg), err)
	}
}

func TestPublicEngineThemeOverride(t *testing.T) {
	color := "#123456"
	svg, err := publicDraw(t, t.Context(), "a -> b", d2.Options{ThemeOverrides: &d2target.ThemeOverrides{N7: &color}})
	if err != nil || !bytes.Contains(svg, []byte(color)) {
		t.Fatalf("expected SVG to contain theme override color %q, got %.200q, err = %v", color, svg, err)
	}
}
