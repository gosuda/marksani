package boundary

import (
	"bytes"
	"strings"
	"testing"
)

type rule func(t *lines, line string) bool

type lines struct {
	buf     []byte
	scanned int
	through int
	after   rule
}

func (t *lines) Feed(p []byte) ([]int, error) {
	t.buf = append(t.buf, p...)
	var cuts []int
	for {
		i := bytes.IndexByte(t.buf[t.scanned:], '\n')
		if i < 0 {
			return cuts, nil
		}
		end := t.scanned + i + 1
		line := strings.TrimSuffix(string(t.buf[t.scanned:end-1]), "\r")
		t.scanned = end
		if t.after(t, line) && end > t.through {
			t.through = end
			cuts = append(cuts, end)
		}
	}
}

func (t *lines) Finish() ([]int, error) {
	if t.through < len(t.buf) {
		t.through = len(t.buf)
		return []int{t.through}, nil
	}
	return nil, nil
}

func atBlank(line string) bool { return strings.TrimSpace(line) == "" }

type injected struct {
	Candidate
	reason    string
	signature string
}

func toyLine(name string, after rule) Candidate {
	return Candidate{Name: name, New: func() Scanner { return &lines{after: after} }}
}

func toyState(name string, start func() rule) Candidate {
	return Candidate{Name: name, New: func() Scanner { return &lines{after: start()} }}
}

func blankInHTML() rule {
	open := false
	return func(_ *lines, line string) bool {
		if open && atBlank(line) {
			open = false
			return true
		}
		open = strings.HasPrefix(line, "<")
		return false
	}
}

func blankInList() rule {
	item := false
	return func(_ *lines, line string) bool {
		if atBlank(line) && item {
			item = false
			return true
		}
		item = strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "1. ")
		return false
	}
}

func shorterFenceCloses() rule {
	depth := 0
	return func(_ *lines, line string) bool {
		if strings.Trim(line, "`") != "" || line == "" {
			return false
		}
		if depth == 0 {
			depth = len(line)
			return false
		}
		depth = 0
		return true
	}
}

func closedBracketAsLink() rule {
	closed := false
	return func(_ *lines, line string) bool {
		if atBlank(line) && closed {
			closed = false
			return true
		}
		closed = strings.Contains(line, "]")
		return false
	}
}

func refutedBy(name, reason, signature string, c Candidate) injected {
	return injected{Candidate: c, reason: reason, signature: signature}
}

func injectedScanners() []injected {
	return []injected{
		refutedBy("commits on any blank", reasonCross, "item code after blank",
			toyLine("commits on any blank", func(_ *lines, line string) bool { return atBlank(line) })),
		refutedBy("commits after a paragraph line", reasonCross, "setext dash",
			toyLine("commits after a paragraph line", func(_ *lines, line string) bool {
				return line != "" && line[0] >= 'a' && line[0] <= 'z'
			})),
		refutedBy("commits at a blank line inside an HTML block", reasonCross, "comment end",
			toyState("commits at a blank line inside an HTML block", blankInHTML)),
		refutedBy("commits after a definition line", reasonDefCross, "title",
			toyLine("commits after a definition line", func(_ *lines, line string) bool {
				return strings.HasPrefix(line, "[") && strings.Contains(line, "]:")
			})),
		refutedBy("commits at a blank line inside a list", reasonCross, "item text after blank",
			toyState("commits at a blank line inside a list", blankInList)),
		refutedBy("commits after a container line", reasonCross, "quote",
			toyLine("commits after a container line", func(_ *lines, line string) bool {
				return strings.HasPrefix(line, "> ") || strings.HasPrefix(line, "- ")
			})),
		refutedBy("commits after a delimiter row", reasonCross, "table row",
			toyLine("commits after a delimiter row", func(_ *lines, line string) bool {
				return strings.Contains(line, "---") && strings.Contains(line, "|")
			})),
		refutedBy("closes a fence with a shorter run", reasonCross, "long fence",
			toyState("closes a fence with a shorter run", shorterFenceCloses)),
		refutedBy("reads a closed bracket as a finished link", reasonChanged, "definition of a on the next line",
			toyState("reads a closed bracket as a finished link", closedBracketAsLink)),
		refutedBy("counts a feed as EOF", reasonCross, restName,
			Candidate{Name: "counts a feed as EOF", New: func() Scanner { return &feedEnd{} }}),
		{Candidate{Name: "commits right after a carriage return", New: func() Scanner { return &carriage{} }}, reasonCR, ""},
		{Candidate{Name: "leaves the last bytes unsealed", New: func() Scanner { return &unsealed{} }}, reasonUnsealed, ""},
		{Candidate{Name: "reports a cut beyond the fed bytes", New: func() Scanner { return &beyond{} }}, reasonOutside, ""},
	}
}

type feedEnd struct{ seen, through int }

func (f *feedEnd) Feed(p []byte) ([]int, error) {
	f.seen += len(p)
	if len(p) == 0 || p[len(p)-1] != '\n' {
		return nil, nil
	}
	f.through = f.seen
	return []int{f.seen}, nil
}

func (f *feedEnd) Finish() ([]int, error) {
	if f.through == f.seen {
		return nil, nil
	}
	return []int{f.seen}, nil
}

type carriage struct{ seen, through int }

func (c *carriage) Feed(p []byte) ([]int, error) {
	c.seen += len(p)
	if len(p) > 0 && p[len(p)-1] == '\r' && c.seen > c.through {
		c.through = c.seen
		return []int{c.seen}, nil
	}
	return nil, nil
}

func (c *carriage) Finish() ([]int, error) {
	if c.through == c.seen {
		return nil, nil
	}
	return []int{c.seen}, nil
}

