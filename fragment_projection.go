package marksani

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// Goldmark v2.1.17 drops some terminal bytes before either projection runs.
// Restore their source ranges once in the shared tree.
func retainTerminalBytes(src []byte, node ast.Node) {
	switch n := node.(type) {
	case *ast.CodeBlock:
		if n.CodeBlockKind == ast.CodeBlockKindFenced && n.Info.IsEmpty() {
			start := n.Pos()
			start += util.TrimLeftLength(src[start:], src[start:start+1])
			if start == len(src)-1 && !bytes.ContainsAny(src[start:], " \t\r\n\v\f") {
				n.Info = text.NewSingleLineValueFromIndex(text.NewIndex(start, len(src)), text.IdentityDecoder)
			}
		}
	case *extast.TableCell:
		retainEscapedPipe(src, n)
	}
}

// The table extension strips a trailing pipe even if the final text
// escapes it. Keep a separately authored outer delimiter structural.
func retainEscapedPipe(src []byte, cell *extast.TableCell) {
	last, ok := cell.LastChild().(*ast.Text)
	if !ok || len(cell.Source()) == 0 {
		return
	}
	segment := &cell.Source()[0]
	stop := segment.Stop
	if stop >= len(src) || src[stop] != '|' || last.Value.Index().Stop != stop {
		return
	}
	tail := src[segment.Start:stop]
	if (len(tail)-len(bytes.TrimRight(tail, "\\")))%2 == 0 {
		return
	}
	segment.Stop++
	last.Value = last.Value.WithStop(segment.Stop)
}

// Goldmark renders only text leaves in image descriptions. Give its HTML
// writer the same plain label as Blocks so it escapes each character once.
// The tree belongs to this HTML render and has passed the depth check.
func prepareImageLabels(src []byte, doc ast.Node) error {
	if !bytes.Contains(src, []byte("![")) {
		return nil
	}
	p := projection{src: src}
	return ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		image, ok := node.(*ast.Image)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		var label strings.Builder
		p.writeAlt(&label, image, image.Pos()+len("!["))
		image.RemoveChildren()
		remaining := displayText(label.String())
		for remaining != "" {
			line, rest, more := strings.Cut(remaining, "\n")
			leaf := ast.NewText(text.NewSingleLineValueFromString(line, text.IdentityDecoder))
			leaf.SetSoftLineBreak(more)
			image.AppendChild(leaf)
			remaining = rest
		}
		return ast.WalkSkipChildren, nil
	})
}

// Match the table extension's parseRow. A short header is padded to the
// delimiter width. An overlong header rejects the whole table before any
// body cells are allocated.
func headerTooWide(line []byte, columns int) bool {
	line = bytes.Trim(line, " \t\r\n")
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	cells := 0
	start := 0
	for i, b := range line {
		if b == '|' && (i == 0 || line[i-1] != '\\') {
			cells++
			start = i + 1
		}
	}
	if start < len(line) {
		cells++
	}
	return cells > columns
}
