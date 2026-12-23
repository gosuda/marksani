package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const apache = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"

var requiredNotices = []string{
	"internal/inline/NOTICE",
	"internal/inline/LICENSE-Goldmark",
	"internal/inline/LICENSE-Unicode",
}

var licences = []string{"Apache-2.0", "CC-BY-SA-4.0", "OFL-1.1"}

var dataExtensions = []string{".jsonl", ".ttf", ".otf", ".ttc", ".woff", ".woff2"}

type tree struct {
	fsys  fs.FS
	files []string
	texts map[string]string
}

func scan(dir string) ([]string, string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	files, err := moduleFiles(root)
	if err != nil {
		return nil, "", err
	}
	t := tree{fsys: os.DirFS(root), files: files}
	if t.texts, err = licenceTexts(t.fsys, files); err != nil {
		return nil, "", err
	}
	var found []string
	for _, rule := range []func() []string{t.root, t.placement, t.entries} {
		found = append(found, rule()...)
	}
	if len(found) > 0 {
		return found, "", nil
	}
	summary := fmt.Sprintf("%d files in the module zip, %d importable packages under Apache-2.0, %d separate licence texts under testdata",
		len(files), t.importable(), t.separateTexts())
	return nil, summary, nil
}

func moduleFiles(dir string) ([]string, error) {
	var files []string
	err := walk(dir, "", &files)
	slices.Sort(files)
	return files, err
}

func walk(dir, prefix string, files *[]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if prefix != "" && hasGoMod(entries) {
		return nil
	}
	for _, entry := range entries {
		if omitted(entry, prefix == "") {
			continue
		}
		if !entry.IsDir() {
			if entry.Type().IsRegular() {
				*files = append(*files, prefix+entry.Name())
			}
			continue
		}
		if nested := walk(filepath.Join(dir, entry.Name()), prefix+entry.Name()+"/", files); nested != nil {
			return nested
		}
	}
	return nil
}

func omitted(entry os.DirEntry, root bool) bool {
	name := entry.Name()
	if name == ".git" {
		return true
	}
	if entry.IsDir() {
		return name == "vendor"
	}
	return root && name == ".hg_archival.txt"
}

func hasGoMod(entries []os.DirEntry) bool {
	return slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return strings.EqualFold(entry.Name(), "go.mod") && entry.Type().IsRegular()
	})
}

func licenceTexts(fsys fs.FS, files []string) (map[string]string, error) {
	texts := make(map[string]string)
	for _, name := range files {
		if !isLicenceFile(name) && !isNotice(name) {
			continue
		}
		text, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		texts[name] = string(text)
	}
	return texts, nil
}

func isNotice(name string) bool {
	return document(name, "notice")
}

func isLicenceFile(name string) bool {
	if document(name, "license") || document(name, "licence") {
		return true
	}
	return slices.ContainsFunc(strings.Split(name, "/"), func(element string) bool {
		return strings.EqualFold(element, "licenses")
	})
}

func document(name, prefix string) bool {
	base := strings.ToLower(path.Base(name))
	return !strings.HasSuffix(base, ".go") && named(base, prefix)
}

func named(name, prefix string) bool {
	rest, found := strings.CutPrefix(name, prefix)
	return found && (rest == "" || strings.ContainsRune(".-_", rune(rest[0])))
}

func isData(name string) bool {
	return slices.Contains(dataExtensions, strings.ToLower(path.Ext(name)))
}

func under(name, dir string) bool {
	return slices.Contains(strings.Split(name, "/"), dir)
}

func (t tree) root() []string {
	var found []string
	sum := sha256.Sum256([]byte(t.texts["LICENSE"]))
	switch {
	case !slices.Contains(t.files, "go.mod"):
		found = append(found, "go.mod is missing from the module zip")
	case !slices.Contains(t.files, "LICENSE"):
		found = append(found, "LICENSE is missing from the module zip")
	case hex.EncodeToString(sum[:]) != apache:
		found = append(found, "LICENSE is not the Apache License 2.0 text")
	case !slices.Contains(t.files, "NOTICE"):
		found = append(found, "NOTICE is missing from the module zip")
	}
	return found
}

