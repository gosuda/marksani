package termmath_test

import (
	"image"
	"testing"

	tm "github.com/gosuda/mendmark/termmath"
)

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
