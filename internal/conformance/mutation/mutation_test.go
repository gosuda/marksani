//go:build mutation

package mutation_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type edit struct {
	file        string
	anchor      string
	replacement string
}

type mutation struct {
	name    string
	site    string
	pkg     string
	test    string
	want    string
	witness string
	edits   []edit
}

const fenceGuard = "\tif b.Fence == OpenFence {\n\t\tunclosed(b.Runs)\n\t\treturn b\n\t}\n"

var mutations = []mutation{
	{
		name: "commit-on-any-blank", site: "internal/commit/scanner.go openLine: container blank returns Separator instead of holding",
		pkg: "./internal/commit", test: "TestLists", want: "held",
		witness: "TestLists case \"- a\\n\\n  b\\n\\nafter\\n\" in internal/commit/scanner_test.go",
		edits: []edit{{
			file:        "internal/commit/scanner.go",
			anchor:      "\tif blank {\n\t\ts.text = false\n\t\tif s.container {\n\t\t\ts.blank = s.line\n\t\t\treturn \"\"\n\t\t}\n\t\treturn Separator\n\t}",
			replacement: "\tif blank {\n\t\ts.text = false\n\t\treturn Separator\n\t}",
		}},
	},
	{
		name: "count-a-feed-as-eof", site: "stream.go Feed: scanner.Finish runs at every feed",
		pkg: "./", test: "TestStreamCommitsParagraphsButKeepsRevisableBlocks", want: "wrong stable prefix",
		witness: "pending \"```\\ncode\\n\\n\" case in TestStreamCommitsParagraphsButKeepsRevisableBlocks",
		edits: []edit{{
			file:        "stream.go",
			anchor:      "\ts.scanner.Feed(p, s.collect)\n",
			replacement: "\ts.scanner.Feed(p, s.collect)\n\ts.scanner.Finish(s.collect)\n",
		}},
	},
	{
		name: "reuse-a-sealed-slice", site: "region.go reuse: sealed parsed doc is reused even when the cut carries bindings",
		pkg: "./", test: "TestHeldPreviewKeepsTheCitationOfItsScope", want: "sealed [], want [http://held.example]",
		witness: "disputed-prefix case in TestHeldPreviewKeepsTheCitationOfItsScope (sealed citation links http://held.example)",
		edits: []edit{{
			file:        "region.go",
			anchor:      "if len(p.cut.Bindings) == 0 && parsed.Doc != nil {",
			replacement: "if parsed.Doc != nil {",
		}},
	},
	{
		name: "bind-an-expired-label", site: "internal/commit/queue.go resolve: definition window check d.End <= ref.Start+Window removed",
		pkg: "./internal/commit", test: "TestExpiry", want: "end 16385",
		witness: "definition ending 16385 bytes after the reference in TestExpiry",
		edits: []edit{{
			file:        "internal/commit/queue.go",
			anchor:      "if ok && d.End <= ref.Start+Window {",
			replacement: "if ok {",
		}},
	},
	{
		name: "pin-inline-link", site: "internal/grammar/boundary.go Inspect: every ast.Link node is recorded as a window-bound reference",
		pkg: "./internal/commit", test: "TestReferenceEvidence", want: "pinned:",
		witness: "\"[t](dest)\" case in TestReferenceEvidence",
		edits: []edit{{
			file:        "internal/grammar/boundary.go",
			anchor:      "facts.References = bindable(looked, cut)",
			replacement: pinInline,
		}},
	},
	{
		name: "disable-a-work-charge", site: "internal/work/meter.go Charge: charges always succeed and never count",
		pkg: "./internal/work", test: "TestCarry", want: "want stop",
		witness: "charge(1151),charge(128),charge(129) witness in TestCarry",
		edits: []edit{{
			file:        "internal/work/meter.go",
			anchor:      "func (m Meter) Charge(steps int) bool {\n\tif !m.running() {\n\t\treturn false\n\t}\n\tr := m.region\n\tif steps < 0 {\n\t\treturn m.stop(NegativeCount)\n\t}\n\tif uint64(steps) > BaseSteps+r.earned-r.spent {\n\t\treturn m.stop(StepLimit)\n\t}\n\tr.spent += uint64(steps)\n\tr.budget.spent += uint64(steps)\n\treturn true\n}",
			replacement: "func (m Meter) Charge(steps int) bool {\n\treturn m.running()\n}",
		}},
	},
	{
		name: "pair-lone-tildes", site: "internal/heal/analyze.go legalLength: single tilde accepted as a strike delimiter",
		pkg: "./internal/heal", test: "TestTildes", want: "\"~x~ ~~~y~~~\" edits:",
		witness: "\"~x~ ~~~y~~~\" case in TestTildes",
		edits: []edit{{
			file:        "internal/heal/analyze.go",
			anchor:      "return r.n == 2",
			replacement: "return r.n <= 2",
		}},
	},
	{
		name: "drop-a-mapped-byte", site: "internal/grammar/boundary.go Normalize: the LF byte of a CRLF pair is dropped from the mapped output",
		pkg: "./", test: "TestContainedFencesAreDiagrams", want: "Language:d2>",
		witness: "\"> ~~~d2\\r\\n> a -> b\\r\\n> ~~~\\r\\n\" case in TestContainedFencesAreDiagrams",
		edits: []edit{{
			file:        "internal/grammar/boundary.go",
			anchor:      "\t\tout = append(out, source[i])\n",
			replacement: "\t\tif source[i] == '\\n' && i > 0 && source[i-1] == '\\r' {\n\t\t\tcontinue\n\t\t}\n\t\tout = append(out, source[i])\n",
		}},
	},
	{
		name: "activate-an-incomplete-link", site: "internal/heal/verify.go repair: healed link destination is no longer cleared",
		pkg: "./internal/heal", test: "TestIncompleteLinksStayInert", want: "link?</u>[\"a\"]",
		witness: "\"[port](/pa\" case in TestIncompleteLinksStayInert",
		edits: []edit{{
			file:        "internal/heal/verify.go",
			anchor:      "\tif f.rule == RuleLink {\n\t\tv.Destination, v.Title = \"\", \"\"\n\t}\n",
			replacement: "",
		}},
	},
	{
		name: "run-an-open-diagram", site: "figure.go fenced+figure: OpenFence guard removed and the Diagram gate ignores open fences",
		pkg: "./", test: "TestOnlyClosedSmallFencesAreDiagrams", want: "is diagram, want code_block",
		witness: "\"~~~mermaid\\ngraph\\n\" open-fence case in TestOnlyClosedSmallFencesAreDiagrams",
		edits: []edit{
			{file: "figure.go", anchor: fenceGuard, replacement: ""},
			{file: "figure.go", anchor: "if !code.Diagram {", replacement: "if !code.Diagram && !code.Open {"},
		},
	},
	{
		name: "accept-a-revision-gap", site: "stream.go deliver: Revision is Base+2 instead of Base+1",
		pkg: "./internal/proptest", test: "TestStreamDelivery", want: "invalid patch",
		witness: "every patch of the live session in TestStreamDelivery (view.apply requires Revision == Base+1)",
		edits: []edit{{
			file:        "stream.go",
			anchor:      "patch.Generation, patch.Base, patch.Revision = s.generation, s.revision, s.revision+1",
			replacement: "patch.Generation, patch.Base, patch.Revision = s.generation, s.revision, s.revision+2",
		}},
	},
}

