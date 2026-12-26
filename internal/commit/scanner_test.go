package commit_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/work"
)

func TestHTMLClosure(t *testing.T) {
	for _, src := range []string{
		"<script>\n</script\n\n# inside\n</script>",
		"<PRE>\n</pre\n\n# inside\n</PrE>",
		"<style>\n</style\n\n# inside\n</style>",
		"<textarea>\n</textarea\n\n# inside\n</textarea>",
		"<!--\n--\n\n# inside\n-->",
		"<?pi\n?\n\n# inside\n?>",
		"<!DOCTYPE\nhtml\n\n# inside\n>",
		"<![CDATA[\n]]\n\n# inside\n]]>",
		"<div>\n```\n```\n# inside",
		"<x-tag>\n```\n```\n# inside",
	} {
		prefix := src + "\n\n"
		input := prefix + "# outside\n"
		cuts := verify(t, nil, input)
		if len(cuts) != 2 || cuts[0].End != len(prefix) || cuts[0].Proof != commit.Separator || cuts[0].Deferred {
			t.Errorf("%q: %+v", src, cuts)
		}
	}
}

func TestClosure(t *testing.T) {
	for _, src := range []string{"- one\n\n- two", "> quote\nlazy", "    code\n\n    more", "title\n---", "a|b\n---|---\n1|2", "$$\n\nx\n$$", "\\[\n\nx\n\\]"} {
		prefix := src + "\n\n"
		cuts := verify(t, dollars{}, prefix+"after\n")
		if len(cuts) != 2 || cuts[0].End != len(prefix) || cuts[0].Proof != commit.Separator {
			t.Errorf("%q: %+v", src, cuts)
		}
	}
}

func TestLists(t *testing.T) {
	for _, tc := range []struct{ source, held string }{
		{"- a\n- b\n\nafter\n", "- a\n- b\n\n"},
		{"- a\n\n  b\n\nafter\n", "- a\n\n  b\n\n"},
		{"- a\n\n  ```\n  x\n  ```\n\nafter\n", "- a\n\n  ```\n  x\n  ```\n\n"},
		{"- a\n\n  ```\n  x\n\n```\n\nafter\n", "- a\n\n  ```\n  x\n\n"},
		{"- a\n\n ```\n\nx\n ```\n\nafter\n", "- a\n\n"},
		{"1. a\n\n1. b\n\nafter\n", "1. a\n\n1. b\n\n"},
		{"10. a\n\n    b\n\nafter\n", "10. a\n\n    b\n\n"},
		{"1. a\n\n   ```\n\n  ```\n\nafter\n", "1. a\n\n   ```\n\n"},
		{"- a\n```\n```\n\nafter\n", "- a\n```\n```\n"},
		{"> ```\n> x\n\n```\n\nafter\n", "> ```\n> x\n\n"},
		{"> q\nlazy\n\nafter\n", "> q\nlazy\n\n"},
		{"- a\n\n b\n\nafter\n", "- a\n\n"},
		{"    a\n\n  b\n\nafter\n", "    a\n\n"},
	} {
		cuts := verify(t, dollars{}, tc.source)
		if cuts[0].End != len(tc.held) || cuts[0].Proof != commit.Separator && cuts[0].Proof != commit.FenceClose {
			t.Errorf("%q: held %d of %d, want %d: %+v", tc.source, cuts[0].End, len(tc.source), len(tc.held), cuts)
		}
		for _, c := range cuts {
			if c.Deferred || c.Diagnostic != "" {
				t.Errorf("%q: withheld %d: %+v", tc.source, c.End, c)
			}
		}
	}
}

func TestReferenceEvidence(t *testing.T) {
	for _, src := range []string{"[t](dest)", "![t](dest)", "`[t]`", `\[t]`, "- [x] done", "$[t]$", `\([t]\)`} {
		prefix := src + "\n\n"
		cuts := verify(t, nil, prefix+"next\n"+strings.Repeat("a", 128))
		if cuts[0].Through > len(prefix)+5 || cuts[0].End != len(prefix) {
			t.Errorf("%q pinned: %+v", src, cuts[0])
		}
	}
}

func TestDefinitionScope(t *testing.T) {
	for _, src := range []string{"[x]", "[x][]", "[text][X]", "![x]"} {
		prefix := src + "\n\n[x]: /first\n  \"title\"\n\n"
		cuts := verify(t, nil, prefix+"[X]: /second\n\n[x]\n\n")
		if cuts[0].Through != len(prefix) {
			t.Fatalf("%s: title not settled: %+v", src, cuts[0])
		}
		for _, c := range []commit.Cut{cuts[0], cuts[len(cuts)-1]} {
			if len(c.Bindings) == 0 || slices.ContainsFunc(c.Bindings, func(b commit.Binding) bool {
				return b.Definition.Destination != "/first" || b.Definition.Title != "title"
			}) {
				t.Fatalf("%q: %+v", src, c)
			}
		}
	}
}

