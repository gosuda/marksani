package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var skippedDirs = []string{"vendor", "testdata"}

func skipped(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || slices.Contains(skippedDirs, name)
}

type replacement struct {
	Old, New struct {
		Path    string
		Version string
	}
}

func replacements(dir string) ([]string, string, error) {
	manifests, err := allManifests(dir)
	if err != nil {
		return nil, "", err
	}
	if len(manifests) == 0 {
		return nil, "", errors.New("no go.mod in the module root")
	}
	var found []string
	for _, name := range manifests {
		directives, err := replaced(dir, name)
		if err != nil {
			return nil, "", err
		}
		found = append(found, directives...)
	}
	if len(found) > 0 {
		return found, "", nil
	}
	return nil, fmt.Sprintf("%d modules declare no replace directive", len(manifests)), nil
}

func replaced(dir, name string) ([]string, error) {
	folder := filepath.Dir(filepath.Join(dir, filepath.FromSlash(name)))
	out, err := runGo(folder, "mod", "edit", "-json")
	if err != nil {
		return nil, err
	}
	var m struct{ Replace []replacement }
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	var found []string
	for _, r := range m.Replace {
		found = append(found, fmt.Sprintf("%s replaces %s with %s", name,
			versioned(r.Old.Path, r.Old.Version), versioned(r.New.Path, r.New.Version)))
	}
	return found, nil
}

func versioned(pathname, version string) string {
	if version == "" {
		return pathname
	}
	return pathname + "@" + version
}

func allManifests(dir string) ([]string, error) {
	var found []string
	err := collect(dir, ".", &found)
	slices.Sort(found)
	return found, err
}

func collect(dir, prefix string, found *[]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if hasGoMod(entries) {
		*found = append(*found, filepath.ToSlash(filepath.Join(prefix, "go.mod")))
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || skipped(name) {
			continue
		}
		if nested := collect(filepath.Join(dir, name), filepath.Join(prefix, name), found); nested != nil {
			return nested
		}
	}
	return nil
}