const pinInline = `facts.References = bindable(looked, cut)
	var pinInline func(ast.Node)
	pinInline = func(n ast.Node) {
		if link, ok := n.(*ast.Link); ok {
			if start := link.Pos(); start >= 0 && start < len(normalized) {
				if rel := bytes.IndexByte(normalized[start:], ']'); rel > 1 {
					label := string(normalized[start+1 : start+rel])
					facts.References = append(facts.References, Reference{Label: label, Start: offsets.Original(start)})
				}
			}
		}
		for child := range n.Children() {
			pinInline(child)
		}
	}
	pinInline(doc)`

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("mutation harness: cannot locate its own source file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func overlayFor(t *testing.T, root, dir string, m mutation) string {
	t.Helper()
	replace := map[string]string{}
	contents := map[string]string{}
	for _, e := range m.edits {
		orig := filepath.Join(root, filepath.FromSlash(e.file))
		src, ok := contents[orig]
		if !ok {
			raw, err := os.ReadFile(orig) //nolint:gosec // G304: path is a fixed repository-relative mutation site
			if err != nil {
				t.Fatalf("%s: read %s: %v", m.name, e.file, err)
			}
			src = string(raw)
		}
		if n := strings.Count(src, e.anchor); n != 1 {
			t.Fatalf("%s: anchor in %s occurs %d times, want exactly 1 (mutation would be a no-op or ambiguous)", m.name, e.file, n)
		}
		replaced := strings.Replace(src, e.anchor, e.replacement, 1)
		contents[orig] = replaced
		mutated := filepath.Join(dir, "tree", filepath.FromSlash(e.file))
		if err := os.MkdirAll(filepath.Dir(mutated), 0o750); err != nil {
			t.Fatalf("%s: mkdir overlay tree: %v", m.name, err)
		}
		if err := os.WriteFile(mutated, []byte(replaced), 0o600); err != nil { //nolint:gosec // G703: mutated path stays under the test temp dir
			t.Fatalf("%s: write mutated %s: %v", m.name, e.file, err)
		}
		replace[orig] = mutated
	}
	parts := make([]string, 0, len(replace))
	for orig, mutated := range replace {
		parts = append(parts, strconv.Quote(orig)+":"+strconv.Quote(mutated))
	}
	slices.Sort(parts)
	data := []byte(`{"Replace":{` + strings.Join(parts, ",") + `}}`)
	path := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("%s: write overlay: %v", m.name, err)
	}
	return path
}

