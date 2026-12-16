package math

import (
	"slices"
	"strings"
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

func TestTextFallbackStartsAtTheDesignAdvance(t *testing.T) {
	text, err := NewTextFont(buildFixture().data, goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	const size = 4096
	const primaryAdvance = 700.0 * size / em
	const goRegularAcuteAdvance = 1139.0 * size / 2048
	mixed := text.MeasureText("WéW", size)
	near(t, "mixed advance", mixed.Width, 2*primaryAdvance+goRegularAcuteAdvance)

	fallback, err := NewTextFont(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	primary := text.AppendOutline(nil, "W", size)
	accent := fallback.AppendOutline(nil, "é", size)
	path := text.AppendOutline(nil, "WéW", size)
	if len(primary) == 0 || len(accent) == 0 || len(path) != 2*len(primary)+len(accent) {
		t.Fatalf("outline segments: W=%d é=%d WéW=%d", len(primary), len(accent), len(path))
	}
	want := outlineBounds(accent)
	want[0] += primaryAdvance
	want[2] += primaryAdvance
	last := len(primary) + len(accent)
	nearBox(t, "fallback ink", outlineBounds(path[len(primary):last]), want)
	origin := path[last].Args()[0].X - primary[0].Args()[0].X
	near(t, "return to primary face", origin, primaryAdvance+goRegularAcuteAdvance)
}

func TestTextWidthSurvivesLongRuns(t *testing.T) {
	text, err := NewTextFont(buildFixture().data)
	if err != nil {
		t.Fatal(err)
	}
	const count = 65536
	got := text.MeasureText(strings.Repeat("W", count), 1)
	near(t, "width in em", got.Width, count*700.0/em)
}

func TestTextOutlineAfterLongLeadingSpace(t *testing.T) {
	text, err := NewTextFont(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	const count = 65536
	const size = 0.7
	const spaceAdvance = 569.0 * size / 2048
	letter := text.AppendOutline(nil, "W", size)
	indented := text.AppendOutline(nil, strings.Repeat(" ", count)+"W", size)
	if len(letter) == 0 || len(indented) != len(letter) {
		t.Fatalf("W has %d segments alone and %d after spaces", len(letter), len(indented))
	}
	left := indented[0].Args()[0].X - letter[0].Args()[0].X
	near(t, "origin after leading spaces", left, count*spaceAdvance)
}

func TestVisualOrder(t *testing.T) {
	face, err := NewTextFont(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]int{"אב12גד": {5, 4, 2, 3, 1, 0}, "aאב12גדb": {0, 6, 5, 3, 4, 2, 1, 7}} {
		var got []int
		face.shape(text, func(run shaping.Output) {
			for _, glyph := range run.Glyphs {
				got = append(got, glyph.TextIndex())
			}
		})
		if !slices.Equal(got, want) {
			t.Errorf("%q visual order %v, want %v", text, got, want)
		}
	}
}