func TestPendingReferenceInsideParagraph(t *testing.T) {
	const src = "text\n[d]: /u\n\n\n"
	checkSealed(t, src, "")
	checkSealed(t, src+"[d]: /d\n", "/d")
	checkSealed(t, "[d]\n\nt\n", "")
	checkSealed(t, "[d]\n\n[d]:u", "u")
}

func finalSeals(t *testing.T, src string) []seal {
	t.Helper()
	seals := scan(nil, src)
	if len(seals) == 0 {
		t.Fatalf("expected final seals: %+v", seals)
	}
	for i, s := range seals {
		if !s.final {
			t.Fatalf("expected final seals: %+v", seals)
		}
		if i < len(seals)-1 && !s.cut.Deferred {
			t.Fatalf("expected final seals: %+v", seals)
		}
	}
	last := seals[len(seals)-1]
	if last.cut.Deferred || last.cut.End != len(src) {
		t.Fatalf("expected final seals: %+v", seals)
	}
	return seals
}

func checkSealed(t *testing.T, src, destination string) {
	t.Helper()
	verify(t, nil, src)
	seals := finalSeals(t, src)
	var bindings []commit.Binding
	for _, s := range seals {
		bindings = append(bindings, s.cut.Bindings...)
	}
	if destination == "" {
		if len(bindings) != 0 {
			t.Fatalf("unexpected bindings: %+v", seals)
		}
		return
	}
	if len(bindings) != 1 || bindings[0].Definition.Destination != destination || bindings[0].Start != strings.IndexByte(src, '[') {
		t.Fatalf("expected destination %q: %+v", destination, seals)
	}
}

func TestExpiry(t *testing.T) {
	for _, end := range []int{16383, 16384, 16385} {
		const left = "[x]\n\n"
		const right = "\n\n[x]: /url\n  \"title\""
		src := left + strings.Repeat("z", end-len(left+right)) + right + "\n\n"
		cut := verify(t, nil, src)[0]
		if (len(cut.Bindings) == 1) != (end <= 16384) || cut.End != len(left) {
			t.Errorf("end %d: %+v", end, cut)
		}
	}
}

func TestExpiryPreservesListSeparator(t *testing.T) {
	const ref = "[x]\n\n"
	for _, end := range []int{commit.Window - 1, commit.Window, commit.Window + 1} {
		src := ref + "- " + strings.Repeat("a", end-len(ref+"- \n\n")) + "\n\nafterward\n"
		cuts := verify(t, nil, src)
		want := [...]int{len(ref), end, len(src)}
		if len(cuts) != len(want) || cuts[0].Through != commit.Window {
			t.Fatalf("list end %d: expected reference expiry at %d: %+v", end, commit.Window, cuts)
		}
		for i, proof := range [...]commit.Proof{commit.Separator, commit.Separator, commit.EOF} {
			if cuts[i].End != want[i] || cuts[i].Proof != proof || cuts[i].Deferred {
				t.Errorf("expected %s at %d: %+v", proof, want[i], cuts[i])
			}
		}
	}
}

func TestForced(t *testing.T) {
	const open = "````go\n"
	prefix := open + strings.Repeat("a\n", (work.MaxRegionBytes-len(open))/2)
	cuts := verify(t, nil, prefix+"```\n\n[x]\n\n`````\nend")
	if len(cuts) != 3 || cuts[0].Proof != commit.Forced || cuts[0].End != len(prefix) || !cuts[0].Carry.Fence.Split || cuts[1].Proof != commit.FenceClose || cuts[1].Through != cuts[1].End {
		t.Fatalf("opaque carry: %+v", cuts)
	}
	long := string(bytes.Repeat([]byte{'a'}, work.MaxRegionBytes-1)) + "한\n\nnext"
	cuts = verify(t, nil, long)
	if cuts[0].End != work.MaxRegionBytes-1 || !cuts[0].Carry.Literal {
		t.Fatalf("scalar split: %+v", cuts)
	}
}

func TestDisputed(t *testing.T) {
	const prefix = "- a\n\n> q\n\n  ```\n\nx\n  ```\n\n"
	cuts := verify(t, nil, prefix+"after\n")
	if len(cuts) != 2 || cuts[0].Diagnostic != commit.Disagreement || cuts[1].Proof != commit.EOF {
		t.Fatalf("missing hold: %+v", cuts)
	}
	if !cuts[0].Deferred || cuts[1].Deferred || cuts[1].End != len(prefix)+len("after\n") {
		t.Fatalf("early release: %+v", cuts)
	}
}

func TestDefinitionLimit(t *testing.T) {
	var b strings.Builder
	for i := range commit.MaxDefinitions + 1 {
		fmt.Fprintf(&b, "[l%d]: /u%d\n\n", i, i)
	}
	cuts := run(nil, b.String())
	last := cuts[len(cuts)-1]
	if last.Diagnostic != "definition-limit" {
		t.Fatalf("limit not reported: %+v", last)
	}
}
