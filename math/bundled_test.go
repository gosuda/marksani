package math

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/go-text/typesetting/font/opentype"
)

func bundledFace(t *testing.T, name string) []byte {
	t.Helper()
	dir := os.Getenv("MARKSANI_FONT_DIR")
	if dir == "" {
		t.Skip("set MARKSANI_FONT_DIR to the STIX Two Math, Hanken Grotesk and Pretendard directory")
	}
	data, err := fs.ReadFile(os.DirFS(dir), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func documentText(t *testing.T) *TextFont {
	t.Helper()
	text, err := NewTextFont(bundledFace(t, "HankenGrotesk-400.ttf"), bundledFace(t, "Pretendard-400.otf"))
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func bundledLayouts(t *testing.T, sources ...string) []*Layout {
	t.Helper()
	font, err := ParseFont(bundledFace(t, "STIXTwoMath-Regular.otf"))
	if err != nil {
		t.Fatal(err)
	}
	text := documentText(t)
	layouts := make([]*Layout, len(sources))
	for i, source := range sources {
		if layouts[i], err = font.Layout(mustParse(t, source), Options{Size: 1000, Text: text}); err != nil {
			t.Fatalf("Layout(%q): %v", source, err)
		}
	}
	return layouts
}

func glyphIDs(out *Layout) []uint32 {
	ids := make([]uint32, len(out.Glyphs))
	for i, glyph := range out.Glyphs {
		ids[i] = glyph.ID
	}
	return ids
}

func TestBundledSTIXTwoMathAppliesItsTables(t *testing.T) {
	cases := []struct {
		source string
		glyphs []uint32
	}{
		{`x^{x^{x}}`, []uint32{3354, 4450, 4699}},
		{`x'`, []uint32{3354, 4515}},
		{`x^2`, []uint32{3354, 4275}},
		{`\hat{x}`, []uint32{3354, 732}},
		{`\hat{b}`, []uint32{3327, 4800}},
		{`\frac{a}{b}`, nil},
	}
	sources := make([]string, len(cases))
	for i, tc := range cases {
		sources[i] = tc.source
	}
	layouts := bundledLayouts(t, sources...)
	for i, tc := range cases[:len(cases)-1] {
		if got := glyphIDs(layouts[i]); !slices.Equal(got, tc.glyphs) {
			t.Errorf("%q draws glyphs %v, want %v", tc.source, got, tc.glyphs)
		}
	}
	rule := onlyRule(t, layouts[len(cases)-1])
	near(t, "STIX fraction rule top", -rule.Y, 258+68/2)
	near(t, "STIX fraction rule thickness", rule.Height, 68)
}

const (
	stixDigest     = "3a5f3f26f40d5698b3c62dd085d48d6663696a3f80825aab8b553d5097518e8c"
	stixUnitsPerEm = 1000
	stixXGlyph     = 3354
	stixXAdvance   = 559
	stixXItalic    = 10
)

type outlineSegment struct {
	op     opentype.SegmentOp
	points [][2]int
}

var stixXOutline = []outlineSegment{
	{opentype.SegmentOpMoveTo, [][2]int{{315, 298}}},
	{opentype.SegmentOpLineTo, [][2]int{{312, 298}}},
	{opentype.SegmentOpLineTo, [][2]int{{300, 349}}},
	{opentype.SegmentOpCubeTo, [][2]int{{286, 403}, {267, 447}, {243, 475}}},
	{opentype.SegmentOpLineTo, [][2]int{{228, 475}}},
	{opentype.SegmentOpLineTo, [][2]int{{89, 459}}},
	{opentype.SegmentOpLineTo, [][2]int{{89, 429}}},
	{opentype.SegmentOpCubeTo, [][2]int{{89, 429}, {104, 432}, {120, 432}}},
	{opentype.SegmentOpCubeTo, [][2]int{{186, 433}, {203, 406}, {230, 322}}},
	{opentype.SegmentOpLineTo, [][2]int{{258, 231}}},
	{opentype.SegmentOpLineTo, [][2]int{{186, 126}}},
	{opentype.SegmentOpCubeTo, [][2]int{{147, 70}, {129, 69}, {125, 69}}},
	{opentype.SegmentOpCubeTo, [][2]int{{108, 69}, {84, 82}, {62, 82}}},
	{opentype.SegmentOpCubeTo, [][2]int{{38, 82}, {23, 60}, {23, 40}}},
	{opentype.SegmentOpCubeTo, [][2]int{{23, 15}, {38, -9}, {81, -9}}},
	{opentype.SegmentOpCubeTo, [][2]int{{141, -9}, {174, 38}, {206, 90}}},
	{opentype.SegmentOpLineTo, [][2]int{{270, 194}}},
	{opentype.SegmentOpLineTo, [][2]int{{274, 194}}},
	{opentype.SegmentOpLineTo, [][2]int{{299, 93}}},
	{opentype.SegmentOpCubeTo, [][2]int{{313, 28}, {335, -10}, {381, -10}}},
	{opentype.SegmentOpCubeTo, [][2]int{{449, -10}, {491, 58}, {520, 102}}},
	{opentype.SegmentOpLineTo, [][2]int{{499, 118}}},
	{opentype.SegmentOpCubeTo, [][2]int{{472, 82}, {453, 62}, {427, 62}}},
	{opentype.SegmentOpCubeTo, [][2]int{{396, 62}, {376, 99}, {348, 191}}},
	{opentype.SegmentOpLineTo, [][2]int{{327, 259}}},
	{opentype.SegmentOpLineTo, [][2]int{{388, 356}}},
	{opentype.SegmentOpCubeTo, [][2]int{{405, 384}, {419, 398}, {442, 398}}},
	{opentype.SegmentOpCubeTo, [][2]int{{455, 398}, {478, 388}, {494, 388}}},
	{opentype.SegmentOpCubeTo, [][2]int{{521, 388}, {540, 411}, {540, 435}}},
	{opentype.SegmentOpCubeTo, [][2]int{{540, 463}, {528, 479}, {490, 479}}},
	{opentype.SegmentOpCubeTo, [][2]int{{431, 479}, {391, 430}, {364, 382}}},
	{opentype.SegmentOpLineTo, [][2]int{{315, 298}}},
}

func TestBundledSTIXTwoMathDrawsXFromItsTables(t *testing.T) {
	font := bundledFace(t, "STIXTwoMath-Regular.otf")
	if got := sha256.Sum256(font); hex.EncodeToString(got[:]) != stixDigest {
		t.Fatalf("STIX Two Math has digest %x, not the recorded %s", got, stixDigest)
	}
	face, err := ParseFont(font)
	if err != nil {
		t.Fatal(err)
	}
	out, err := face.Layout(mustParse(t, "x"), Options{Size: stixUnitsPerEm, Text: documentText(t)})
	if err != nil {
		t.Fatal(err)
	}
	checkRecordedX(t, out)
}

func checkRecordedX(t *testing.T, out *Layout) {
	t.Helper()
	if len(out.Glyphs) != 1 || out.Glyphs[0].ID != stixXGlyph {
		t.Fatalf("x draws glyphs %+v, want only glyph %d", out.Glyphs, stixXGlyph)
	}
	if out.Width != stixXAdvance+stixXItalic {
		t.Errorf("x has width %v, want the hmtx advance %d plus the MATH italic correction %d", out.Width, stixXAdvance, stixXItalic)
	}
	top, bottom := outlineBox(stixXOutline)
	straddles := bottom < 0 && 0 < top
	if !straddles || out.Ascent != float32(top) || out.Descent != float32(-bottom) {
		t.Errorf("x rises %v and sinks %v, want the recorded ink from %d below to %d above the baseline", out.Ascent, out.Descent, bottom, top)
	}
	if drawn := drawnOutline(t, out); !reflect.DeepEqual(drawn, stixXOutline) {
		t.Errorf("x outline differs from the recorded one:\n drawn %+v\nrecorded %+v", drawn, stixXOutline)
	}
}

func drawnOutline(t *testing.T, out *Layout) []outlineSegment {
	t.Helper()
	var segments []outlineSegment
	err := out.Paths(func(path []Segment) error {
		for _, segment := range path {
			drawn := outlineSegment{op: segment.Op}
			for _, p := range segment.Args() {
				drawn.points = append(drawn.points, [2]int{int(p.X), int(out.Ascent - p.Y)})
			}
			segments = append(segments, drawn)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return segments
}

func outlineBox(outline []outlineSegment) (top, bottom int) {
	for _, segment := range outline {
		for _, p := range segment.points {
			top, bottom = max(top, p[1]), min(bottom, p[1])
		}
	}
	return top, bottom
}

func TestTextFontMeasuresEmptyTextAsNothing(t *testing.T) {
	text := documentText(t)
	if got := text.MeasureText("", 1000); got != (TextMetrics{}) {
		t.Fatalf("empty text measures %+v, want zero metrics", got)
	}
	if path := text.AppendOutline(nil, "", 1000); len(path) != 0 {
		t.Fatalf("empty text draws %d outline segments, want none", len(path))
	}
}

func TestTextFontFallsBackToTheHangulFace(t *testing.T) {
	text := documentText(t)
	metrics := text.MeasureText("a가", 1000)
	near(t, "Hanken a then Pretendard 가 advance", metrics.Width, 540+1770*1000.0/2048)
	near(t, "line ascent", metrics.Ascent, 1000)
	near(t, "line descent", metrics.Descent, 303)
	hangul := outlineBounds(text.AppendOutline(nil, "가", 1000))
	if !(hangul[0] >= 0 && hangul[2] <= 1770*1000.0/2048 && hangul[1] < -500 && hangul[3] > -100) {
		t.Fatalf("가 outline %v is not a Hangul glyph drawn inside its advance above the baseline", hangul)
	}
	if _, err := NewTextFont(); err == nil {
		t.Fatal("NewTextFont accepted no faces")
	}
	if _, err := NewTextFont([]byte("not a font")); err == nil {
		t.Fatal("NewTextFont accepted bytes that are not a font")
	}
}
