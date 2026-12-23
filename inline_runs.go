package marksani

import (
	"bytes"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/heal"
)

type runBuilder struct {
	p      *projection
	doubts []block.Span
	cell   bool
	runs   []Run
}

type decoration struct {
	style     Style
	link      string
	title     string
	linkStart int
	grade     Grade
	reason    Reason
}

func (p *projection) inlines(node ast.Node) []Run {
	return p.proseRuns(heal.Inline(p.m, p.src, node))
}

func (p *projection) proseRuns(reading heal.Reading) []Run {
	b := runBuilder{p: p}
	return b.collect(reading)
}

func (p *projection) tableRuns(reading heal.Reading) []Run {
	b := runBuilder{p: p, cell: true}
	return b.collect(reading)
}

func (b *runBuilder) collect(reading heal.Reading) []Run {
	for _, e := range reading.Edits {
		if e.Rule == heal.RuleStop {
			b.doubts = append(b.doubts, e.Input)
		}
	}
	slices.SortFunc(b.doubts, func(x, y block.Span) int { return x.Start - y.Start })
	b.values(reading.Values, decoration{})
	return b.runs
}

func (b *runBuilder) values(values []heal.Value, d decoration) {
	for _, v := range values {
		b.value(v, d.repaired(v))
	}
}

func (d decoration) repaired(v heal.Value) decoration {
	if v.Grade <= heal.Exact {
		return d
	}
	if grade := Grade(v.Grade - heal.Exact); grade >= d.grade {
		d.grade, d.reason = grade, ruleReasons[v.Rule]
	}
	return d
}

var ruleReasons = map[heal.Rule]Reason{
	heal.RuleCode:     ReasonUnclosedCode,
	heal.RuleEmphasis: ReasonUnclosedEmphasis,
	heal.RuleLink:     ReasonIncompleteLink,
	heal.RuleMath:     ReasonUnclosedFormula,
}

var styles = map[heal.Kind]Style{heal.Emphasis: Emphasis, heal.Strong: Strong, heal.Strike: Strike}

func (b *runBuilder) value(v heal.Value, d decoration) {
	switch v.Kind {
	case heal.Text:
		b.textValue(v, d)
	case heal.Code:
		b.code(v, d)
	case heal.Emphasis, heal.Strong, heal.Strike:
		b.styled(v, d)
	case heal.Link:
		b.link(v, d)
	case heal.Autolink:
		b.autolink(v, d)
	case heal.Image:
		b.image(v, d)
	case heal.Formula:
		b.formula(v, d)
	case heal.HTML:
		b.raw(v, d)
	}
}

func (b *runBuilder) styled(v heal.Value, d decoration) {
	d.style |= styles[v.Kind]
	b.values(v.Children, d)
}

func (b *runBuilder) link(v heal.Value, d decoration) {
	d = b.linked(d, v)
	d.title = displayText(v.Title)
	b.values(v.Children, d)
}

func (b *runBuilder) raw(v heal.Value, d decoration) {
	for _, piece := range v.Body {
		b.add(d, Text, string(b.p.src[piece.Start:piece.End]), piece)
	}
}

func (b *runBuilder) add(d decoration, kind RunKind, value string, at block.Span) {
	b.runs = append(b.runs, Run{
		Kind: kind, Span: b.p.span(at.Start, at.End), Text: displayText(value),
		Style: d.style, Link: d.link, Title: d.title, LinkStart: d.linkStart, Grade: d.grade, Reason: d.reason,
	})
}

func (b *runBuilder) textValue(v heal.Value, d decoration) {
	for _, piece := range v.Body {
		b.doubted(piece, d)
	}
	if v.Break == 0 {
		return
	}
	kind := SoftBreak
	if v.Break == heal.HardBreak {
		kind = HardBreak
	}
	end := v.Input.End + bytes.IndexByte(b.p.src[v.Input.End:], '\n') + 1
	b.add(d, kind, "\n", block.Span{Start: v.Input.End, End: end})
}

func (b *runBuilder) doubted(piece block.Span, d decoration) {
	unsure := d
	unsure.grade, unsure.reason = Unsure, ReasonAmbiguous
	at := piece.Start
	i, _ := slices.BinarySearchFunc(b.doubts, at, func(s block.Span, at int) int { return s.End - at - 1 })
	for ; i < len(b.doubts) && b.doubts[i].Start < piece.End; i++ {
		from, to := max(b.doubts[i].Start, at), min(b.doubts[i].End, piece.End)
		if from >= to {
			continue
		}
		b.decoded(d, block.Span{Start: at, End: from})
		b.decoded(unsure, block.Span{Start: from, End: to})
		at = to
	}
	b.decoded(d, block.Span{Start: at, End: piece.End})
}

func (b *runBuilder) decoded(d decoration, piece block.Span) {
	src := b.p.src
	start := piece.Start
	for i := start; i < piece.End; i++ {
		if src[i] != '&' && src[i] != '\\' {
			continue
		}
		decoded, width := inlineUnit(src[i:piece.End])
		if width == 0 {
			continue
		}
		b.literal(d, block.Span{Start: start, End: i})
		start = i + width
		b.add(d, Text, decoded, block.Span{Start: i, End: start})
		i = start - 1
	}
	b.literal(d, block.Span{Start: start, End: piece.End})
}

