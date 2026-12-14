package termmath_test

import (
	"image"
	"testing"

	tm "github.com/gosuda/marksani/termmath"
)

func TestSixelEvidence(t *testing.T) {
	for _, count := range []int{0, 16, 215} {
		r := sixel
		r.SixelRegisters = count
		if tm.Detect(env, r).Protocol != tm.Unicode {
			t.Errorf("accepted %d registers", count)
		}
	}
	for _, size := range []image.Point{{X: 10}, {Y: 12}} {
		r := sixel
		r.SixelRaster = size
		if tm.Detect(env, r).Protocol != tm.Unicode {
			t.Errorf("accepted incomplete raster %v", size)
		}
	}
}

func TestSixelRaster(t *testing.T) {
	r := sixel
	r.SixelRaster = image.Pt(10, 12)
	cap := tm.Detect(env, r)
	rejectSize(t, cap, image.NewRGBA(image.Rect(0, 0, 11, 12)))
	rejectSize(t, cap, image.NewRGBA(image.Rect(0, 0, 10, 13)))
	if _, err := cap.Encode(image.NewRGBA(image.Rect(0, 0, 10, 12)), image.Pt(2, 1), 0); err != nil {
		t.Fatal(err)
	}
}

func TestTmuxFrameLimit(t *testing.T) {
	e := env
	e.Tmux, e.Passthrough = true, true
	if tm.Detect(e, kitty).Protocol != tm.Unicode {
		t.Error("accepted unknown tmux input limit")
	}
	src := noise(40)
	e.TmuxFrameBytes = 1 << 20
	p, err := tm.Detect(e, kitty).Encode(src, src.Bounds().Size(), 7)
	if err != nil {
		t.Fatal(err)
	}
	e.TmuxFrameBytes = len(p.Graphics)
	if _, err := tm.Detect(e, kitty).Encode(src, src.Bounds().Size(), 7); err != nil {
		t.Fatal(err)
	}
	e.TmuxFrameBytes--
	rejectSize(t, tm.Detect(e, kitty), src)
}
