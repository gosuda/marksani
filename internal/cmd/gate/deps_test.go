package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type file struct{ path, text string }

const manifest = `module github.com/gosuda/marksani

go 1.27.5

require (
	github.com/yuin/goldmark/v2 v2.1.17
	golang.org/x/image v0.1.0
)

replace github.com/yuin/goldmark/v2 => ./deps/goldmark

replace golang.org/x/image => ./deps/image
`

const imageImport = "import _ \"golang.org/x/image\"\n"

func scaffold() []file {
	return []file{
		{"go.mod", manifest},
		{"marksani.go", "package marksani\n\nimport (\n\t_ \"github.com/gosuda/marksani/internal/helper\"\n\t_ \"github.com/yuin/goldmark/v2/text\"\n)\n"},
		{"internal/helper/helper.go", "package helper\n"},
		{"deps/goldmark/go.mod", "module github.com/yuin/goldmark/v2\n\ngo 1.27.5\n"},
		{"deps/goldmark/text/text.go", "package text\n"},
		{"deps/image/go.mod", "module golang.org/x/image\n\ngo 1.27.5\n"},
		{"deps/image/image.go", "package image\n"},
	}
}

func write(t *testing.T, files []file) string {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		full := filepath.Join(root, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(f.text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
}

func TestDependencyGatePasses(t *testing.T) {
	isolate(t)
	dir := write(t, append(scaffold(), file{"math/math_test.go", "package math\n\n" + imageImport}))
	for _, patterns := range [][]string{nil, {"."}, {".", "./internal/helper"}} {
		found, summary, err := dependencyViolations(dir, patterns)
		if err != nil || len(found) != 0 {
			t.Fatalf("patterns %v: found %v, err %v", patterns, found, err)
		}
		if summary != "3 packages beyond the standard library, all internal or goldmark v2" {
			t.Errorf("summary %q does not count goldmark, the root and the helper", summary)
		}
	}
}

func TestDependencyGateCoversTestsOfNamedPackages(t *testing.T) {
	isolate(t)
	dir := write(t, append(scaffold(), file{"internal/helper/helper_test.go", "package helper\n\n" + imageImport}))
	found, _, err := dependencyViolations(dir, []string{"."})
	if err != nil || len(found) != 0 {
		t.Fatalf("the root does not test the helper: found %v, err %v", found, err)
	}
	const want = "golang.org/x/image is outside the allowed dependencies: imported by the tests of github.com/gosuda/marksani/internal/helper"
	found, _, err = dependencyViolations(dir, []string{"./internal/helper"})
	if err != nil || !slices.Equal(found, []string{want}) {
		t.Fatalf("found %v, err %v, want [%s]", found, err, want)
	}
}

func TestDependencyGateRejectsForeignImports(t *testing.T) {
	isolate(t)
	dir := write(t, append(scaffold(),
		file{"external_test.go", "package marksani_test\n\nimport _ \"golang.org/x/image/font\"\n"},
		file{"internal_test.go", "package marksani\n\n" + imageImport},
		file{"deps/image/font/font.go", "package font\n\nimport _ \"golang.org/x/image/math/fixed\"\n"},
		file{"deps/image/math/fixed/fixed.go", "package fixed\n"},
		file{"internal/helper/helper.go", "package helper\n\n" + imageImport},
		file{"diagram/diagram.go", "package diagram\n"},
		file{"diagram.go", "package marksani\n\nimport _ \"github.com/gosuda/marksani/diagram\"\n"},
	))
	want := []string{
		"github.com/gosuda/marksani/diagram is outside the allowed dependencies: imported by github.com/gosuda/marksani",
		"golang.org/x/image is outside the allowed dependencies: imported by github.com/gosuda/marksani/internal/helper, the tests of github.com/gosuda/marksani",
		"golang.org/x/image/font is outside the allowed dependencies: imported by the tests of github.com/gosuda/marksani",
	}
	found, _, err := dependencyViolations(dir, nil)
	slices.Sort(found)
	if err != nil || !slices.Equal(found, want) {
		t.Fatalf("found %v, err %v, want %v", found, err, want)
	}
}

func TestDependencyGateNamesTheModule(t *testing.T) {
	isolate(t)
	files := append(scaffold(), file{"external_test.go", "package marksani_test\n"})
	for i := range files {
		files[i].text = strings.ReplaceAll(files[i].text, "gosuda/marksani", "gosuda/other")
	}
	found, _, err := dependencyViolations(write(t, files), nil)
	want := "go.mod declares module github.com/gosuda/other, want github.com/gosuda/marksani"
	if err != nil || !slices.Contains(found, want) {
		t.Fatalf("found %v, err %v, want %q among them", found, err, want)
	}
}

func TestDependencyGateKeepsGoModReadonly(t *testing.T) {
	isolate(t)
	dir := write(t, append(scaffold(), file{"missing.go", "package marksani\n\nimport _ \"example.org/missing\"\n"}))
	before, err := fs.ReadFile(os.DirFS(dir), "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	found, _, err := dependencyViolations(dir, nil)
	if err == nil || !strings.Contains(err.Error(), "import lookup disabled by -mod=readonly") {
		t.Fatalf("expected the go command to refuse resolving an import, found %v, err %v", found, err)
	}
	after, err := fs.ReadFile(os.DirFS(dir), "go.mod")
	if err != nil || string(after) != string(before) {
		t.Fatalf("go.mod changed: %q, err %v", after, err)
	}
}

func TestImportedPackages(t *testing.T) {
	out := "github.com/gosuda/marksani|github.com/yuin/goldmark/v2/text||a b|\n" +
		"|github.com/gosuda/marksani||c|t\n" +
		"|github.com/gosuda/marksani [github.com/gosuda/marksani.test]|github.com/gosuda/marksani|c t|t\n" +
		"|github.com/gosuda/marksani_test [github.com/gosuda/marksani.test]|github.com/gosuda/marksani|x|\n"
	pkgs, actual, err := importedPackages(out)
	if err != nil || actual != "github.com/gosuda/marksani" || len(pkgs) != 4 {
		t.Fatalf("packages %+v, module %q, err %v", pkgs, actual, err)
	}
	want := []imported{
		{"github.com/yuin/goldmark/v2/text", "", []string{"a", "b"}, nil},
		{"github.com/gosuda/marksani", "", []string{"c"}, []string{"t"}},
		{"github.com/gosuda/marksani", "github.com/gosuda/marksani", []string{"c", "t"}, []string{"t"}},
		{"github.com/gosuda/marksani_test", "github.com/gosuda/marksani", []string{"x"}, nil},
	}
	if !slices.EqualFunc(pkgs, want, sameImported) {
		t.Errorf("packages %+v, want %+v", pkgs, want)
	}
	if !slices.Equal(pkgs[2].reaches(), []string{"t"}) || !slices.Equal(pkgs[3].reaches(), []string{"x"}) {
		t.Errorf("test variants reach %v and %v, want [t] and [x]", pkgs[2].reaches(), pkgs[3].reaches())
	}
	if _, _, bad := importedPackages("github.com/gosuda/marksani|broken\n"); bad == nil {
		t.Error("accepted a line without five fields")
	}
	if _, _, bad := importedPackages("|github.com/gosuda/marksani||c|t\n"); bad == nil {
		t.Error("accepted a listing without a package of the module")
	}
}

func sameImported(a, b imported) bool {
	return a.path == b.path && a.variant == b.variant && slices.Equal(a.imports, b.imports) && slices.Equal(a.tests, b.tests)
}
