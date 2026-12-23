package marksani_test

import (
	"bytes"
	"errors"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func checked(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func say(args ...any) {
	_, _ = fmt.Fprintln(os.Stdout, args...)
}

func sameError(a, b error) bool {
	return errors.Is(a, b) && errors.Is(b, a)
}

func ExampleStream() {
	text := []byte("# Walk\n\nTake the **train**.\n")
	sink := func(p marksani.Patch) error {
		for _, block := range p.Sealed {
			say("sealed", block.ID, block.Kind, block.Span, "final:", p.Final)
		}
		return nil
	}
	stream := marksani.NewStream("walk:1", bytes.NewReader(text), sink)
	checked(stream.Feed(text))
	checked(stream.Finish())
	// Output:
	// sealed walk:1#0 heading {0 7} final: false
	// sealed walk:1#7 trivia {7 8} final: false
	// sealed walk:1#8 paragraph {8 28} final: true
}

func ExampleNewStream() {
	text := []byte("# A short walk\n\nTake the **train**.\n")
	sink := func(p marksani.Patch) error {
		for _, block := range p.Sealed {
			if _, err := fmt.Fprintln(os.Stdout, block.ID, block.Kind, block.Span); err != nil {
				return err
			}
		}
		return nil
	}
	stream := marksani.NewStream("walk:1", bytes.NewReader(text), sink)
	checked(stream.Feed(text))
	checked(stream.Finish())
	// Output:
	// walk:1#0 heading {0 15}
	// walk:1#15 trivia {15 16}
	// walk:1#16 paragraph {16 36}
}

func ExampleStream_Preview() {
	text := []byte("# Walk\n\n- 지도\n- 차\n")
	sink := func(p marksani.Patch) error {
		for _, block := range p.Sealed {
			say("sealed", block.Kind, "through", p.Through)
		}
		for _, block := range p.Tail {
			say("tail", block.Kind, "with", len(block.Children), "items through", p.Through)
		}
		return nil
	}
	stream := marksani.NewStream("walk:2", bytes.NewReader(text), sink)
	for _, chunk := range [][]byte{text[:17], text[17:]} {
		checked(stream.Feed(chunk))
		checked(stream.Preview())
	}
	checked(stream.Finish())
	// Output:
	// sealed heading through 8
	// sealed trivia through 8
	// tail unordered_list with 1 items through 17
	// tail unordered_list with 2 items through 23
	// sealed unordered_list through 23
}

func ExampleStream_Preview_afterSeal() {
	text := []byte("# A\n\npara")
	sink := func(p marksani.Patch) error {
		say("revision", p.Revision, "through", p.Through, "sealed", len(p.Sealed), "tail", len(p.Tail))
		return nil
	}
	stream := marksani.NewStream("walk:5", bytes.NewReader(text), sink)
	checked(stream.Feed(text))
	checked(stream.Preview())
	checked(stream.Preview())
	// Output:
	// revision 1 through 5 sealed 2 tail 0
	// revision 2 through 9 sealed 0 tail 1
}

type brokenStore struct{ err error }

func (s brokenStore) ReadAt([]byte, int64) (int, error) {
	return 0, s.err
}

func ExampleStream_sourceFailure() {
	lost := errors.New("journal truncated")
	stream := marksani.NewStream("walk:3", brokenStore{lost}, func(marksani.Patch) error { return nil })
	err := stream.Feed([]byte("# A short walk\n\n"))
	say("source:", errors.Is(err, marksani.ErrSource), "failed:", errors.Is(err, marksani.ErrFailed), "cause:", sameError(errors.Unwrap(err), lost))
	say("same refusal:", sameError(stream.Finish(), err), "finished:", errors.Is(stream.Preview(), marksani.ErrFinished))
	// Output:
	// source: true failed: true cause: true
	// same refusal: true finished: false
}

func ExampleStream_sinkFailure() {
	text := []byte("# A short walk\n\n")
	busy := errors.New("display busy")
	calls := 0
	sink := func(marksani.Patch) error {
		calls++
		return busy
	}
	stream := marksani.NewStream("walk:4", bytes.NewReader(text), sink)
	err := stream.Feed(text)
	say("sink:", errors.Is(err, marksani.ErrSink), "failed:", errors.Is(err, marksani.ErrFailed), "cause:", sameError(errors.Unwrap(err), busy))
	say("same refusal:", sameError(stream.Finish(), err), "calls:", calls)
	// Output:
	// sink: true failed: true cause: true
	// same refusal: true calls: 1
}

func ExampleBlock() {
	source := []byte("[**雪&amp;茶**](https://example.org \"Map\")\n")
	var sealed []marksani.Block
	sink := func(p marksani.Patch) error {
		sealed = append(sealed, p.Sealed...)
		return nil
	}
	stream := marksani.NewStream("tea:1", bytes.NewReader(source), sink)
	checked(stream.Feed(source))
	checked(stream.Finish())
	for _, run := range sealed[0].Runs {
		say(fmt.Sprintf("%q copies %q", run.Text, source[run.Span.Start:run.Span.End]))
	}
	run := sealed[0].Runs[0]
	say(sealed[0].ID, sealed[0].Kind, sealed[0].Span, run.Link, run.Title, run.Style == marksani.Strong|marksani.Linked, run.Grade == marksani.Exact)
	// Output:
	// "雪" copies "雪"
	// "&" copies "&amp;"
	// "茶" copies "茶"
	// tea:1#0 paragraph {0 45} https://example.org Map true true
}

func ExampleOptions() {
	source := []byte("~~~mermaid\ngraph TD; a-->b\n~~~\n")
	for _, options := range [][]marksani.Options{nil, {{Mermaid: true}}} {
		stream := marksani.NewStream("chart:1", bytes.NewReader(source), func(p marksani.Patch) error {
			for _, block := range p.Sealed {
				say(block.Kind, block.Language, "diagnostics:", len(block.Diagnostics))
				for _, d := range block.Diagnostics {
					say("reason:", d.Reason)
				}
			}
			return nil
		}, options...)
		checked(stream.Feed(source))
		checked(stream.Finish())
	}
	// Output:
	// diagram mermaid diagnostics: 1
	// reason: engine absent
	// diagram mermaid diagnostics: 0
}

func ExampleRun() {
	source := []byte("Ship it **today")
	stream := marksani.NewStream("note:1", bytes.NewReader(source), func(p marksani.Patch) error {
		for _, block := range p.Sealed {
			for _, run := range block.Runs {
				say(fmt.Sprintf("%q strong=%t grade=%d reason=%q", run.Text, run.Style&marksani.Strong != 0, run.Grade, run.Reason))
			}
		}
		return nil
	})
	checked(stream.Feed(source))
	checked(stream.Finish())
	// Output:
	// "Ship it " strong=false grade=0 reason=""
	// "today" strong=true grade=1 reason="unclosed emphasis"
}

func TestRefusalCategories(t *testing.T) {
	categories := []error{marksani.ErrFinished, marksani.ErrFailed, marksani.ErrSource, marksani.ErrSink}
	matches := [...][4]bool{
		{true, false, false, false},
		{false, true, false, false},
		{false, true, true, false},
		{false, true, false, true},
	}
	for i, cause := range categories {
		wrapped := fmt.Errorf("render: %w", cause)
		for j, category := range categories {
			if errors.Is(wrapped, category) != matches[i][j] {
				t.Errorf("wrapped category %d matched category %d incorrectly", i, j)
			}
		}
	}
}

func TestRootDependencies(t *testing.T) {
	const root = "github.com/gosuda/marksani"
	const goldmark = "github.com/yuin/goldmark/v2"
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", "-f", "{{if and (not .Standard) (not .ForTest)}}{{.ImportPath}}{{end}}", root)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("list root dependencies: %v", err)
	}
	found := false
	for path := range strings.FieldsSeq(string(out)) {
		switch {
		case path == root:
			found = true
		case strings.HasPrefix(path, root+"/internal/"), path == goldmark, strings.HasPrefix(path, goldmark+"/"), path == root+".test":
		default:
			t.Errorf("unexpected root dependency: %s", path)
		}
	}
	if !found {
		t.Fatal("dependency listing omitted the root package")
	}
}

func TestPublicSurface(t *testing.T) {
	want := strings.Fields(`
		NewStream Options Options.Images Options.D2 Options.Mermaid
		Stream Stream.Feed Stream.Preview Stream.Finish SourceStore SourceStore.ReadAt Sink
		Patch Patch.Generation Patch.Base Patch.Revision Patch.Through Patch.Sealed Patch.Tail Patch.Final
		Block Block.ID Block.Kind Block.Span Block.Children Block.Runs Block.Level Block.StartNumber Block.Tight
		Block.Task Block.Language Block.Fence Block.Align Block.Diagnostics
		Span Span.Start Span.End Diagnostic Diagnostic.Span Diagnostic.Reason Grade Exact High Medium Unsure
		Run Run.Kind Run.Span Run.Text Run.Style Run.Link Run.Title Run.ImageURL Run.LinkStart
		Run.Display Run.Body Run.Grade Run.Reason
		BlockKind Paragraph Heading Rule Quote UnorderedList OrderedList ListItem CodeBlock Formula Diagram
		Table TableHeader TableRow TableCell Literal Trivia
		Task TaskOpen TaskDone Fence OpenFence ClosedFence Alignment AlignLeft AlignCenter AlignRight
		RunKind Text InlineCode SoftBreak HardBreak Image InlineFormula Style Strong Emphasis Strike Linked
		Reason ReasonUnclosedCode ReasonUnclosedEmphasis ReasonIncompleteLink ReasonUnclosedFormula
		ReasonUnclosedFence ReasonMissingSeparator ReasonAmbiguous ReasonExcessCells ReasonUnorderedBlocks
		ReasonEngineAbsent ReasonImagesAbsent ReasonBoundaryDisagreement ReasonSourceLimit ReasonDefinitionLimit
		ReasonRegionLimit ReasonPreviewLimit ReasonStepLimit ReasonDepthLimit ReasonNodeLimit ReasonColumnLimit
		ReasonCellLimit ReasonDiagnosticLimit
		DialectRevision ErrFinished ErrFailed ErrSource ErrSink
		ReferenceWindow MaxDefinitions MaxDefinitionBytes MaxRegionBytes MaxPreviewBytes MaxDepth MaxNodes MaxColumns
		MaxCells MaxDiagnostics MaxFigureBytes StepsPerByte BaseSteps CitationStepsPerByte RepairReserve MaxRepairs MaxLinkCandidates
	`)
	slices.Sort(want)
	if got := exportedNames(t); !slices.Equal(got, want) {
		t.Fatalf("exported names changed:\n got %q\nwant %q", got, want)
	}
}

func exportedNames(t *testing.T) []string {
	t.Helper()
	const root = "github.com/gosuda/marksani"
	export, err := exec.CommandContext(t.Context(), "go", "list", "-export", "-f", "{{.Export}}", root).Output()
	if err != nil {
		t.Fatalf("list export data: %v", err)
	}
	imported := importer.ForCompiler(token.NewFileSet(), "gc", func(string) (io.ReadCloser, error) {
		return os.Open(strings.TrimSpace(string(export)))
	})
	pkg, err := imported.Import(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, name := range pkg.Scope().Names() {
		object := pkg.Scope().Lookup(name)
		if !object.Exported() {
			continue
		}
		names = append(names, name)
		if _, ok := object.(*types.TypeName); ok {
			members := slices.Concat(methodNames(object.Type()), fieldNames(object.Type()))
			slices.Sort(members)
			for _, member := range slices.Compact(members) {
				names = append(names, name+"."+member)
			}
		}
	}
	slices.Sort(names)
	return names
}

func methodNames(typ types.Type) []string {
	if !types.IsInterface(typ) {
		typ = types.NewPointer(typ)
	}
	var names []string
	for method := range types.NewMethodSet(typ).Methods() {
		if method.Obj().Exported() {
			names = append(names, method.Obj().Name())
		}
	}
	return names
}

func fieldNames(typ types.Type) []string {
	if pointer, ok := typ.Underlying().(*types.Pointer); ok {
		typ = pointer.Elem()
	}
	fields, ok := typ.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	var names []string
	for field := range fields.Fields() {
		if field.Exported() {
			names = append(names, field.Name())
		}
		if field.Embedded() {
			names = append(names, fieldNames(field.Type())...)
		}
	}
	return names
}
