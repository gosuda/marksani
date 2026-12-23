package main

import (
	"slices"
	"testing"
)

const clean = "module github.com/gosuda/marksani\n\ngo 1.27.5\n"

func replaceTree() []file {
	return []file{
		{"go.mod", clean},
		{"diagram/d2/go.mod", "module github.com/gosuda/marksani/diagram/d2\n\ngo 1.27.5\n"},
		{"diagram/mermaid/go.mod", "module github.com/gosuda/marksani/diagram/mermaid\n\ngo 1.27.5\n\nrequire github.com/gosuda/elegant-mermaid v0.1.0\n"},
		{"diagram/mermaid/internal/demo/go.mod", clean},
		{".worktrees/x/go.mod", manifest},
		{"vendor/y/go.mod", manifest},
		{"_z/go.mod", manifest},
		{"internal/cmd/gate/testdata/fixture/go.mod", manifest},
	}
}

func TestReplaceGatePasses(t *testing.T) {
	isolate(t)
	found, summary, err := moduleViolations(write(t, replaceTree()), nil)
	const want = "4 modules declare no replace directive"
	if err != nil || len(found) != 0 || summary != want {
		t.Fatalf("found %v, summary %q, err %v, want no violation and %q", found, summary, err, want)
	}
	if extra, _, bad := moduleViolations(write(t, replaceTree()), []string{"."}); bad == nil || len(extra) != 0 {
		t.Fatalf("accepted a package argument: found %v, err %v", extra, bad)
	}
	if _, _, bad := moduleViolations(write(t, []file{{"README.md", "not a module\n"}}), nil); bad == nil {
		t.Error("accepted a directory without go.mod")
	}
}

func TestReplaceGateRejectsReplacements(t *testing.T) {
	isolate(t)
	dir := write(t, append(replaceTree(),
		file{"go.mod", clean + "\nrequire golang.org/x/image v0.1.0\n\nreplace golang.org/x/image v0.1.0 => golang.org/x/image v0.2.0\n"},
		file{"diagram/mermaid/go.mod", "module github.com/gosuda/marksani/diagram/mermaid\n\ngo 1.27.5\n\nreplace github.com/gosuda/elegant-mermaid v0.1.0 => ../engine\n"},
		file{"diagram/mermaid/internal/demo/go.mod", manifest},
	))
	want := []string{
		"diagram/mermaid/go.mod replaces github.com/gosuda/elegant-mermaid@v0.1.0 with ../engine",
		"diagram/mermaid/internal/demo/go.mod replaces github.com/yuin/goldmark/v2 with ./deps/goldmark",
		"diagram/mermaid/internal/demo/go.mod replaces golang.org/x/image with ./deps/image",
		"go.mod replaces golang.org/x/image@v0.1.0 with golang.org/x/image@v0.2.0",
	}
	found, summary, err := moduleViolations(dir, nil)
	slices.Sort(found)
	if err != nil || !slices.Equal(found, want) {
		t.Fatalf("found %v, err %v, want %v", found, err, want)
	}
	if summary != "" {
		t.Errorf("summary %q accompanies violations", summary)
	}
	if _, _, bad := moduleViolations(write(t, []file{{"go.mod", clean}, {"broken/go.mod", "not a manifest\n"}}), nil); bad == nil {
		t.Error("accepted an unreadable go.mod")
	}
}
