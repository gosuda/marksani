package mermaid

import (
	"bytes"
	"testing"
)

func TestMermaid(t *testing.T) {
	engine := Engine{}
	source := []byte("flowchart LR\n incoming --> outgoing")
	first, err := engine.SVG(t.Context(), source)
	if err != nil || !bytes.HasPrefix(first, []byte("<svg ")) || !bytes.Contains(first, []byte("incoming")) {
		t.Fatalf("expected an SVG with the source label: %v", err)
	}
	second, err := engine.SVG(t.Context(), source)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("same diagram produced different SVG: %v", err)
	}
}
