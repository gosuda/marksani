package d2

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/d2lang/d2/d2target"
)

func TestD2(t *testing.T) {
	engine := Engine{}
	source := []byte("incoming -> outgoing")
	first, err := engine.SVG(t.Context(), source)
	if err != nil || !bytes.HasPrefix(first, []byte("<svg ")) || !bytes.Contains(first, []byte("incoming")) {
		t.Fatalf("expected an SVG with the source label: %v", err)
	}
	second, err := engine.SVG(t.Context(), source)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("same diagram produced different SVG: %v", err)
	}
}

func TestCanceledDrawing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svg, err := draw(ctx, new(d2target.Diagram))
	if svg != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled drawing and no SVG, got %d bytes, err %v", len(svg), err)
	}
}

func TestNoImports(t *testing.T) {
	_, err := (Engine{}).SVG(t.Context(), []byte("other: @other.d2"))
	if err == nil || !errors.Is(err, fs.ErrPermission) && !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected import denial, got %v", err)
	}
}

func TestUnsupportedBoards(t *testing.T) {
	for _, source := range []string{
		`layers: { overview: { a -> b } }`,
		`a; scenarios: { variant: { b } }`,
		`a; steps: { next: { b } }`,
	} {
		svg, err := (Engine{}).SVG(t.Context(), []byte(source))
		if svg != nil || err == nil || !strings.Contains(err.Error(), "multiple boards") {
			t.Fatalf("expected multiple boards denial for %q, got %d bytes, err %v", source, len(svg), err)
		}
	}
}

func TestLayoutSelection(t *testing.T) {
	for _, name := range []string{"dagre", "Dagre", "dAgRe"} {
		source := "vars.d2-config.layout-engine: " + name + "\na -> b"
		svg, err := (Engine{}).SVG(t.Context(), []byte(source))
		if err != nil || !bytes.HasPrefix(svg, []byte("<svg ")) {
			t.Fatalf("expected SVG for %q, got %d bytes, err %v", name, len(svg), err)
		}
	}
	svg, err := (Engine{}).SVG(t.Context(), []byte("vars.d2-config.layout-engine: elk\na -> b"))
	if svg != nil || err == nil || !strings.Contains(err.Error(), `unsupported D2 layout engine "elk"`) {
		t.Fatalf("expected elk denial, got %d bytes, err %v", len(svg), err)
	}
}
