package conformance_test

import (
	"bytes"
	stdhtml "html"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/conformance/boundary"
)

var modelOracle = boundary.New(0)

func checkModelSpans(t *testing.T, src []byte, blocks []marksani.Block) {
	t.Helper()
	model := modelOracle.Model(src)
	content := contentBlocks(blocks)
	if len(content) != len(model.Blocks) {
		t.Fatalf("model has %d blocks, stream has %d: %+v", len(model.Blocks), len(content), content)
	}
	for i, want := range model.Blocks {
		checkModelBlock(t, src, content[i], want)
	}
}

func checkModelBlock(t *testing.T, src []byte, got marksani.Block, want boundary.Block) {
	t.Helper()
	kind, level := modelKind(want.HTML)
	kindOK := modelKindOK(got.Kind, kind)
	wantStart := want.Start
	if kind == marksani.Literal {
		wantStart = literalStart(src, want.Start)
	}
	if got.Span.Start != wantStart || got.Span.End != want.End || !kindOK || got.Level != level {
		t.Errorf("stream %s span=%d:%d level=%d, model %s span=%d:%d html=%q",
			got.Kind, got.Span.Start, got.Span.End, got.Level, kind, wantStart, want.End, want.HTML)
	}
}

func modelKindOK(got, want marksani.BlockKind) bool {
	return got == want ||
		(got == marksani.Diagram && want == marksani.CodeBlock) ||
		(got == marksani.CodeBlock && want == marksani.Diagram)
}

func literalStart(src []byte, start int) int {
	start = min(max(start, 0), len(src))
	return bytes.LastIndexAny(src[:start], "\r\n") + 1
}

var htmlBlockKinds = map[string]marksani.BlockKind{
	"p":          marksani.Paragraph,
	"ul":         marksani.UnorderedList,
	"ol":         marksani.OrderedList,
	"blockquote": marksani.Quote,
	"hr":         marksani.Rule,
	"formula":    marksani.Formula,
}

func kindFromHTML(htmlText string) (marksani.BlockKind, int) {
	tag := firstTag(htmlText)
	if level, ok := headingLevel(tag); ok {
		return marksani.Heading, level
	}
	if tag == "pre" && strings.HasPrefix(htmlText, "<pre><code") {
		return marksani.CodeBlock, 0
	}
	if tag == "table" && strings.Contains(htmlText, "<thead>") {
		return marksani.Table, 0
	}
	if kind, ok := htmlBlockKinds[tag]; ok {
		return kind, 0
	}
	return marksani.Literal, 0
}

func headingLevel(tag string) (int, bool) {
	if len(tag) != 2 || tag[0] != 'h' || tag[1] < '1' || tag[1] > '6' {
		return 0, false
	}
	level, err := strconv.Atoi(tag[1:])
	return level, err == nil
}

func modelKind(htmlText string) (marksani.BlockKind, int) {
	kind, level := kindFromHTML(htmlText)
	if kind != marksani.Paragraph {
		return kind, level
	}
	if text, ok := loneFormulaText(htmlText); ok && (strings.HasPrefix(text, "$$") || strings.HasPrefix(text, "\\[")) {
		return marksani.Formula, 0
	}
	return kind, level
}

func loneFormulaText(htmlText string) (string, bool) {
	var text strings.Builder
	tags := 0
	formula := false
	for _, tok := range tokenizeHTML(htmlText) {
		if tok.isTag {
			tags++
			switch tok.tag {
			case "formula":
				formula = !tok.closing
			case "p":
			default:
				return "", false
			}
			continue
		}
		if strings.TrimSpace(tok.text) == "" {
			continue
		}
		if !formula {
			return "", false
		}
		text.WriteString(stdhtml.UnescapeString(tok.text))
	}
	if tags != 4 {
		return "", false
	}
	return strings.TrimSpace(text.String()), true
}

func firstTag(htmlText string) string {
	start := strings.IndexByte(htmlText, '<')
	if start < 0 {
		return ""
	}
	rest := htmlText[start+1:]
	end := strings.IndexAny(rest, " >/")
	if end < 0 {
		end = len(rest)
	}
	return strings.ToLower(rest[:end])
}

func checkModelText(t *testing.T, src []byte, blocks []marksani.Block) {
	t.Helper()
	model := modelOracle.Model(src)
	content := contentBlocks(blocks)
	if len(content) != len(model.Blocks) {
		t.Fatalf("model has %d blocks, stream has %d", len(model.Blocks), len(content))
	}
	for i, want := range model.Blocks {
		kind, _ := modelKind(want.HTML)
		wantText := htmlText(want.HTML, kind == marksani.Literal)
		gotText := projectedText(content[i])
		if gotText != wantText {
			t.Errorf("block %d text: stream %q, model %q (html %q)", i, gotText, wantText, want.HTML)
		}
	}
}

type htmlTok struct {
	text    string
	tag     string
	attrs   string
	isTag   bool
	closing bool
}

func tokenizeHTML(htmlText string) []htmlTok {
	var toks []htmlTok
	for len(htmlText) > 0 {
		start := strings.IndexByte(htmlText, '<')
		if start < 0 {
			toks = append(toks, htmlTok{text: htmlText})
			break
		}
		if start > 0 {
			toks = append(toks, htmlTok{text: htmlText[:start]})
		}
		end := strings.IndexByte(htmlText[start:], '>')
		if end < 0 {
			toks = append(toks, htmlTok{text: htmlText[start:]})
			break
		}
		inside := htmlText[start+1 : start+end]
		tok := htmlTok{isTag: true, closing: strings.HasPrefix(inside, "/")}
		inside = strings.TrimPrefix(inside, "/")
		name, attrs, _ := strings.Cut(inside, " ")
		tok.tag = strings.ToLower(name)
		tok.attrs = attrs
		toks = append(toks, tok)
		htmlText = htmlText[start+end+1:]
	}
	return toks
}

