package mermaid_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/gosuda/marksani/diagram/mermaid"
)

func publicDraw(t *testing.T, ctx context.Context, source string, options ...mermaid.Options) ([]byte, error) {
	t.Helper()
	done := make(chan struct {
		svg []byte
		err error
	}, 1)
	go func() {
		svg, err := (mermaid.Engine{}).SVG(ctx, []byte(source), options...)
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
	svg, err := publicDraw(t, t.Context(), "flowchart LR\n incoming --> outgoing")
	if err != nil || !bytes.HasPrefix(svg, []byte("<svg ")) || !bytes.Contains(svg, []byte("incoming")) {
		t.Fatalf("svg prefix = %.20q, err = %v", svg, err)
	}
}

func TestPublicEngineCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(nil)
	svg, err := publicDraw(t, ctx, "flowchart LR\n a --> b")
	if err == nil || len(svg) != 0 {
		t.Fatalf("expected refusal and no SVG, got %d bytes, err = %v", len(svg), err)
	}
}

func TestPublicEngineRejectsInvalidSource(t *testing.T) {
	svg, err := publicDraw(t, t.Context(), "flowchart LR\n a --> ")
	if err == nil || len(svg) != 0 {
		t.Fatalf("expected refusal and no SVG, got %d bytes, err = %v", len(svg), err)
	}
}

func TestPublicEngineOptionsThemeAndBackground(t *testing.T) {
	const source = "flowchart LR\n incoming --> outgoing"
	defaultSVG, err := publicDraw(t, t.Context(), source)
	if err != nil {
		t.Fatalf("default svg: %v", err)
	}
	svg, err := publicDraw(t, t.Context(), source, mermaid.Options{Theme: "elegant-dark", Background: "#101820"})
	if err != nil {
		t.Fatalf("themed svg: %v", err)
	}
	if bytes.Equal(svg, defaultSVG) {
		t.Fatalf("expected themed SVG to differ from default SVG")
	}
	if !bytes.Contains(svg, []byte("#101820")) {
		t.Fatalf("expected SVG to carry background #101820, got %.500q", svg)
	}
}
