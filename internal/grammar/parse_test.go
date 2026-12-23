package grammar

import (
	"slices"
	"testing"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
)

func contents(source string) []string {
	var out []string
	_ = ast.Walk(Parse([]byte(source)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && n.FirstChild() != nil {
			if _, inline := n.FirstChild().(ast.InlineNode); inline {
				var text string
				for _, s := range Content(n) {
					text += source[s.Start:s.End]
				}
				out = append(out, text)
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

func TestContentExcludesPrefixesAndCheckboxes(t *testing.T) {
	for source, want := range map[string][]string{
		"> a\n> b":       {"a\nb"},
		"- [x] done":     {" done"},
		"- [ ] a\n\n  b": {" a", "b"},
		"- b [x] y":      {"b [x] y"},
		"[x] y":          {"[x] y"},
		"# h #\r\n":      {"h"},
		"```\na\n```":    nil,
		"<div>\nb":       nil,
	} {
		if got := contents(source); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", source, got, want)
		}
	}
}

func TestParseInlineReadsOneParagraphWithGivenDefinitions(t *testing.T) {
	definitions := []parser.LinkDefinition{parser.NewLinkDefinition([]byte("R"), []byte("/u"), nil)}
	root := ParseInline([]byte("# [a][r] - b"), definitions).FirstChild()
	if root.Kind() != ast.KindParagraph || root.NextSibling() != nil {
		t.Fatalf("block syntax was read in inline content: %v", root.Kind())
	}
	var targets []string
	for child := range root.Children() {
		if link, ok := child.(*ast.Link); ok {
			targets = append(targets, string(link.Destination.Bytes(nil)))
		}
	}
	if !slices.Equal(targets, []string{"/u"}) {
		t.Errorf("targets %q", targets)
	}
}
