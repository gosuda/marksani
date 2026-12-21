package main

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/corpus"
)

const (
	commonURL = "https://example.org/common"
	gfmURL    = "https://example.org/gfm"
)

func sourceFiles(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	notice := commonURL + "\n" + strings.Repeat("a", 64) + "\n" + gfmURL + "\n" + strings.Repeat("b", 64) + "\n"
	for name, text := range map[string]string{
		"NOTICE": notice, "commonmark.jsonl": "old common", "gfm.jsonl": "old gfm",
	} {
		if err := root.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func fetchFixture(url, digest string) ([]byte, error) {
	switch {
	case url == commonURL && digest == strings.Repeat("a", 64):
		return []byte(`[{"example":1,"markdown":"A","html":"<p>A</p>"}]`), nil
	case url == gfmURL && digest == strings.Repeat("b", 64):
		fence := strings.Repeat("`", 32)
		return []byte("\n" + fence + " example strikethrough\n~~B~~\n.\n<p><del>B</del></p>\n" + fence + "\n"), nil
	default:
		return nil, errors.New("unexpected input pin")
	}
}

func checkFile(t *testing.T, root *os.Root, name, want string) {
	t.Helper()
	if data, err := root.ReadFile(name); err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v, want %q", name, data, err, want)
	}
}

func TestSecondInputFailure(t *testing.T) {
	for _, failure := range []string{"fetch", "empty family", "invalid answer"} {
		t.Run(failure, func(t *testing.T) {
			root := sourceFiles(t)
			err := regenerate(root.Name(), failedSecondInput(failure))
			if err == nil {
				t.Fatal("accepted invalid second input")
			}
			checkFile(t, root, "commonmark.jsonl", "old common")
			checkFile(t, root, "gfm.jsonl", "old gfm")
			if _, err := root.Stat(staging); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("staging directory: %v", err)
			}
		})
	}
}

func TestSecondRenameFailure(t *testing.T) {
	root := sourceFiles(t)
	if err := root.Remove("gfm.jsonl"); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir("gfm.jsonl", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := regenerate(root.Name(), fetchFixture); err == nil {
		t.Fatal("replaced a directory with a file")
	}
	checkFile(t, root, "commonmark.jsonl", "old common")
	if err := root.Remove("gfm.jsonl"); err != nil {
		t.Fatal(err)
	}
	if err := regenerate(root.Name(), fetchFixture); err != nil {
		t.Fatal(err)
	}
}

func TestRepeatRegeneration(t *testing.T) {
	root := sourceFiles(t)
	if err := regenerate(root.Name(), fetchFixture); err != nil {
		t.Fatal(err)
	}
	rows, err := corpus.Load(root.FS())
	if err != nil || len(rows) != 2 || rows[0].Markdown != "A" || rows[1].Markdown != "~~B~~\n" {
		t.Fatalf("regenerated rows = %+v, %v", rows, err)
	}
	previous := make(map[string]string)
	for _, name := range []string{"commonmark.jsonl", "gfm.jsonl", "NOTICE"} {
		data, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = string(data)
	}
	if err := regenerate(root.Name(), fetchFixture); err != nil {
		t.Fatal(err)
	}
	for name, want := range previous {
		checkFile(t, root, name, want)
	}
}

func failedSecondInput(failure string) fetchInput {
	return func(url, digest string) ([]byte, error) {
		if url != gfmURL {
			return fetchFixture(url, digest)
		}
		switch failure {
		case "fetch":
			return nil, errors.New("second download failed")
		case "empty family":
			return nil, nil
		default:
			return []byte("\n" + strings.Repeat("`", 32) + " example table\nx\n.\n<bad>"), nil
		}
	}
}
