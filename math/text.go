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

const shapingSize = 256

func (t *TextFont) shape(text string, size float32, visit func(run shaping.Output, x float32)) {
	if text == "" {
		return
	}
	t.runes = t.runes[:0]
	for _, r := range text {
		t.runes = append(t.runes, r)
	}
	input := shaping.Input{Text: t.runes, RunEnd: len(t.runes), Direction: di.DirectionLTR, Size: fixed.I(shapingSize)}
	runs := t.segmenter.Split(input, t.faces)
	if len(runs) > 1 {
		t.visualOrder(runs)
	}
	var x float32
	for _, run := range runs {
		output := t.shaper.Shape(run)
		visit(output, x)
		x += scaledPosition(output.Advance, size)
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
	t.shape(text, size, func(run shaping.Output, _ float32) {
		metrics.Width += scaledPosition(run.Advance, size)
		metrics.Ascent = max(metrics.Ascent, scaledPosition(run.LineBounds.Ascent, size))
		metrics.Descent = max(metrics.Descent, -scaledPosition(run.LineBounds.Descent, size))
	})
	return metrics
}

func (t *TextFont) AppendOutline(path []Segment, text string, size float32) []Segment {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.shape(text, size, func(run shaping.Output, x float32) {
		scale := size / float32(run.Face.Upem())
		for _, glyph := range run.Glyphs {
			origin := Point{X: x + scaledPosition(glyph.XOffset, size), Y: -scaledPosition(glyph.YOffset, size)}
			path = appendGlyphOutline(path, run.Face, glyph.GlyphID, origin, scale)
			x += scaledPosition(glyph.Advance, size)
		}
	})
	return path
}

func scaledPosition(v fixed.Int26_6, size float32) float32 {
	return float32(v) * (size / (64 * shapingSize))
}