func (t tree) placement() []string {
	var found []string
	for _, name := range t.files {
		if isNotice(name) && name != "NOTICE" && !mentions(t.texts["NOTICE"], name) {
			found = append(found, "NOTICE does not mention "+name)
		}
		if isLicenceFile(name) && name != "LICENSE" {
			found = append(found, t.licenceFile(name)...)
		}
	}
	return found
}

func (t tree) licenceFile(name string) []string {
	if !under(name, "testdata") && !slices.Contains(requiredNotices, name) {
		return []string{name + " is a licence file outside testdata and the declared third-party notices"}
	}
	if notice := t.notice(path.Dir(name)); !mentions(t.texts[notice], path.Base(name)) {
		return []string{name + " is not named in " + notice}
	}
	return nil
}

func (t tree) entries() []string {
	var found []string
	for _, name := range t.files {
		if isData(name) {
			found = append(found, t.entry(name)...)
		}
	}
	return found
}

func (t tree) notice(dir string) string {
	for dir != "." {
		if candidate := path.Join(dir, "NOTICE"); slices.Contains(t.files, candidate) {
			return candidate
		}
		dir = path.Dir(dir)
	}
	return "NOTICE"
}

func (t tree) entry(name string) []string {
	notice := t.notice(path.Dir(name))
	for _, paragraph := range paragraphs(t.texts[notice]) {
		if !mentions(paragraph, path.Base(name)) || !credits(paragraph) {
			continue
		}
		if ids := knownLicences(paragraph); len(ids) > 0 {
			return t.coverage(name, notice, ids)
		}
	}
	return []string{name + " has no entry in " + notice + ": a paragraph naming the file, its maker and one of " + strings.Join(licences, ", ")}
}

func (t tree) coverage(name, notice string, ids []string) []string {
	var found []string
	for _, id := range ids {
		if id == "Apache-2.0" {
			continue
		}
		text := path.Join(path.Dir(notice), "LICENSES", id+".txt")
		if !under(name, "testdata") {
			found = append(found, name+" is under "+id+" outside testdata")
		}
		if strings.TrimSpace(t.texts[text]) == "" {
			found = append(found, name+" has no licence text at "+text)
		}
	}
	return found
}

func (t tree) importable() int {
	var dirs []string
	for _, name := range t.files {
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			dirs = append(dirs, path.Dir(name))
		}
	}
	return len(slices.Compact(dirs))
}

func (t tree) separateTexts() int {
	count := 0
	for _, name := range t.files {
		if under(name, "testdata") && isLicenceFile(name) {
			count++
		}
	}
	return count
}

func paragraphs(text string) []string {
	var out, current []string
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) == "" {
			if len(current) > 0 {
				out, current = append(out, strings.Join(current, "")), nil
			}
			continue
		}
		current = append(current, line)
	}
	if len(current) == 0 {
		return out
	}
	return append(out, strings.Join(current, ""))
}

func credits(paragraph string) bool {
	lower := strings.ToLower(paragraph)
	return strings.Contains(lower, "copyright") || strings.Contains(lower, "original")
}

func knownLicences(paragraph string) []string {
	var ids []string
	for _, id := range licences {
		if mentions(paragraph, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func mentions(text, name string) bool {
	for at := 0; at < len(text); {
		i := strings.Index(text[at:], name)
		if i < 0 {
			return false
		}
		i += at
		if looseBefore(text[:i]) && looseAfter(text[i+len(name):]) {
			return true
		}
		at = i + 1
	}
	return false
}

func looseBefore(prefix string) bool {
	if prefix == "" {
		return true
	}
	last := prefix[len(prefix)-1]
	return !wordByte(last) && last != '.'
}

func looseAfter(suffix string) bool {
	if suffix == "" {
		return true
	}
	b := suffix[0]
	if b == '.' && len(suffix) > 1 {
		b = suffix[1]
	}
	return !wordByte(b)
}

func wordByte(b byte) bool {
	return b >= 0x80 || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_'
}
