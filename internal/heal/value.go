package heal

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/inline"
)

type converter struct {
	admit       func(depth int) bool
	tree        []byte
	text        []byte
	view        view
	locate      func(int) int
	cursor      int
	leaked      bool
	definitions []parser.LinkDefinition
}

type extent struct{ lo, hi int }

func (c *converter) children(n ast.Node, depth int) ([]Value, extent, bool) {
	var out []Value
	all := extent{c.cursor, c.cursor}
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if !c.admit(depth) {
			return nil, all, false
		}
		v, e, ok := c.node(child, depth)
		if !ok {
			return nil, all, false
		}
		if v.Kind == 0 {
			continue
		}
		v.Input, v.Projected = c.view.span(e.lo, e.hi)
		if len(out) == 0 {
			all.lo = e.lo
		}
		all.hi = e.hi
		out = append(out, v)
	}
	return out, all, true
}

func (c *converter) node(n ast.Node, depth int) (Value, extent, bool) {
	switch node := n.(type) {
	case *ast.Text:
		v, e := c.textual(node)
		return v, e, true
	case *ast.CodeSpan:
		v, e := c.code()
		return v, e, true
	case *inline.Formula:
		v, e := c.formula(node)
		return v, e, true
	case *ast.AutoLink:
		v, e := c.raw(Autolink, node.Text.Indices())
		v.Destination = node.Destination.Value(c.tree)
		return v, e, true
	case *ast.RawHTML:
		v, e := c.raw(HTML, node.Value.Indices())
		return v, e, true
	case *ast.Link:
		return c.link(node, depth, linked{kind: Link, width: 1, destination: node.Destination, title: node.Title, reference: node.Reference})
	case *ast.Image:
		return c.link(node, depth, linked{kind: Image, width: 2, destination: node.Destination, title: node.Title, reference: node.Reference})
	}
	return c.wrapper(n, depth)
}

func (c *converter) wrapper(n ast.Node, depth int) (Value, extent, bool) {
	var kind Kind
	width := 2
	switch n.(type) {
	case *ast.Emphasis:
		kind, width = Emphasis, 1
	case *ast.Strong:
		kind = Strong
	case *extast.Strikethrough:
		kind = Strike
	default:
		return Value{}, extent{}, true
	}
	kids, inner, ok := c.children(n, depth+1)
	e := extent{inner.lo - width, inner.hi + width}
	c.cursor = e.hi
	return Value{Kind: kind, Children: kids, Grade: Exact}, e, ok
}

func (c *converter) content(lo, hi int) []block.Span {
	c.leaked = c.leaked || c.view.leaks(lo, hi)
	return c.view.pieces(lo, hi)
}

func (c *converter) textual(n *ast.Text) (Value, extent) {
	e := extent{c.cursor, c.cursor}
	if !n.Value.IsOwned() {
		index := n.Value.Index()
		e = extent{c.locate(index.Start), c.locate(index.Stop)}
	}
	v := Value{Kind: Text, Body: c.content(e.lo, e.hi), Grade: Exact}
	switch {
	case n.HardLineBreak():
		v.Break = HardBreak
	case n.SoftLineBreak():
		v.Break = SoftBreak
	}
	c.cursor = e.hi
	return v, e
}

func ticks(b []byte) int {
	n := 0
	for n < len(b) && b[n] == '`' {
		n++
	}
	return n
}

func closingTicks(b []byte, width int) int {
	for i := 0; i < len(b); {
		n := ticks(b[i:])
		if n == width {
			return i
		}
		i += max(n, 1)
	}
	return len(b)
}

func (c *converter) code() (Value, extent) {
	lo := c.cursor + max(bytes.IndexByte(c.text[c.cursor:], '`'), 0)
	width := ticks(c.text[lo:])
	body := min(lo+width, len(c.text))
	end := body + closingTicks(c.text[body:], width)
	v := Value{Kind: Code, Body: c.content(body, end), Grade: Exact}
	c.cursor = min(end+width, len(c.text))
	return v, extent{lo, c.cursor}
}