func (b *runBuilder) literal(d decoration, at block.Span) {
	if at.Start < at.End {
		b.add(d, Text, string(b.p.src[at.Start:at.End]), at)
	}
}

func inlineUnit(src []byte) (string, int) {
	width := 2
	if src[0] == '&' {
		end := 1
		for end < len(src) && (util.IsAlphaNumeric(src[end]) || src[end] == '#') {
			end++
		}
		if end == len(src) || src[end] != ';' {
			return "", 0
		}
		width = end + 1
	}
	if width > len(src) {
		return "", 0
	}
	raw := src[:width]
	decoded := text.NewDecoder().Decode(raw)
	if bytes.Equal(raw, decoded) {
		return "", 0
	}
	return string(decoded), width
}

func (b *runBuilder) content(v heal.Value) (string, block.Span, []Span) {
	if len(v.Body) == 0 {
		return "", block.Span{Start: v.Input.Start, End: v.Input.Start}, nil
	}
	var value strings.Builder
	merged := []block.Span{v.Body[0]}
	for i, piece := range v.Body {
		value.Write(b.p.src[piece.Start:piece.End])
		if i == 0 {
			continue
		}
		if last := &merged[len(merged)-1]; last.End == piece.Start {
			last.End = piece.End
		} else {
			merged = append(merged, piece)
		}
	}
	whole := block.Span{Start: merged[0].Start, End: merged[len(merged)-1].End}
	if len(merged) == 1 {
		return value.String(), whole, nil
	}
	body := make([]Span, len(merged))
	for i, m := range merged {
		body[i] = b.p.span(m.Start, m.End)
	}
	return value.String(), whole, body
}

func (b *runBuilder) codeText(value string) string {
	if b.cell {
		value = strings.ReplaceAll(value, `\|`, "|")
	}
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", " "), "\n", " ")
	if len(value) >= 2 && value[0] == ' ' && value[len(value)-1] == ' ' && strings.Trim(value, " ") != "" {
		return value[1 : len(value)-1]
	}
	return value
}

func (b *runBuilder) code(v heal.Value, d decoration) {
	value, at, body := b.content(v)
	b.add(d, InlineCode, b.codeText(value), at)
	b.runs[len(b.runs)-1].Body = body
}

func (b *runBuilder) formula(v heal.Value, d decoration) {
	v.Body = trimDelimiterBreaks(b.p.src, slices.Clone(v.Body))
	value, at, body := b.content(v)
	kind := InlineFormula
	if len(value) > block.MaxDiagramBytes {
		kind, d.reason = Text, ReasonSourceLimit
	}
	b.add(d, kind, value, at)
	last := &b.runs[len(b.runs)-1]
	last.Body, last.Display = body, v.Display
}

func (b *runBuilder) linked(d decoration, v heal.Value) decoration {
	d.style |= Linked
	d.link, d.linkStart = inlineTarget(v.Destination), 0
	if d.link != "" {
		d.linkStart = b.p.span(v.Input.Start, v.Input.Start).Start
	}
	return d
}

func (b *runBuilder) autolink(v heal.Value, d decoration) {
	at := block.Span{Start: v.Body[0].Start, End: v.Body[len(v.Body)-1].End}
	if b.p.src[at.Start] == '<' && b.p.src[at.End-1] == '>' {
		at.Start, at.End = at.Start+1, at.End-1
	}
	b.add(b.linked(d, v), Text, string(b.p.src[at.Start:at.End]), at)
}

func (b *runBuilder) image(v heal.Value, d decoration) {
	if v.Title != "" {
		d.title = displayText(v.Title)
	}
	start := v.Input.Start + len("![")
	end := start
	if n := len(v.Children); n > 0 {
		end = v.Children[n-1].Input.End
	}
	end += max(bytes.IndexByte(b.p.src[end:], ']'), 0)
	var alt strings.Builder
	b.alt(&alt, v.Children)
	b.add(d, Image, alt.String(), block.Span{Start: start, End: end})
	b.runs[len(b.runs)-1].ImageURL = inlineTarget(v.Destination)
}

func (b *runBuilder) alt(out *strings.Builder, values []heal.Value) {
	for _, v := range values {
		switch v.Kind {
		case heal.Text, heal.Autolink, heal.HTML:
			b.altText(out, v)
		case heal.Code, heal.Formula:
			value, _, _ := b.content(v)
			if v.Kind == heal.Code {
				value = b.codeText(value)
			}
			out.WriteString(value)
		case heal.Emphasis, heal.Strong, heal.Strike, heal.Link, heal.Image:
			b.alt(out, v.Children)
		}
	}
}

func (b *runBuilder) altText(out *strings.Builder, v heal.Value) {
	scratch := runBuilder{p: b.p}
	scratch.value(v, decoration{})
	for _, run := range scratch.runs {
		out.WriteString(run.Text)
	}
}

func inlineTarget(target string) string {
	if strings.IndexFunc(target, unicode.IsSpace) >= 0 || strings.ContainsRune(target, utf8.RuneError) || displayText(target) != target {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return target
}
