package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const (
	corpusNotice = "commonmark.jsonl: CommonMark Specification 0.31.2\nCopyright John MacFarlane and contributors. CC-BY-SA-4.0. See LICENSES/CC-BY-SA-4.0.txt.\n\ncjk.jsonl is an original example under Apache-2.0 (../../../LICENSE).\n"
	inlineNotice = "width.go contains merged ranges. See LICENSE-Unicode.\n\ngoldmark v2.1.17, MIT. See LICENSE-Goldmark.\n"
	fontEntry    = "Fake.ttf: a test face\nCopyright Nobody. OFL-1.1. See LICENSES/OFL-1.1.txt.\n"
	rootNotice   = "Marksani\n\nSee testdata/corpus/NOTICE and internal/inline/NOTICE.\n"
)

func repository(t *testing.T) []file {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	apache, err := fs.ReadFile(os.DirFS(root), "LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	return []file{
		{"go.mod", manifest},
		{"marksani.go", "package marksani\n"},
		{"LICENSE", string(apache)},
		{"NOTICE", rootNotice},
		{"testdata/corpus/cjk.jsonl", "{}\n"},
		{"testdata/corpus/commonmark.jsonl", "{}\n"},
		{"testdata/corpus/NOTICE", corpusNotice},
		{"testdata/corpus/LICENSES/CC-BY-SA-4.0.txt", "Creative Commons Attribution-ShareAlike 4.0\n"},
		{"internal/inline/inline.go", "package inline\n"},
		{"internal/inline/license.go", "package inline\n"},
		{"internal/inline/notice.go", "package inline\n"},
		{"internal/inline/NOTICE", inlineNotice},
		{"internal/inline/LICENSE-Goldmark", "MIT License\n"},
		{"internal/inline/LICENSE-Unicode", "UNICODE LICENSE V3\n"},
		{".github/workflows/check.yml", "on: push\n"},
		{"diagram/d2/go.mod", "module github.com/gosuda/marksani/diagram/d2\n"},
		{"diagram/d2/unlicensed.jsonl", "{}\n"},
		{"vendor/x/y.jsonl", "{}\n"},
		{".git/lost.jsonl", "{}\n"},
		{".hg_archival.txt", "{}\n"},
	}
}

const entryRule = ": a paragraph naming the file, its maker and one of Apache-2.0, CC-BY-SA-4.0, OFL-1.1"

func noEntry(name, notice string) string {
	return name + " has no entry in " + notice + entryRule
}

