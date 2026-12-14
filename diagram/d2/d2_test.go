package d2

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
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

func TestNoImports(t *testing.T) {
	_, err := (Engine{}).SVG(t.Context(), []byte("other: @other.d2"))
	if err == nil || !errors.Is(err, fs.ErrPermission) && !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected import denial, got %v", err)
	}
}
