package math

import (
	"slices"
	"testing"

	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/font/gofont/goregular"
)

func TestTextScale(t *testing.T) {
	face, err := NewTextFont(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []float32{0.5, 0.75} {
		metrics := face.MeasureText("abc", size)
		pixels := face.MeasureText("abc", size*1024)
		if metrics != (TextMetrics{pixels.Width / 1024, pixels.Ascent / 1024, pixels.Descent / 1024}) {
			t.Errorf("size %v: %+v not proportional to %+v", size, metrics, pixels)
		}
		path := face.AppendOutline(nil, "abc", size)
		large := face.AppendOutline(nil, "abc", size*1024)
		near(t, "last letter", path[len(path)-1].Args()[0].X, large[len(large)-1].Args()[0].X/1024)
	}
}

func TestVisualOrder(t *testing.T) {
	face, err := NewTextFont(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]int{"אב12גד": {5, 4, 2, 3, 1, 0}, "aאב12גדb": {0, 6, 5, 3, 4, 2, 1, 7}} {
		var got []int
		face.shape(text, 1, func(run shaping.Output, _ float32) {
			for _, glyph := range run.Glyphs {
				got = append(got, glyph.TextIndex())
			}
		})
		if !slices.Equal(got, want) {
			t.Errorf("%q visual order %v, want %v", text, got, want)
		}
	}
}