type runner struct{ root, cacheDir string }

func (r runner) goTest(t *testing.T, pkg, test, overlay string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	args := []string{"test", "-count=1", "-run", "^" + test + "$"}
	if overlay != "" {
		args = append(args, "-overlay="+overlay)
	}
	args = append(args, pkg)
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // G204: fixed go test invocation, arguments are harness constants
	cmd.Dir = r.root
	env := slices.Clone(os.Environ())
	env = append(env, "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-mod=readonly")
	if os.Getenv("GOCACHE") == "" {
		env = append(env, "GOCACHE="+r.cacheDir)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runMutation(t *testing.T, r runner, m mutation) {
	t.Helper()
	start := time.Now()
	control, err := r.goTest(t, m.pkg, m.test, "")
	if err != nil {
		t.Fatalf("%s: control run of %s %s failed: %v\n%s", m.name, m.pkg, m.test, err, tail(control))
	}
	dir := t.TempDir()
	overlay := overlayFor(t, r.root, dir, m)
	mutant, err := r.goTest(t, m.pkg, m.test, overlay)
	if err == nil {
		t.Fatalf("%s: mutation survived: %s %s passed under overlay\n%s", m.name, m.pkg, m.test, tail(mutant))
	}
	if !strings.Contains(mutant, m.want) {
		t.Fatalf("%s: mutant failed without the intended signal %q\n%s", m.name, m.want, tail(mutant))
	}
	t.Logf("%-28s site=%s oracle=%s %s want=%q control=pass mutant=fail(%s) elapsed=%s",
		m.name, m.site, m.pkg, m.test, m.want, m.test, time.Since(start).Round(time.Millisecond))
}

func tail(s string) string {
	const maxLines = 40
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func TestProductionMutations(t *testing.T) {
	root := moduleRoot(t)
	r := runner{root: root, cacheDir: t.TempDir()}
	start := time.Now()
	for _, m := range mutations {
		t.Run(m.name, func(t *testing.T) {
			runMutation(t, r, m)
		})
	}
	t.Logf("mutations: %d/%d killed, total %s", len(mutations), len(mutations), time.Since(start).Round(time.Millisecond))
}
