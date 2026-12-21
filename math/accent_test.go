package math

import (
	"strings"
	"testing"

	"github.com/go-text/typesetting/font"
)

type missingBraceFace struct{ glyphFace }

func (f missingBraceFace) NominalGlyph(r rune) (font.GID, bool) {
	if r == '⏞' || r == '⏟' {
		return 0, false
	}
	return f.glyphFace.NominalGlyph(r)
}

func TestStabilityMissingBrace(t *testing.T) {
	f, err := ParseFont(buildFixture().data)
	if err != nil {
		t.Fatal(err)
	}
	f.face = missingBraceFace{f.face}
	for _, tc := range []struct{ command, script, mark string }{
		{"overbrace", "^n", "⏞"},
		{"underbrace", "_n", "⏟"},
	} {
		formula := mustParse(t, `\`+tc.command+"{x}"+tc.script)
		layout, err := f.Layout(formula, Options{Size: em, Text: halfEmText{}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(formula.Spoken(), tc.command) {
			t.Errorf("missing %s in %q", tc.command, formula.Spoken())
		}
		if len(layout.Texts) != 1 || layout.Texts[0].Text != tc.mark {
			t.Fatalf("%s lost its fallback mark, got %+v", tc.command, layout.Texts)
		}
		base := inkBox(only(t, layout, "x"), layout.Ascent)
		label := inkBox(only(t, layout, "n"), layout.Ascent)
		mark := layout.Texts[0]
		top, bottom := layout.Ascent+mark.Y-700, layout.Ascent+mark.Y+200
		if tc.mark == "⏞" {
			atLeast(t, "gap below overbrace", base[1]-bottom, c(stretchStackGapBelowMin))
			atLeast(t, "label above overbrace", top-label[3], c(stretchStackGapAboveMin))
		} else {
			atLeast(t, "gap above underbrace", top-base[3], c(stretchStackGapAboveMin))
			atLeast(t, "label below underbrace", label[1]-bottom, c(stretchStackGapBelowMin))
		}
	}
}

func TestStabilitySignedAdvance(t *testing.T) {
	for _, command := range []string{`\overline`, `\underline`} {
		for _, base := range []string{"x", `x\hspace{-1em}`, `x\hspace{-0.5em}`, `x\hspace{1em}`, `\hspace{-1em}x`} {
			source := command + "{" + base + "}"
			out := render(t, source, false)
			rule := onlyRule(t, out)
			glyph := inkBox(only(t, out, "x"), out.Ascent)
			if rule.Width <= 0 || rule.X > glyph[0] || rule.X+rule.Width < glyph[2] {
				t.Fatalf("%s has rule %+v that misses glyph %v", source, rule, glyph)
			}
			checkBarExport(t, out, rule)
		}
		adjacent := render(t, command+`{x\hspace{-1em}}y`, false)
		near(t, "signed advance", only(t, adjacent, "y").X-only(t, adjacent, "x").X, -500)
	}
}

func checkBarExport(t *testing.T, out *Layout, rule Rule) {
	t.Helper()
	height := out.Ascent + out.Descent
	err := out.Paths(func(path []Segment) error {
		checkPathWidth(t, path, out.Width)
		box := outlineBounds(path)
		if box[1] < 0 || box[3] > height {
			t.Errorf("path %v escapes height %v", box, height)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := exportSVG(t, out)
	nearBox(t, "SVG view box", [4]float32(svgNumbers(t, doc.ViewBox)), [4]float32{0, 0, out.Width, height})
	if len(doc.Paths) != 1 {
		t.Fatalf("SVG has %d rule paths, want one", len(doc.Paths))
	}
	top := out.Ascent + rule.Y
	nearBox(t, "SVG rule", svgBounds(t, doc.Paths[0].D, identity), [4]float32{rule.X, top, rule.X + rule.Width, top + rule.Height})
	const scale = 0.1
	img := exportPNG(t, out, scale)
	assertRulesInked(t, img, out, scale)
	if got, want := inkedArea(img), expectedInk(out, scale); !within(got, want, 1) {
		t.Fatalf("PNG ink covers %v, want %v", got, want)
	}
}

func TestBarIgnoresCanceledSpace(t *testing.T) {
	for _, command := range []string{`\overline`, `\underline`} {
		for _, tc := range []struct {
			spaces string
			want   float32
		}{
			{`\hspace{1em}\hspace{-1em}`, 500},
			{`\hspace{-1em}\hspace{1em}`, 500},
			{`\hspace{1em}{\hspace{-1em}}`, 500},
			{`\hspace{1em}\hspace{-0.5em}`, 1000},
		} {
			src := command + "{x" + tc.spaces + "}y"
			out := render(t, src, false)
			rule := onlyRule(t, out)
			near(t, src+" bar start", rule.X, only(t, out, "x").X)
			near(t, src+" bar width", rule.Width, tc.want)
			near(t, src+" next atom", only(t, out, "y").X, rule.X+tc.want)
		}
	}
}

func TestBarOverhangIsSelectable(t *testing.T) {
	for _, command := range []string{`\overline`, `\underline`} {
		for _, tc := range []struct {
			body    string
			advance float32
		}{
			{`{\widehat{x}}`, 500},
			{`{x\hspace{-1em}}`, -500},
		} {
			source := command + tc.body
			out, nodes := expressionOf(t, source+"y")
			rule := onlyRule(t, out)
			near(t, source+" advance", only(t, out, "y").X-only(t, out, "x").X, tc.advance)
			var accent Box
			out.Boxes(func(b Box) bool {
				if b.Span == (Span{Start: 0, End: len(source)}) {
					accent = b
					return false
				}
				return true
			})
			near(t, source+" selection start", accent.X, rule.X)
			near(t, source+" selection end", accent.X+accent.Width, rule.X+rule.Width)
			node := nodes[childrenOf(nodes, 0)[0]]
			top := out.Ascent + rule.Y
			bar := pixelArea(rule.X, top, rule.X+rule.Width, top+rule.Height)
			if node.Role != "accent" || node.Source != source || !bar.In(node.Bounds) {
				t.Errorf("rule %v falls outside accent %+v", bar, node)
			}
		}
	}
}

func TestCanceledSpaceKeepsHitBounds(t *testing.T) {
	for _, command := range []string{`\overline`, `\underline`} {
		for _, space := range []string{`\hspace{1em}\hspace{-1em}`, `\hspace{-1em}\hspace{1em}`, `\hspace{1em}{\hspace{-1em}}`} {
			out, nodes := expressionOf(t, command+"{x"+space+"}y")
			near(t, "canvas width", out.Width, 1000)
			accent := nodes[childrenOf(nodes, 0)[0]]
			if accent.Bounds.Min.X != 0 || accent.Bounds.Max.X != 500 {
				t.Errorf("%s with %s extends beyond the bar: %v", command, space, accent.Bounds)
			}
		}
	}
}