var blockTags = map[string]bool{
	"p": true, "ul": true, "ol": true, "li": true, "blockquote": true, "pre": true,
	"hr": true, "table": true, "thead": true, "tbody": true, "tr": true, "th": true,
	"td": true, "div": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

func neighbouringTag(toks []htmlTok, idx int, backward bool) string {
	if backward {
		for i := idx - 1; i >= 0; i-- {
			if toks[i].isTag {
				return toks[i].tag
			}
		}
		return ""
	}
	for i := idx + 1; i < len(toks); i++ {
		if toks[i].isTag {
			return toks[i].tag
		}
	}
	return ""
}

func attrValue(attrs, name string) string {
	key := name + "=\""
	start := strings.Index(attrs, key)
	if start < 0 {
		return ""
	}
	rest := attrs[start+len(key):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return ""
	}
	return stdhtml.UnescapeString(rest[:end])
}

type htmlTextState struct {
	b         strings.Builder
	skipSpace bool
	inFormula bool
}

func htmlText(htmlText string, literal bool) string {
	if literal {
		return htmlText
	}
	toks := tokenizeHTML(htmlText)
	var state htmlTextState
	for i, tok := range toks {
		state.apply(toks, i, tok)
	}
	return state.b.String()
}

func (s *htmlTextState) apply(toks []htmlTok, i int, tok htmlTok) {
	if tok.isTag {
		s.applyTag(tok)
		return
	}
	s.applyText(toks, i, tok)
}

func (s *htmlTextState) applyTag(tok htmlTok) {
	s.skipSpace = tok.tag == "input" && !tok.closing
	if tok.tag == "formula" {
		s.inFormula = !tok.closing
	}
	if tok.tag == "img" {
		s.b.WriteString(attrValue(tok.attrs, "alt"))
	}
}

func (s *htmlTextState) applyText(toks []htmlTok, i int, tok htmlTok) {
	text := stdhtml.UnescapeString(tok.text)
	if s.skipSpace {
		text = strings.TrimPrefix(text, " ")
		s.skipSpace = false
	}
	if s.inFormula {
		text = trimFormulaDelimiters(text)
	}
	if strings.TrimSpace(text) == "" && (blockTags[neighbouringTag(toks, i, true)] || blockTags[neighbouringTag(toks, i, false)]) {
		return
	}
	s.b.WriteString(text)
}

func trimFormulaDelimiters(text string) string {
	for _, d := range []string{"$$", "$"} {
		if rest, ok := strings.CutPrefix(text, d); ok {
			text = rest
			break
		}
	}
	for _, d := range []string{"$$", "$"} {
		if rest, ok := strings.CutSuffix(text, d); ok {
			text = rest
			break
		}
	}
	return text
}

func safeTarget(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return raw
}

type target struct {
	dest  string
	title string
}

func subjectLinks(blocks []marksani.Block) []target {
	var out []target
	lastStart := -1
	walkRuns(blocks, func(r marksani.Run) {
		if r.Link == "" {
			return
		}
		if len(out) == 0 || r.LinkStart != lastStart {
			out = append(out, target{dest: r.Link, title: r.Title})
			lastStart = r.LinkStart
		}
	})
	return out
}

func subjectLinkedGroups(blocks []marksani.Block) int {
	n := 0
	lastStart := -1
	started := false
	walkRuns(blocks, func(r marksani.Run) {
		if r.Style&marksani.Linked == 0 || r.Kind == marksani.Image {
			return
		}
		if !started || r.LinkStart != lastStart {
			n++
			lastStart = r.LinkStart
			started = true
		}
	})
	return n
}

func subjectImages(blocks []marksani.Block) []target {
	var out []target
	walkRuns(blocks, func(r marksani.Run) {
		if r.Kind == marksani.Image && r.ImageURL != "" {
			out = append(out, target{dest: r.ImageURL, title: r.Title})
		}
	})
	return out
}

func modelTargets(htmlText string, tag, attr string) (all []target, safe []target) {
	for _, tok := range tokenizeHTML(htmlText) {
		if !tok.isTag || tok.tag != tag || tok.closing {
			continue
		}
		item := target{dest: attrValue(tok.attrs, attr), title: attrValue(tok.attrs, "title")}
		all = append(all, item)
		if dest := safeTarget(item.dest); dest != "" {
			safe = append(safe, target{dest: dest, title: item.title})
		}
	}
	return all, safe
}

func sameTargets(a, b []target) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func checkModelLinks(t *testing.T, src []byte, blocks []marksani.Block) {
	t.Helper()
	model := modelOracle.Model(src)
	var wantLinks, wantImages []target
	linkTags := 0
	for _, blk := range model.Blocks {
		all, safe := modelTargets(blk.HTML, "a", "href")
		linkTags += len(all)
		wantLinks = append(wantLinks, safe...)
		_, imgSafe := modelTargets(blk.HTML, "img", "src")
		wantImages = append(wantImages, imgSafe...)
	}
	if got := subjectLinks(blocks); !sameTargets(got, wantLinks) {
		t.Errorf("safe links: stream %+v, model %+v", got, wantLinks)
	}
	if got := subjectImages(blocks); !sameTargets(got, wantImages) {
		t.Errorf("safe images: stream %+v, model %+v", got, wantImages)
	}
	if got := subjectLinkedGroups(blocks); got != linkTags {
		t.Errorf("linked groups: stream %d, model links %d", got, linkTags)
	}
}
