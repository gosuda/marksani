package math

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

type reentrantText struct {
	halfEmText
	previous           *Layout
	t                  *testing.T
	measures, outlines int
}

func (r *reentrantText) visitPrevious() {
	r.t.Helper()
	var visits int
	err := r.previous.Paths(func(path []Segment) error {
		visits++
		nearBox(r.t, "previous glyph", outlineBounds(path), inkBox(r.previous.Glyphs[0], r.previous.Ascent))
		return nil
	})
	if err != nil || visits != 1 {
		r.t.Fatalf("prior layout produced %d paths and error %v", visits, err)
	}
}

func (r *reentrantText) MeasureText(text string, size float32) TextMetrics {
	r.visitPrevious()
	r.measures++
	return r.halfEmText.MeasureText(text, size)
}

func (r *reentrantText) AppendOutline(path []Segment, text string, size float32) []Segment {
	r.visitPrevious()
	r.outlines++
	return r.halfEmText.AppendOutline(path, text, size)
}

func TestStabilityFontReentry(t *testing.T) {
	if os.Getenv("MARKSANI_REENTRY_CHILD") == "1" {
		face := &reentrantText{previous: render(t, "x", false), t: t}
		out, err := face.previous.font.Layout(mustParse(t, `\text{y}`), Options{Size: em, Text: face})
		if err != nil {
			t.Fatal(err)
		}
		if face.measures == 0 || face.outlines == 0 {
			t.Fatal("layout must measure and outline the text")
		}
		near(t, "text width", out.Width, em/2)
		near(t, "text ascent", out.Ascent, 700)
		near(t, "text descent", out.Descent, 200)
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestStabilityFontReentry$", "-test.timeout=5s")
	cmd.Env = append(os.Environ(), "MARKSANI_REENTRY_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("same-font Paths from text callbacks failed: %v\n%s", err, out)
	}
}

func TestConcurrentFontPathsAndLayout(t *testing.T) {
	previous := render(t, "x", false)
	formula := mustParse(t, `\frac{x^2}{\sqrt{a}}+\text{y}`)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 32 {
				if _, err := previous.font.Layout(formula, Options{Size: em, Text: halfEmText{}}); err != nil {
					t.Error(err)
					return
				}
				err := previous.Paths(func(path []Segment) error {
					nearBox(t, "concurrent glyph", outlineBounds(path), [4]float32{50, 0, 450, 450})
					return nil
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}
