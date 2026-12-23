package boundary

import (
	"iter"
	"slices"
	"strings"
)

// A Template is one line that generated documents are assembled from.
type Template struct {
	Name string
	Line string
}

// Templates returns the fifteen line templates of the release plan.
func Templates() []Template {
	return []Template{
		{"blank", ""},
		{"paragraph", "text"},
		{"triple dash", "---"},
		{"triple equals", "==="},
		{"bullet", "- item"},
		{"ordered item", "1. item"},
		{"quote", "> quote"},
		{"opening fence", "```"},
		{"closing fence", "````"},
		{"table header", "| a | b |"},
		{"delimiter row", "| --- | --- |"},
		{"definition", "[d]: /u"},
		{"indented code", "    code"},
		{"html opener", "<!-- open"},
		{"setext underline", "="},
	}
}

// Constructs returns the lines that complete the block constructs of
// Templates: every HTML class, container nesting, reference form, fence
// variant and inline protection.
func Constructs() []Template {
	return []Template{
		{"atx heading", "# head"},
		{"task item", "- [ ] task"},
		{"done item", "- [x] done"},
		{"star bullet", "* item"},
		{"plus bullet", "+ item"},
		{"parenthesized item", "1) item"},
		{"empty item", "-"},
		{"indented bullet", "  - item"},
		{"deep bullet", "    - item"},
		{"quoted bullet", "> - item"},
		{"nested quote", "> > quote"},
		{"continuation text", "   continuation"},
		{"tab code", "\tcode"},
		{"trailing spaces", "a  "},
		{"rule", "***"},
		{"fence with info", "```go"},
		{"fence with backtick info", "``` a`b"},
		{"tilde fence", "~~~"},
		{"tilde fence with backticks", "~~~ a`b"},
		{"comment", "<!-- note"},
		{"comment end", "-->"},
		{"pre", "<pre>"},
		{"script", "<script>"},
		{"style", "<style>"},
		{"textarea", "<textarea>"},
		{"division", "<div>"},
		{"span", "<span>"},
		{"closing division", "</div>"},
		{"processing instruction", "<?php"},
		{"declaration", "<!A"},
		{"cdata", "<![CDATA["},
		{"cdata end", "]]>"},
		{"reference", "[r]"},
		{"collapsed reference", "[r][]"},
		{"full reference", "[x][r]"},
		{"image reference", "![r]"},
		{"inline link", "[t](dest)"},
		{"code reference", "`[r]`"},
		{"escaped reference", "\\[r]"},
		{"open title", "[d]: /u \"t"},
		{"title line", "\"t\""},
		{"header without pipes", "a | b"},
		{"tight delimiter", "|-|-|"},
		{"aligned delimiter", "| :- | -: |"},
		{"table row", "| x | y |"},
		{"emphasis", "*a*"},
		{"strike", "~~a~~"},
		{"math", "$x$"},
		{"display math", "$$x$$"},
	}
}

// A Document is a sequence of lines.
type Document struct {
	Name  string
	Lines []string
}

// Sequences yields every document of at most depth lines drawn from templates,
// shortest first.
func Sequences(depth int, templates []Template) iter.Seq[Document] {
	return func(yield func(Document) bool) {
		level := []Document{{}}
		if !yield(level[0]) {
			return
		}
		for range depth {
			level = grow(level, templates)
			for _, d := range level {
				if !yield(d) {
					return
				}
			}
		}
	}
}

func grow(level []Document, templates []Template) []Document {
	var next []Document
	for _, d := range level {
		for _, t := range templates {
			next = append(next, Document{Name: strings.TrimPrefix(d.Name+"/"+t.Name, "/"), Lines: append(slices.Clone(d.Lines), t.Line)})
		}
	}
	return next
}

// An Ending is how the lines of a Document end.
type Ending int

const (
	LF Ending = iota
	CRLF
	CR
	// Open ends every line but the last, so the document ends without a line
	// ending.
	Open
	// Mixed rotates LF, CRLF and CR from line to line.
	Mixed
)

var everyEnding = []Ending{LF, CRLF, CR, Mixed, Open}

func (e Ending) String() string {
	return [...]string{"LF", "CRLF", "CR", "open", "mixed"}[e]
}

func (e Ending) terminator(line int) string {
	switch e {
	case CRLF:
		return "\r\n"
	case CR:
		return "\r"
	case Mixed:
		return [...]string{"\n", "\r\n", "\r"}[line%3]
	case LF, Open:
	}
	return "\n"
}

// Bytes renders the Document with the Ending.
func (d Document) Bytes(e Ending) []byte {
	var out []byte
	for i, line := range d.Lines {
		out = append(out, line...)
		if i == len(d.Lines)-1 && e == Open {
			return out
		}
		out = append(out, e.terminator(i)...)
	}
	return out
}

// Sessions returns, for each ending, every way to feed the rendered Document.
// No ending means all five.
func Sessions(d Document, endings ...Ending) []Session {
	if len(endings) == 0 {
		endings = everyEnding
	}
	var sessions []Session
	for _, e := range endings {
		sessions = append(sessions, EverySplit(d.Bytes(e))...)
	}
	return sessions
}

// A Wrapper nests the lines of a Document in containers.
type Wrapper int

const (
	Plain Wrapper = iota
	Quote
	Item
	QuoteInItem
	ItemInQuote
)

var everyWrapper = []Wrapper{Plain, Quote, Item, QuoteInItem, ItemInQuote}

func (w Wrapper) String() string {
	return [...]string{"plain", "quote", "item", "quote in item", "item in quote"}[w]
}

// Nest returns the Document with its lines inside the containers of the Wrapper.
func (d Document) Nest(w Wrapper) Document {
	switch w {
	case Plain:
	case Quote:
		return d.nested(" in quote", func(_ int, line string) string {
			if strings.TrimSpace(line) == "" {
				return ">"
			}
			return "> " + line
		})
	case Item:
		return d.nested(" in item", func(i int, line string) string {
			if i == 0 {
				return strings.TrimSuffix("- "+line, " ")
			}
			return "  " + line
		})
	case QuoteInItem:
		return d.Nest(Item).Nest(Quote)
	case ItemInQuote:
		return d.Nest(Quote).Nest(Item)
	}
	return d
}

func (d Document) nested(suffix string, wrap func(i int, line string) string) Document {
	nested := Document{Name: d.Name + suffix, Lines: make([]string, len(d.Lines))}
	for i, line := range d.Lines {
		nested.Lines[i] = wrap(i, line)
	}
	return nested
}

// TierSessions returns the sessions of a section 6 tier: every document of at
// most depth lines over the plan's templates, every template and construct
// line alone and nested in every Wrapper, each with its line endings and every feed split.
// Depth 1 uses every ending on the template lines; deeper tiers add the
// template sequences with LF and CRLF.
func TierSessions(depth int) []Session {
	var sessions []Session
	add := func(d Document, endings ...Ending) {
		sessions = append(sessions, Sessions(d, endings...)...)
	}
	for d := range Sequences(depth, Templates()) {
		add(d, LF, CRLF)
		if depth == 1 {
			add(d, CR, Mixed, Open)
		}
	}
	for d := range Sequences(1, slices.Concat(Templates(), Constructs())) {
		add(d, LF, CRLF)
		for _, w := range everyWrapper[1:] {
			add(d.Nest(w), LF)
		}
	}
	return sessions
}
