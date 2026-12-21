package math

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

type Point struct{ X, Y float32 }

type Segment struct {
	Op     opentype.SegmentOp
	Points [3]Point
}

func (s Segment) Args() []Point {
	switch s.Op {
	case opentype.SegmentOpMoveTo, opentype.SegmentOpLineTo:
		return s.Points[:1]
	case opentype.SegmentOpQuadTo:
		return s.Points[:2]
	case opentype.SegmentOpCubeTo:
		return s.Points[:3]
	}
	return nil
}

func appendGlyphOutline(path []Segment, face glyphFace, glyph font.GID, origin Point, scale float32) []Segment {
	data, ok := face.GlyphData(glyph).(font.GlyphOutline)
	if !ok {
		return path
	}
	for _, segment := range data.Segments {
		out := Segment{Op: segment.Op}
		for j, arg := range segment.ArgsSlice() {
			out.Points[j] = Point{X: origin.X + arg.X*scale, Y: origin.Y - arg.Y*scale}
		}
		path = append(path, out)
	}
	return path
}

type TextMetrics struct {
	Width, Ascent, Descent float32
}

// TextFace methods may read paths from another layout on the same Font.
// Implementations shared by concurrent callers must synchronize their own state.
type TextFace interface {
	MeasureText(text string, size float32) TextMetrics
	AppendOutline(path []Segment, text string, size float32) []Segment
}

type fallback []*font.Face

func (faces fallback) ResolveFace(r rune) *font.Face {
	for _, face := range faces {
		if _, ok := face.NominalGlyph(r); ok {
			return face
		}
	}
	return faces[0]
}

type TextFont struct {
	mu        sync.Mutex
	faces     fallback
	shaper    shaping.HarfbuzzShaper
	segmenter shaping.Segmenter
	runes     []rune
	paragraph bidi.Paragraph
	levels    []bidi.Level
}

func NewTextFont(faces ...[]byte) (*TextFont, error) {
	if len(faces) == 0 {
		return nil, errors.New("text font needs a font face; pass the document text faces")
	}
	parsed := make(fallback, len(faces))
	for i, data := range faces {
		face, err := font.ParseTTF(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("read text face %d: %w", i+1, err)
		}
		parsed[i] = face
	}
	return &TextFont{faces: parsed}, nil
}

func (t *TextFont) shape(text string, visit func(shaping.Output)) {
	if text == "" {
		return
	}
	t.runes = t.runes[:0]
	for _, r := range text {
		t.runes = append(t.runes, r)
	}
	input := shaping.Input{Text: t.runes, RunEnd: len(t.runes), Direction: di.DirectionLTR}
	runs := t.segmenter.Split(input, t.faces)
	if len(runs) > 1 {
		t.visualOrder(runs)
	}
	for _, run := range runs {
		run.Size = fixed.I(int(run.Face.Upem()))
		visit(t.shaper.ShapeNoExtents(run))
	}
}

func (t *TextFont) visualOrder(runs []shaping.Input) {
	spans := t.paragraph.Segment(t.runes, bidi.LeftToRight)
	t.levels = t.levels[:0]
	var highest bidi.Level
	span := 0
	for _, run := range runs {
		for run.RunStart >= spans.Run(span).End {
			span++
		}
		level := spans.Run(span).Level
		highest = max(highest, level)
		t.levels = append(t.levels, level)
	}
	for level := highest; level > 0; level-- {
		reverseLevel(runs, t.levels, level)
	}
}

func reverseLevel(runs []shaping.Input, levels []bidi.Level, level bidi.Level) {
	start := 0
	for i, depth := range levels {
		if depth < level {
			slices.Reverse(runs[start:i])
			start = i + 1
		}
	}
	slices.Reverse(runs[start:])
}

func (t *TextFont) MeasureText(text string, size float32) TextMetrics {
	t.mu.Lock()
	defer t.mu.Unlock()
	var metrics TextMetrics
	var width float64
	t.shape(text, func(run shaping.Output) {
		scale := float64(size) / float64(run.Size)
		var advance int64
		for i := range run.Glyphs {
			advance += int64(run.Glyphs[i].Advance)
		}
		width += float64(advance) * scale
		metrics.Ascent = max(metrics.Ascent, float32(float64(run.LineBounds.Ascent)*scale))
		metrics.Descent = max(metrics.Descent, float32(-float64(run.LineBounds.Descent)*scale))
	})
	metrics.Width = float32(width)
	return metrics
}

func (t *TextFont) AppendOutline(path []Segment, text string, size float32) []Segment {
	t.mu.Lock()
	defer t.mu.Unlock()
	var x float64
	t.shape(text, func(run shaping.Output) {
		scale := size / float32(run.Face.Upem())
		position := float64(size) / float64(run.Size)
		var advance int64
		for i := range run.Glyphs {
			glyph := &run.Glyphs[i]
			origin := Point{
				X: float32(x + float64(advance+int64(glyph.XOffset))*position),
				Y: float32(-float64(glyph.YOffset) * position),
			}
			path = appendGlyphOutline(path, run.Face, glyph.GlyphID, origin, scale)
			advance += int64(glyph.Advance)
		}
		x += float64(advance) * position
	})
	return path
}
