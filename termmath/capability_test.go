package termmath_test

import (
	"errors"
	"image"
	"testing"

	tm "github.com/gosuda/marksani/termmath"
)

func TestCapabilityCopies(t *testing.T) {
	text := tm.Detect(env, tm.Responses{Scrolling: true})
	rejectProtocol(t, tm.Capability{})
	rejectProtocol(t, text)
	for _, reply := range []tm.Responses{kitty, inline, sixel} {
		original := tm.Detect(env, reply)
		edited := text
		edited.Protocol = original.Protocol
		rejectProtocol(t, edited)
		copyOfOriginal := original
		original.Protocol = tm.Unicode
		rejectProtocol(t, original)
		got, err := copyOfOriginal.Encode(image.NewRGBA(image.Rect(0, 0, 2, 2)), image.Pt(1, 1), 42)
		if err != nil || got.Graphics == "" || len(got.Rows) != 1 {
			t.Errorf("copy of %s capability gave %d bytes, %d rows, %v", copyOfOriginal.Protocol, len(got.Graphics), len(got.Rows), err)
		}
	}
	rejectProtocol(t, text)
}

func rejectProtocol(t *testing.T, c tm.Capability) {
	t.Helper()
	got, err := c.Encode(image.NewRGBA(image.Rect(0, 0, 2, 2)), image.Pt(1, 1), 42)
	if !errors.Is(err, tm.ErrUnsupported) || got.Graphics != "" || len(got.Rows) != 0 {
		t.Errorf("unsupported protocol %q gave %d bytes, %d rows, %v", c.Protocol, len(got.Graphics), len(got.Rows), err)
	}
}

var (
	env    = tm.Environment{Term: "xterm", Program: "iTerm.app", Foreground: true, Cell: image.Pt(8, 16)}
	kitty  = tm.Responses{Scrolling: true, QueryID: 42, Graphics: "\x1b_Gi=42;OK\x1b\\"}
	inline = tm.Responses{Scrolling: true, Inline: true, Multipart: true}
	sixel  = tm.Responses{SixelRaster: image.Pt(2048, 2048), SixelRegisters: 216, Scrolling: true, PrimaryDA: "\x1b[?62;4;22c"}
)

func TestFallback(t *testing.T) {
	for protocol, response := range map[tm.Protocol]tm.Responses{tm.Kitty: kitty, tm.ITerm: inline, tm.Sixel: sixel} {
		if got := tm.Detect(env, response).Protocol; got != protocol {
			t.Errorf("detected %q, want %q", got, protocol)
		}
	}
	for _, change := range []func(*tm.Environment){func(e *tm.Environment) { e.Screen = true }, func(e *tm.Environment) { e.Tmux = true }, func(e *tm.Environment) { e.Nested = true }, func(e *tm.Environment) { e.Foreground = false }, func(e *tm.Environment) { e.Cell.X = 0 }} {
		e := env
		change(&e)
		if tm.Detect(e, kitty).Protocol != tm.Unicode {
			t.Fatal(e)
		}
	}
	stale := kitty
	stale.QueryID++
	if tm.Detect(env, stale).Protocol != tm.Unicode {
		t.Fatal("accepted stale graphics reply")
	}
}