func TestLicenceScan(t *testing.T) {
	for _, tc := range []struct {
		name   string
		add    []file
		remove string
		want   []string
	}{
		{"clean", nil, "", nil},
		{"missing manifest", nil, "go.mod", []string{"go.mod is missing from the module zip"}},
		{"missing licence", nil, "LICENSE", []string{"LICENSE is missing from the module zip"}},
		{"other licence text", []file{{"LICENSE", "MIT License\n"}}, "", []string{"LICENSE is not the Apache License 2.0 text"}},
		{"missing notice", nil, "NOTICE", []string{
			"NOTICE does not mention internal/inline/NOTICE",
			"NOTICE does not mention testdata/corpus/NOTICE",
			"NOTICE is missing from the module zip",
		}},
		{
			"corpus file without an entry",
			[]file{{"testdata/corpus/extra.jsonl", "{}\n"}},
			"",
			[]string{noEntry("testdata/corpus/extra.jsonl", "testdata/corpus/NOTICE")},
		},
		{
			"corpus entry without a maker",
			[]file{{
				"testdata/corpus/NOTICE",
				"commonmark.jsonl: CommonMark Specification 0.31.2\nCC-BY-SA-4.0. See LICENSES/CC-BY-SA-4.0.txt.\n\ncjk.jsonl is an original example under Apache-2.0.\n",
			}},
			"",
			[]string{noEntry("testdata/corpus/commonmark.jsonl", "testdata/corpus/NOTICE")},
		},
		{
			"corpus entry with an unknown licence",
			[]file{
				{"testdata/corpus/extra.jsonl", "{}\n"},
				{"testdata/corpus/LICENSES/CC-BY-4.0.txt", "Creative Commons Attribution 4.0\n"},
				{"testdata/corpus/NOTICE", corpusNotice + "\nextra.jsonl: more examples\nCopyright Nobody. CC-BY-4.0. See LICENSES/CC-BY-4.0.txt.\n"},
			},
			"",
			[]string{noEntry("testdata/corpus/extra.jsonl", "testdata/corpus/NOTICE")},
		},
		{
			"separately licensed corpus without its text",
			[]file{
				{"testdata/figures/nodes.jsonl", "{}\n"},
				{"testdata/figures/NOTICE", "nodes.jsonl: examples\nCopyright Nobody. CC-BY-SA-4.0.\n"},
				{"NOTICE", rootNotice + "See testdata/figures/NOTICE.\n"},
			},
			"",
			[]string{"testdata/figures/nodes.jsonl has no licence text at testdata/figures/LICENSES/CC-BY-SA-4.0.txt"},
		},
		{
			"font under another licence outside testdata",
			[]file{
				{"math/math.go", "package math\n"},
				{"math/Fake.ttf", "font"},
				{"math/NOTICE", fontEntry},
				{"math/LICENSES/OFL-1.1.txt", "SIL Open Font License 1.1\n"},
			},
			"",
			[]string{
				"NOTICE does not mention math/NOTICE",
				"math/Fake.ttf is under OFL-1.1 outside testdata",
				"math/LICENSES/OFL-1.1.txt is a licence file outside testdata and the declared third-party notices",
			},
		},
		{
			"font without any notice",
			[]file{{"testdata/fonts/Fake.ttf", "font"}},
			"",
			[]string{noEntry("testdata/fonts/Fake.ttf", "NOTICE")},
		},
		{
			"font entry without its text",
			[]file{
				{"testdata/fonts/Fake.ttf", "font"},
				{"testdata/fonts/NOTICE", fontEntry},
				{"NOTICE", rootNotice + "See testdata/fonts/NOTICE.\n"},
			},
			"",
			[]string{"testdata/fonts/Fake.ttf has no licence text at testdata/fonts/LICENSES/OFL-1.1.txt"},
		},
		{"licensed font", []file{
			{"testdata/fonts/Fake.ttf", "font"},
			{"testdata/fonts/NOTICE", fontEntry},
			{"testdata/fonts/LICENSES/OFL-1.1.txt", "SIL Open Font License 1.1\n"},
			{"NOTICE", rootNotice + "See testdata/fonts/NOTICE.\n"},
		}, "", nil},
		{
			"licence file outside testdata",
			[]file{{"math/LICENSE-OFL.txt", "SIL Open Font License 1.1\n"}},
			"",
			[]string{"math/LICENSE-OFL.txt is a licence file outside testdata and the declared third-party notices"},
		},
		{
			"notice missing from the root notice",
			[]file{{"testdata/figures/NOTICE", "notes\n"}},
			"",
			[]string{"NOTICE does not mention testdata/figures/NOTICE"},
		},
		{
			"licence text missing from its notice",
			[]file{{"testdata/corpus/LICENSES/MIT.txt", "MIT License\n"}},
			"",
			[]string{"testdata/corpus/LICENSES/MIT.txt is not named in testdata/corpus/NOTICE"},
		},
		{
			"corpus file in a hidden directory",
			[]file{{".github/lost.jsonl", "{}\n"}},
			"",
			[]string{noEntry(".github/lost.jsonl", "NOTICE")},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := write(t, append(repository(t), tc.add...))
			if tc.remove != "" {
				if err := os.Remove(filepath.Join(dir, filepath.FromSlash(tc.remove))); err != nil {
					t.Fatal(err)
				}
			}
			found, _, err := scan(dir)
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(found)
			if !slices.Equal(found, tc.want) {
				t.Fatalf("found %v, want %v", found, tc.want)
			}
		})
	}
}

