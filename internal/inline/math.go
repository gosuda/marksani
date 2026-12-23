package inline

import (
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/text"
)

type FormulaKind uint8

const (
	Inline FormulaKind = iota + 1
	Display
)

func (k FormulaKind) String() string {
	if k == Display {
		return "display"
	}
	return "inline"
}

type FormulaState uint8

const (
	Closed FormulaState = iota + 1
	Open
)

func (s FormulaState) String() string {
	if s == Open {
		return "open"
	}
	return "closed"
}

type Grade uint8

const (
	Exact Grade = iota + 1
	High
	Medium
)

func (g Grade) String() string {
	switch g {
	case Exact:
		return "exact"
	case High:
		return "high"
	case Medium:
		return "medium"
	}
	return ""
}

type Formula struct {
	ast.BaseInline
	FormulaKind FormulaKind
	State       FormulaState
	Grade       Grade
	Span        text.Index
	Body        []text.Index
}

var KindFormula = ast.NewNodeKind("Formula")

func (n *Formula) Kind() ast.NodeKind {
	return KindFormula
}

func (n *Formula) Pos() int {
	return n.Span.Start
}

func (n *Formula) SetPos(int) {
}

func (n *Formula) Dump(_ []byte) *ast.NodeDump {
	return ast.NewNodeDump(n, map[string]any{
		"FormulaKind": n.FormulaKind.String(),
		"State":       n.State.String(),
		"Grade":       n.Grade.String(),
		"Span":        n.Span,
		"Body":        n.Body,
	})
}

func (n *Formula) FirstRune(source []byte) (rune, bool) {
	if n.Span.Start >= n.Span.Stop {
		return 0, false
	}
	r, _ := utf8.DecodeRune(source[n.Span.Start:n.Span.Stop])
	return r, true
}

func (n *Formula) LastRune(source []byte) (rune, bool) {
	if n.Span.Start >= n.Span.Stop {
		return 0, false
	}
	r, _ := utf8.DecodeLastRune(source[n.Span.Start:n.Span.Stop])
	return r, true
}
