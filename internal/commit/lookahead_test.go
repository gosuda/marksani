package commit_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"

	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/corpus"
	"github.com/gosuda/marksani/internal/inline"
	"github.com/gosuda/marksani/internal/work"
)

var oracle = parser.New(parser.WithExtensions(inline.NewParser(), inline.NewMathParser(), extension.NewTableParser(), extension.NewTaskListItemParser()))

func withoutLinkShortcut() parser.ParseOption {
	return parser.WithContext(struct{ parser.Context }{parser.NewContext()})
}

var suffixes = []string{"", "\n- sibling\n", "    indented\n\n", "---\n", "|---|---|\n", "lazy\n> again\n", "````\n\n", "  \"title\"\n\n", "[late]: /new\n\n[late]: /duplicate\n", "  ```\n\n", "]\n", "$$\n"}

func projection(t *testing.T, source []byte, end int) []string {
	t.Helper()
	var result []string
	for root := range oracle.Parse(source, withoutLinkShortcut()).Children() {
		if root.Pos() >= end {
			break
		}
		err := ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
			if !enter {
				result = append(result, ")")
				return ast.WalkContinue, nil
			}
			if n.Pos() >= end {
				return ast.WalkStop, fmt.Errorf("%s owns %s at %d beyond cut %d", root.Kind(), n.Kind(), n.Pos(), end)
			}
			if b, ok := n.(ast.BlockNode); ok {
				result = append(result, fmt.Sprint(b.Source()))
			}
			result = append(result, fmt.Sprintf("%s:%d:%v", n.Kind(), n.Pos(), n.Dump(source).Properties))
			return ast.WalkContinue, nil
		})
		if err != nil {
			t.Fatalf("%v in %q", err, source)
		}
	}
	return result
}

func checkBoundary(t *testing.T, src string, cut commit.Cut, final bool) {
	t.Helper()
	if cut.Deferred || cut.Proof == commit.EOF {
		return
	}
	if cut.End > cut.Through || cut.Through > len(src) {
		t.Fatalf("bad evidence %+v for %q", cut, src)
	}
	want := projection(t, []byte(src), cut.End)
	if final {
		return
	}
	for _, tail := range suffixes {
		got := projection(t, []byte(src[:cut.Through]+tail), cut.End)
		if !slices.Equal(got, want) {
			t.Fatalf("%q cut %+v suffix %q: %v instead of %v", src, cut, tail, got, want)
		}
	}
}

func checkFeed(t *testing.T, math commit.DisplayMath, src string) {
	t.Helper()
	for _, s := range scan(math, src) {
		checkBoundary(t, src, s.cut, s.final)
	}
}

func TestFullLookahead(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		src := row.Markdown + "\n\nnext\n"
		checkFeed(t, nil, src)
		checkFeed(t, dollars{}, src)
	}
}

func TestTitleAtEOF(t *testing.T) {
	const src = "[x]\n\n[x]: /u\n"
	for _, title := range []string{"", "title"} {
		input := src
		if title != "" {
			input += "  \"title\"\n\n"
		}
		checkFeed(t, nil, input)
		cut := verify(t, nil, input)[0]
		if len(cut.Bindings) != 1 || cut.Bindings[0].Definition.Title != title {
			t.Fatalf("%q: %+v", input, cut)
		}
	}
}

func TestForcedScope(t *testing.T) {
	prefix := "[x]: /old\n\n"
	body := strings.Repeat("b", work.MaxRegionBytes-len("\n[pending]\n")-2) + "\n[pending]\n"
	src := prefix + body + "[x]\n\n[pending]: /new\n\n"
	cuts := verify(t, nil, src)
	forced := false
	for _, c := range cuts {
		if len(c.Bindings) != 0 {
			t.Fatalf("cross-scope binding: %+v", c)
		}
		if c.Proof == commit.Forced {
			forced = true
			if c.End != len(prefix+body) || c.Diagnostic != "region-limit" {
				t.Fatalf("wrong cut: %+v", c)
			}
		}
	}
	if !forced {
		t.Fatalf("missing forced boundary: %+v", cuts)
	}
}
