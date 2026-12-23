package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	module   = "github.com/gosuda/marksani"
	goldmark = "github.com/yuin/goldmark/v2"
)

const listing = `{{if not .Standard}}{{with .Module}}{{if .Main}}{{.Path}}{{end}}{{end}}|{{.ImportPath}}|{{.ForTest}}|{{join .Imports " "}}|{{join .TestImports " "}}
{{end}}`

type imported struct {
	path    string
	variant string
	imports []string
	tests   []string
}

type closure struct {
	pkgs   []imported
	module string
}

func dependencies(dir string, patterns []string) ([]string, string, error) {
	args := append([]string{"list", "-deps", "-test", "-f", listing, "--"}, patterns...)
	out, err := runGo(dir, args...)
	if err != nil {
		return nil, "", err
	}
	pkgs, actual, err := importedPackages(string(out))
	if err != nil {
		return nil, "", err
	}
	c := closure{pkgs, actual}
	var found []string
	if actual != module {
		found = append(found, fmt.Sprintf("go.mod declares module %s, want %s", actual, module))
	}
	if found = append(found, c.foreign()...); len(found) > 0 {
		return found, "", nil
	}
	return nil, fmt.Sprintf("%d packages beyond the standard library, all internal or goldmark v2", len(pkgs)), nil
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
	if p.variant != "" && p.path == p.variant {
		return p.tests
	}
	return p.imports
}

func (c closure) owns(path string) bool {
	return path == c.module || path == c.module+".test" || strings.HasPrefix(path, c.module+"/internal/")
}

func (c closure) allowed(p imported) bool {
	if p.variant != "" {
		return c.owns(p.variant)
	}
	return c.owns(p.path) || p.path == goldmark || strings.HasPrefix(p.path, goldmark+"/")
}

func (c closure) foreign() []string {
	var found []string
	for _, target := range c.pkgs {
		by, others := c.importers(target)
		if c.allowed(target) || len(by) == 0 && others > 0 {
			continue
		}
		found = append(found, complaint(target, by))
	}
	return found
}

func (c closure) importers(target imported) ([]string, int) {
	var by []string
	others := 0
	for _, p := range c.pkgs {
		if !slices.Contains(p.reaches(), target.path) {
			continue
		}
		if c.allowed(p) {
			by = append(by, importer(p))
		} else {
			others++
		}
	}
	slices.Sort(by)
	return slices.Compact(by), others
}

func complaint(target imported, by []string) string {
	if len(by) == 0 {
		return target.path + " is outside the allowed dependencies and no importing package was identified"
	}
	return target.path + " is outside the allowed dependencies: imported by " + strings.Join(by, ", ")
}

func importer(p imported) string {
	if p.variant == "" {
		return p.path
	}
	return "the tests of " + p.variant
}
