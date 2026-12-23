package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const (
	module        = "github.com/gosuda/marksani"
	goldmark      = "github.com/yuin/goldmark/v2"
	d2Module      = module + "/diagram/d2"
	mermaidModule = module + "/diagram/mermaid"
	d2Engine      = "github.com/d2lang/d2"
	mermaidEngine = "github.com/gosuda/elegant-mermaid"
)

var delegatedPrefixes = []string{
	"github.com/clipperhouse/displaywidth",
	"github.com/clipperhouse/uax29",
	"github.com/go-text/typesetting",
	"github.com/rivo/uniseg",
	"golang.org/x/image",
	"golang.org/x/sys",
	"golang.org/x/text",
}

var delegatedRoots = []string{module + "/math", module + "/termmath", module + "/diagram"}

const listing = `{{if not .Standard}}{{with .Module}}{{if .Main}}{{.Path}}{{end}}{{end}}|{{.ImportPath}}|{{.ForTest}}|{{join .Imports " "}}|{{join .TestImports " "}}
{{end}}`

type imported struct {
	path    string
	variant string
	imports []string
	tests   []string
}

type closure struct {
	pkgs     []imported
	module   string
	required []string
}

type profile struct {
	dir      string
	patterns []string
}

func dependencyViolations(dir string, patterns []string) ([]string, string, error) {
	if len(patterns) > 0 {
		return checkDependencies(dir, patterns)
	}
	profiles := []profile{
		{dir, []string{".", "./internal/corpus"}},
		{dir, []string{"./math", "./termmath", "./diagram"}},
	}
	manifests, err := allManifests(dir)
	if err != nil {
		return nil, "", err
	}
	for _, manifest := range manifests {
		if manifest != "go.mod" {
			profiles = append(profiles, profile{filepath.Join(dir, filepath.Dir(filepath.FromSlash(manifest))), []string{"."}})
		}
	}
	var found, summaries []string
	for _, p := range profiles {
		problems, summary, err := checkDependencies(p.dir, p.patterns)
		if err != nil {
			return nil, "", err
		}
		for _, problem := range problems {
			found = append(found, p.label(dir)+problem)
		}
		summaries = append(summaries, summary)
	}
	if len(found) > 0 {
		return found, "", nil
	}
	return nil, strings.Join(summaries, "; "), nil
}

func (p profile) label(root string) string {
	rel, err := filepath.Rel(root, p.dir)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel) + ": "
}

func checkDependencies(dir string, patterns []string) ([]string, string, error) {
	args := append([]string{"list", "-deps", "-test", "-f", listing, "--"}, patterns...)
	out, err := runGo(dir, args...)
	if err != nil {
		return nil, "", err
	}
	pkgs, actual, err := importedPackages(string(out))
	if err != nil {
		return nil, "", err
	}
	c := closure{pkgs: pkgs, module: actual}
	var found []string
	switch actual {
	case module:
	case d2Module, mermaidModule:
		if c.required, err = requiredModules(dir); err != nil {
			return nil, "", err
		}
	default:
		found = append(found, fmt.Sprintf("go.mod declares module %s, want %s or one of its nested diagram modules", actual, module))
	}
	if found = append(found, c.foreign()...); len(found) > 0 {
		return found, "", nil
	}
	return nil, c.summary(), nil
}

func (c closure) summary() string {
	if c.module != module {
		return fmt.Sprintf("%d packages beyond the standard library, all declared in the %s module", len(c.pkgs), c.module)
	}
	return fmt.Sprintf("%d packages beyond the standard library, all internal, goldmark v2 or declared delegated dependencies", len(c.pkgs))
}

func requiredModules(dir string) ([]string, error) {
	out, err := runGo(dir, "mod", "edit", "-json")
	if err != nil {
		return nil, err
	}
	var m struct {
		Require []struct{ Path string }
	}
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, fmt.Errorf("read go.mod: %w", err)
	}
	paths := make([]string, 0, len(m.Require))
	for _, r := range m.Require {
		paths = append(paths, r.Path)
	}
	slices.Sort(paths)
	return paths, nil
}

func importedPackages(out string) ([]imported, string, error) {
	var pkgs []imported
	actual := ""
	for line := range strings.Lines(out) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "|")
		if len(fields) != 5 {
			return nil, "", fmt.Errorf("unreadable go list line %q", line)
		}
		if fields[0] != "" {
			actual = fields[0]
		}
		p := imported{fields[1], fields[2], strings.Fields(fields[3]), strings.Fields(fields[4])}
		if base, _, found := strings.CutLast(p.path, " ["); found {
			p.path = base
		}
		pkgs = append(pkgs, p)
	}
	if actual == "" {
		return nil, "", errors.New("the packages name no package of this module")
	}
	return pkgs, actual, nil
}

func (p imported) reaches() []string {
	if p.variant != "" && p.path == p.base() {
		return p.tests
	}
	return p.imports
}

func (p imported) base() string {
	if p.variant != "" {
		return p.variant
	}
	return p.path
}

func (c closure) inModule(path string) bool {
	path = strings.TrimSuffix(path, ".test")
	return path == c.module || strings.HasPrefix(path, c.module+"/")
}

func (c closure) foreign() []string {
	var found []string
	for _, target := range c.pkgs {
		if by := c.blockedImporters(target); len(by) > 0 {
			found = append(found, complaint(target, by))
		}
	}
	return found
}

func (c closure) blockedImporters(target imported) []string {
	var by []string
	for _, p := range c.pkgs {
		if slices.Contains(p.reaches(), target.path) && c.inModule(p.base()) && !c.permitted(p, target) {
			by = append(by, importer(p))
		}
	}
	slices.Sort(by)
	return slices.Compact(by)
}

type importerKind int

const (
	kindRoot importerKind = iota
	kindDelegated
	kindNested
)

func (c closure) kind(p imported) importerKind {
	if c.module != module {
		return kindNested
	}
	base := strings.TrimSuffix(p.base(), ".test")
	for _, root := range delegatedRoots {
		if base == root || strings.HasPrefix(base, root+"/") {
			return kindDelegated
		}
	}
	return kindRoot
}

func (c closure) permitted(importer, target imported) bool {
	path := target.base()
	if c.banned(path) {
		return false
	}
	if c.module != module {
		return c.inModule(path) || hasAnyPrefix(path, c.required)
	}
	if c.inModule(path) {
		if c.kind(importer) == kindDelegated {
			return true
		}
		return path == module || strings.HasPrefix(path, module+"/internal/")
	}
	if c.kind(importer) == kindDelegated {
		return hasAnyPrefix(path, delegatedPrefixes)
	}
	return path == goldmark || strings.HasPrefix(path, goldmark+"/")
}

func (c closure) banned(path string) bool {
	switch c.module {
	case d2Module:
		return path == mermaidEngine || strings.HasPrefix(path, mermaidEngine+"/")
	case mermaidModule:
		return path == d2Engine || strings.HasPrefix(path, d2Engine+"/")
	}
	return false
}

func hasAnyPrefix(path string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool {
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	})
}

func complaint(target imported, by []string) string {
	return target.path + " is outside the allowed dependencies: imported by " + strings.Join(by, ", ")
}

func importer(p imported) string {
	if p.variant == "" {
		return p.path
	}
	return "the tests of " + p.variant
}
