package mermaid

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	mermaid "github.com/gosuda/elegant-mermaid"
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

func TestModelLimits(t *testing.T) {
	const flowchart = "flowchart LR\n"
	const labelBytes = 4096
	for _, tc := range []struct {
		name, source string
		refused      bool
	}{
		{"nodes at the limit", kanban(MaxNodes - 1), false},
		{"nodes over the limit", kanban(MaxNodes), true},
		{"text at the limit", raised(flowchart + labelled(MaxTextBytes/labelBytes, labelBytes)), false},
		{"text over the limit", raised(flowchart + labelled(MaxTextBytes/labelBytes, labelBytes) + " n99[x]\n"), true},
		{"edges over the limit", raised(flowchart + distinct(MaxEdges+1)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, err := (Engine{}).SVG(t.Context(), []byte(tc.source))
			if tc.refused {
				if svg != nil || !errors.Is(err, mermaid.ErrTooLarge) {
					t.Fatalf("expected a limit refusal, got %d bytes, err %v", len(svg), err)
				}
				return
			}
			if err != nil || !bytes.HasPrefix(svg, []byte("<svg ")) {
				t.Fatalf("expected an SVG at the limit, got %d bytes, err %v", len(svg), err)
			}
		})
	}
}

func kanban(tasks int) string {
	var b strings.Builder
	b.WriteString("kanban\n  column Todo\n")
	for i := range tasks {
		b.WriteString("    task" + strconv.Itoa(i) + "\n")
	}
	return b.String()
}

func labelled(nodes, size int) string {
	var b strings.Builder
	for i := range nodes {
		b.WriteString(" n" + strconv.Itoa(i) + "[" + strings.Repeat("x", size) + "]\n")
	}
	return b.String()
}

func distinct(edges int) string {
	var b strings.Builder
	for a := range 64 {
		for c := range 64 {
			if a != c && edges > 0 {
				b.WriteString(" n" + strconv.Itoa(a) + " --> n" + strconv.Itoa(c) + "\n")
				edges--
			}
		}
	}
	return b.String()
}

func raised(source string) string {
	return "---\nconfig:\n  maxEdges: " + strconv.Itoa(MaxEdges+1000) + "\n  maxTextSize: " + strconv.Itoa(MaxTextBytes*4) + "\n---\n" + source
}

func TestCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svg, err := (Engine{}).SVG(ctx, []byte("flowchart LR\n incoming --> outgoing"))
	if svg != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled drawing and no SVG, got %d bytes, err %v", len(svg), err)
	}
}

type canceling struct {
	context.Context
	checks int
}

func (c *canceling) Err() error {
	c.checks++
	if c.checks > 1 {
		return context.Canceled
	}
	return nil
}

func TestCancellationAfterEntry(t *testing.T) {
	ctx := &canceling{Context: t.Context()}
	svg, err := (Engine{}).SVG(ctx, []byte("flowchart LR\n incoming --> outgoing"))
	if svg != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected the cancellation seen after entry to discard the figure, got %d bytes, err %v", len(svg), err)
	}
}