func closerFor(opening []byte) string {
	switch {
	case bytes.HasPrefix(opening, []byte("$$")):
		return "$$"
	case bytes.HasPrefix(opening, []byte(`\[`)):
		return `\]`
	case bytes.HasPrefix(opening, []byte(`\(`)):
		return `\)`
	}
	return "$"
}

func partialCloser(body []byte, closer string) int {
	if len(closer) == 2 && strings.HasSuffix(string(body[max(0, len(body)-1):]), closer[:1]) {
		return 1
	}
	return 0
}

func (c *converter) formula(n *inline.Formula) (Value, extent) {
	e := extent{c.locate(n.Span.Start), c.locate(n.Span.Stop)}
	v := Value{Kind: Formula, Display: n.FormulaKind == inline.Display, Grade: Exact}
	for _, r := range n.Body {
		v.Body = append(v.Body, c.content(c.locate(r.Start), c.locate(r.Stop))...)
	}
	if n.State == inline.Open {
		v.Pending, v.Grade, v.Rule = true, Grade(n.Grade), RuleMath
		v.Body = c.trimCloser(v.Body, e)
	}
	c.cursor = e.hi
	return v, e
}

func (c *converter) trimCloser(body []block.Span, e extent) []block.Span {
	last := len(body) - 1
	if last < 0 || partialCloser(c.text[e.lo:e.hi], closerFor(c.text[e.lo:e.hi])) == 0 {
		return body
	}
	body[last].End--
	if body[last].End == body[last].Start {
		return body[:last]
	}
	return body
}

func (c *converter) raw(kind Kind, indices []text.Index) (Value, extent) {
	v := Value{Kind: kind, Grade: Exact}
	e := extent{c.cursor, c.cursor}
	for i, index := range indices {
		lo, hi := c.locate(index.Start), c.locate(index.Stop)
		if i == 0 {
			e.lo = lo
		}
		e.hi = hi
		v.Body = append(v.Body, c.content(lo, hi)...)
	}
	c.cursor = e.hi
	return v, e
}

type linked struct {
	kind        Kind
	width       int
	destination text.SingleLineValue
	title       text.MultiLineValue
	reference   *ast.ReferenceLink
}

func (c *converter) link(n ast.Node, depth int, l linked) (Value, extent, bool) {
	lo := c.locate(n.Pos())
	c.cursor = lo + l.width
	kids, inner, ok := c.children(n, depth+1)
	label := extent{lo + l.width, max(inner.hi, lo+l.width)}
	label.hi += max(unescapedIndex(c.text[label.hi:], ']'), 0)
	v := Value{Kind: l.kind, Children: kids, Grade: Exact}
	v.Destination, v.Title = l.destination.Value(c.tree), l.title.Value(c.tree)
	if l.reference != nil {
		c.define(l.reference, label, v)
	}
	c.cursor = linkEnd(c.text, label.hi+1)
	return v, extent{lo, c.cursor}, ok
}

func (c *converter) define(reference *ast.ReferenceLink, label extent, v Value) {
	name := reference.Value.Bytes(c.tree)
	if len(bytes.TrimSpace(name)) == 0 {
		name = c.text[label.lo:label.hi]
	}
	c.definitions = append(c.definitions, parser.NewLinkDefinition(name, []byte(v.Destination), []byte(v.Title)))
}

func linkEnd(b []byte, after int) int {
	if after >= len(b) {
		return len(b)
	}
	switch b[after] {
	case '(':
		if end, closers, ok := scanTail(b, after); ok && closers == "" {
			return end
		}
	case '[':
		if i := unescapedIndex(b[after+1:], ']'); i >= 0 {
			return after + i + 2
		}
	}
	return after
}

func unescapedIndex(b []byte, mark byte) int {
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case mark:
			return i
		}
	}
	return -1
}
