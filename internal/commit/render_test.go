package commit_test

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/corpus"
	"github.com/gosuda/marksani/internal/inline"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	gmhtml "github.com/yuin/goldmark/v2/renderer/html"
)

var continuations = []string{
	"", "\n- sibling\n", "  - nested\n", "    indented\n\n", "---\n", "===\n", "|---|---|\n", "lazy\n> again\n",
	"````\n\n", "  \"title\"\n\n", "[late]: /new\n\n[late]: /duplicate\n", "  ```\n\n", "]\n", "$$\n", "\n> q\n", "\n1. x\n",
}

var lines = []string{
	"", "para", "text | more", "---", "===", "- item", "* item", "1. first", "10. ten", "> quote", ">", "```", "```go", "~~~",
	"    indented", "  indented", "\tcode", "[ref]", "[ref]: /url", "[a](b)", "![i][ref]", "<div>", "</div>", "<script>",
	"</script>", "<!-- c -->", "<!--", "-->", "|a|b|", "|-|-|", "|1|2|", "title", "$$", "\\[", "\\]", "  cont", "    - deep",
	"  ```", "  x", "lazy", "   ```", "   <div>", "   $$", "2. second", "- [ ] task", "  [ref]: /u2", "[x]", "[x]: /x",
	"[x][]", "> - a", "> ```", "+ plus", "1) paren", "  - nested", "\t- t", "  <div>", "  $$", "![ref]", "[a]: /u 't'",
	"  'title'", "<pre>", "</pre>", "text\\", ">     code", ">> q", "- - -", "* * *", "  ", ">  ", "</pre\nx>", "1. x",
	"  1. o", "> - b", ">lazy", "  > q", "    > q", "<!x", "<?p", "]]>", "  <!--", "  --></pre>", " ~~~", "   ~~~",
	"[a]: <b> 'c'", "[a]:\n<b>", "  \"t\"", "[x]: /x 't'", "[x][y]", "  [x]", "- [x]", "> [x]", "text [x]", "![x]", "\t```", "\t<div>", "\t$", "  ]", "-", "+", "1.",
}

func document(rng *rand.Rand, count int) string {
	doc := make([]string, count)
	for i := range doc {
		doc[i] = lines[rng.IntN(len(lines))]
	}
	return strings.Join(doc, "\n") + "\n"
}

func standalone(t *testing.T, source string, cut commit.Cut) string {
	var doc strings.Builder
	doc.WriteString(source[:cut.End])
	for _, binding := range cut.Bindings {
		if binding.Definition.End <= cut.End {
			continue
		}
		fmt.Fprintf(&doc, "\n[%s]: %s", binding.Definition.Label, binding.Definition.Destination)
		if binding.Definition.Title != "" {
			fmt.Fprintf(&doc, " \"%s\"", binding.Definition.Title)
		}
		doc.WriteString("\n\n")
	}
	return renderBatch(t, doc.String())
}

type failure struct {
	source string
	cut    commit.Cut
	tail   string
}

var (
	batchParser   = parser.New(parser.WithExtensions(inline.NewParser(), inline.NewMathParser(), extension.NewTableParser(), extension.NewTaskListItemParser()))
	batchRenderer = gmhtml.New(gmhtml.WithUnsafe(), gmhtml.WithExtensions(extension.NewTableHTMLRenderer(), extension.NewTaskListItemHTMLRenderer(), extension.NewStrikethroughHTMLRenderer()), gmhtml.WithNodeRenderer(inline.KindFormula, gmhtml.NodeRendererFunc(renderFormula)))
)

func renderFormula(w io.Writer, source []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	span := n.(*inline.Formula).Span
	if _, err := io.WriteString(w, "<formula>"+html.EscapeString(string(source[span.Start:span.Stop]))+"</formula>"); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkSkipChildren, nil
}

func renderBatch(t *testing.T, source string) string {
	t.Helper()
	src := bytes.ToValidUTF8([]byte(source), []byte("\ufffd"))
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	src = bytes.ReplaceAll(src, []byte("\r"), []byte("\n"))
	doc := batchParser.Parse(src, withoutLinkShortcut())
	var buf strings.Builder
	if err := batchRenderer.Render(&buf, src, doc); err != nil {
		t.Fatalf("render %q: %v", source, err)
	}
	return buf.String()
}

func checkRendering(t *testing.T, math commit.DisplayMath, source string, tails []string) *failure {
	t.Helper()
	for _, s := range scan(math, source) {
		cut := s.cut
		if s.final || cut.Deferred || cut.Proof == commit.EOF || cut.End == 0 {
			continue
		}
		want := standalone(t, source, cut)
		for _, tail := range tails {
			if got := renderBatch(t, source[:cut.Through]+tail); !strings.HasPrefix(got, want) {
				return &failure{source, cut, tail}
			}
		}
	}
	return nil
}

func stable(t *testing.T, math commit.DisplayMath, sources []string, tails []string) {
	t.Helper()
	for _, source := range sources {
		if f := checkRendering(t, math, source, tails); f != nil {
			t.Fatalf("%q cut %d..%d %s %q then %q renders %q, committed %q", f.source, f.cut.End, f.cut.Through, f.cut.Proof, f.cut.Diagnostic, f.tail,
				renderBatch(t, f.source[:f.cut.Through]+f.tail), standalone(t, f.source, f.cut))
		}
	}
}

func TestCorpusRenderingStable(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, row := range rows {
		sources = append(sources, row.Markdown+"\n\nnext\n")
	}
	stable(t, nil, sources, continuations)
}

func TestGeneratedRenderingStable(t *testing.T) {
	for seed := range uint64(12) {
		rng := rand.New(rand.NewPCG(seed, 99)) //nolint:gosec // G404: seeded so failures replay
		for range 300 {
			tails := slices.Clone(continuations)
			for range 4 {
				tails = append(tails, document(rng, 1+rng.IntN(3)))
			}
			stable(t, nil, []string{document(rng, 2+rng.IntN(9))}, tails)
		}
	}
}