type unsealed struct{}

func (unsealed) Feed([]byte) ([]int, error) { return nil, nil }
func (unsealed) Finish() ([]int, error)     { return nil, nil }

type beyond struct{ seen int }

func (b *beyond) Feed(p []byte) ([]int, error) {
	b.seen += len(p)
	return []int{b.seen + 1}, nil
}

func (b *beyond) Finish() ([]int, error) { return nil, nil }

func TestInjectedScannersAreCaught(t *testing.T) {
	o := New(0)
	for _, wrong := range injectedScanners() {
		t.Run(wrong.Name, func(t *testing.T) {
			t.Parallel()
			saved := minimized[wrong.Name]
			if o.Replay(wrong.New, saved) == nil {
				t.Fatalf("the saved failure does not replay: %#v", saved)
			}
			fresh := caughtWitness(t, o, wrong)
			if !sameFailure(fresh, saved) {
				t.Errorf("now minimized to %#v, saved %#v", fresh, saved)
			}
			if len(saved.Source) > 24 {
				t.Errorf("counterexample is %d bytes long, want at most 24: %#v", len(saved.Source), saved)
			}
		})
	}
}

func sameFailure(a, b Witness) bool {
	return bytes.Equal(a.Source, b.Source) && bytes.Equal(a.Split, b.Split) &&
		a.Seen == b.Seen && a.Cut == b.Cut && a.Reason == b.Reason && a.Suffix == b.Suffix
}

func (i injected) refutedBySignature(o *Oracle, w Witness) *Witness {
	if w.Reason != i.reason {
		return nil
	}
	if i.signature == "" {
		return &w
	}
	one := o.family(w.Source[:w.Seen], i.signature)
	if i.signature == restName {
		one = []suffix{{restName, w.Source[w.Seen:]}}
	}
	if one[0].Name != i.signature {
		return nil
	}
	return o.lookahead(w.Source[:w.Seen], one).refute(w.Cut)
}

func caughtWitness(t *testing.T, o *Oracle, wrong injected) Witness {
	t.Helper()
	for _, group := range toyGroups() {
		failures := o.Check(wrong.New, group, CheckOptions{Adversarial: true}).Failures
		for _, failure := range failures {
			if w := wrong.refutedBySignature(o, failure); w != nil {
				w.Source, w.Split = failure.Source, failure.Split
				return shrunkWitness(t, o, wrong, *w)
			}
		}
	}
	t.Fatal("no session catches the mistake")
	return Witness{}
}

func shrunkWitness(t *testing.T, o *Oracle, wrong injected, w Witness) Witness {
	t.Helper()
	shrunk, err := Shrink(o, wrong.New, w)
	switch {
	case err != nil:
		t.Fatalf("shrink %#v: %v", w, err)
	case shrunk.Reason != w.Reason || shrunk.Suffix != w.Suffix:
		t.Fatalf("shrunk witness no longer shows the mistake: %#v", shrunk)
	}
	return shrunk
}

func toyGroups() [][]Session {
	var groups [][]Session
	for _, c := range HardCases() {
		groups = append(groups, Sessions(Document{Name: c.Name, Lines: strings.Split(strings.TrimSuffix(c.Source, "\n"), "\n")}, LF))
	}
	for d := range Sequences(2, Templates()) {
		groups = append(groups, Sessions(d, LF))
	}
	return groups
}

var minimized = map[string]Witness{
	"commits on any blank": {
		Source: []byte("    e\n\n\n"), Seen: 8, Cut: 7, Reason: reasonCross, Suffix: "item code after blank",
	},
	"commits after a paragraph line": {
		Source: []byte("e\n-"), Seen: 3, Cut: 2, Reason: reasonCross, Suffix: "setext dash",
	},
	"commits at a blank line inside an HTML block": {
		Source: []byte("<!--\n\n "), Seen: 7, Cut: 6, Reason: reasonCross, Suffix: "comment end",
	},
	"commits after a definition line": {
		Source: []byte("[a]:\n\n"), Split: []byte("\x01"), Seen: 5, Cut: 5, Reason: reasonDefCross, Suffix: "title",
	},
	"commits at a blank line inside a list": {
		Source: []byte("- a\n\n "), Seen: 6, Cut: 5, Reason: reasonCross, Suffix: "item text after blank",
	},
	"commits after a container line": {
		Source: []byte("- a\nb"), Seen: 5, Cut: 4, Reason: reasonCross, Suffix: "quote",
	},
	"commits after a delimiter row": {
		Source: []byte("---|\n|"), Seen: 6, Cut: 5, Reason: reasonCross, Suffix: "table row",
	},
	"closes a fence with a shorter run": {
		Source: []byte("`\n```\n`"), Seen: 7, Cut: 6, Reason: reasonCross, Suffix: "long fence",
	},
	"reads a closed bracket as a finished link": {
		Source: []byte("[a]\n\n\n"), Seen: 6, Cut: 5, Reason: reasonChanged, Suffix: "definition of a on the next line",
	},
	"counts a feed as EOF": {
		Source: []byte("e\n-"), Split: []byte("\x01"), Seen: 2, Cut: 2, Reason: reasonCross, Suffix: restName,
	},
	"commits right after a carriage return": {
		Source: []byte("\r\n"), Split: []byte("\x01"), Seen: 1, Cut: 1, Reason: reasonCR, Suffix: seenName,
	},
	"leaves the last bytes unsealed": {
		Source: []byte("\n"), Seen: 1, Cut: 0, Reason: reasonUnsealed,
	},
	"reports a cut beyond the fed bytes": {
		Seen: 0, Cut: 1, Reason: reasonOutside,
	},
}