func TestLicenceScanSummary(t *testing.T) {
	_, summary, err := scan(write(t, repository(t)))
	const want = "15 files in the module zip, 2 importable packages under Apache-2.0, 1 separate licence texts under testdata"
	if err != nil || summary != want {
		t.Fatalf("summary %q, err %v, want %q", summary, err, want)
	}
}

func TestLicenceGateCoversNestedModules(t *testing.T) {
	dir := write(t, repository(t))
	found, _, err := licenseViolations(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"diagram/d2: LICENSE is missing from the module zip",
		"diagram/d2: " + noEntry("unlicensed.jsonl", "NOTICE"),
	} {
		if !slices.Contains(found, want) {
			t.Errorf("found %v, want %q among them", found, want)
		}
	}

	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	apache, err := fs.ReadFile(os.DirFS(root), "LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	notice := "Marksani diagram adapters\nCopyright 2026 metaphoric-dev from Gosuda Labs\n\nunlicensed.jsonl is an original example under Apache-2.0.\n"
	dir = write(t, append(repository(t),
		file{"diagram/d2/LICENSE", string(apache)},
		file{"diagram/d2/NOTICE", notice},
	))
	found, _, err = licenseViolations(dir, nil)
	if err != nil || len(found) != 0 {
		t.Fatalf("licensed nested module: found %v, err %v", found, err)
	}
}

func TestModuleFilesOmitLinks(t *testing.T) {
	dir := write(t, repository(t))
	link := filepath.Join(dir, "testdata", "corpus", "link.jsonl")
	if err := os.Symlink(filepath.Join(dir, "testdata", "corpus", "cjk.jsonl"), link); err != nil {
		t.Skipf("this system does not create symbolic links: %v", err)
	}
	files, err := moduleFiles(dir)
	if err != nil || slices.Contains(files, "testdata/corpus/link.jsonl") {
		t.Fatalf("module files %v, err %v", files, err)
	}
}

func TestMentionsWholeNamesOnly(t *testing.T) {
	for _, tc := range []struct {
		text, name string
		want       bool
	}{
		{"commonmark.jsonl: CommonMark", "commonmark.jsonl", true},
		{"(commonmark.jsonl)", "commonmark.jsonl", true},
		{"see 공commonmark.jsonl", "commonmark.jsonl", false},
		{"see xcommonmark.jsonl", "commonmark.jsonl", false},
		{"see commonmark.jsonl.bak", "commonmark.jsonl", false},
		{"contributors. CC-BY-SA-4.0.", "CC-BY-SA-4.0", true},
		{"under CC-BY-SA-4.0 and", "CC-BY-SA-4.0", true},
		{"CC-BY-SA-4.0.1", "CC-BY-SA-4.0", false},
		{"See LICENSES/CC-BY-SA-4.0.txt.", "CC-BY-SA-4.0.txt", true},
		{"under Apache-2.0 (../../LICENSE).", "Apache-2.0", true},
		{"NotApache-2.0", "Apache-2.0", false},
		{"OFL-1.10", "OFL-1.1", false},
		{"OFL-1.1,", "OFL-1.1", true},
		{"", "OFL-1.1", false},
	} {
		if got := mentions(tc.text, tc.name); got != tc.want {
			t.Errorf("mentions(%q, %q) = %t", tc.text, tc.name, got)
		}
	}
}

func TestParagraphs(t *testing.T) {
	const text = "first\r\nline\r\n \r\nsecond\n\nthird\n\n"
	want := []string{"first\r\nline\r\n", "second\n", "third\n"}
	if got := paragraphs(text); !slices.Equal(got, want) {
		t.Fatalf("paragraphs %q, want %q", got, want)
	}
	if got := paragraphs("no break\n"); !slices.Equal(got, []string{"no break\n"}) {
		t.Fatalf("paragraphs %q", got)
	}
	if got := paragraphs(" \n\n"); len(got) != 0 {
		t.Fatalf("blank text gave paragraphs %q", got)
	}
}
