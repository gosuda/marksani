// Command gate checks what a consumer of github.com/gosuda/marksani downloads
// and imports. Run it from the module root:
//
//	go run ./internal/cmd/gate [deps|licenses|modules] [package...]
//
// Without a name it runs the three gates.
//
// deps lists what the named packages reach, tests included. With no
// patterns it runs the root profile ("." and "./internal/corpus"), the
// delegated profile ("./math", "./termmath" and "./diagram"), and every
// nested module. Root and internal packages may reach only the standard
// library, the module's own packages and goldmark v2. Delegated packages
// may also reach displaywidth, uax29, go-text/typesetting, rivo/uniseg,
// x/image, x/sys and x/text. A nested module may reach only modules its
// go.mod requires, and neither diagram module may reach the other engine.
//
// licenses scans the root module and every nested module, each of which
// needs its own LICENSE and NOTICE, and prefixes nested findings with the
// module directory. For each module it lists the files of the module zip,
// which is the tree without nested modules, vendor directories and .git,
// and fails when:
//
//   - go.mod, NOTICE or the Apache License 2.0 text as LICENSE is missing
//   - a licence or notice file is neither in the root, under testdata nor one
//     of the third-party notices that compiled-in code must ship
//   - the root NOTICE does not name another NOTICE file, or the nearest
//     NOTICE does not name a licence file below it
//   - a corpus (*.jsonl) or font file has no entry in the nearest NOTICE
//     above it: a paragraph naming the file, its maker (a copyright line or
//     the word original) and a known licence: Apache-2.0, CC-BY-SA-4.0 or
//     OFL-1.1
//   - a file under another licence than Apache-2.0 lies outside testdata or
//     the directory of its NOTICE lacks LICENSES/<identifier>.txt
//
// modules reads every go.mod outside hidden, vendor and testdata directories
// and fails on any replace directive.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type gate struct {
	name  string
	check func(string, []string) ([]string, string, error)
}

var gates = []gate{{"deps", dependencyViolations}, {"licenses", licenseViolations}, {"modules", moduleViolations}}

func main() {
	if status := run(os.Args[1:]); status != 0 {
		os.Exit(status)
	}
}

func run(args []string) int {
	selected, rest, err := selection(args)
	if err != nil {
		tell(os.Stderr, "gate: "+err.Error()+"\n")
		return 1
	}
	for _, g := range selected {
		if status := report(g, rest); status != 0 {
			return status
		}
	}
	return 0
}

func report(g gate, args []string) int {
	found, summary, err := g.check(".", args)
	if err != nil {
		found = []string{err.Error()}
	}
	for _, problem := range found {
		tell(os.Stderr, "gate "+g.name+": "+problem+"\n")
	}
	if len(found) > 0 {
		return 1
	}
	tell(os.Stdout, "gate "+g.name+": "+summary+"\n")
	return 0
}

func tell(out *os.File, line string) {
	if _, err := out.WriteString(line); err != nil {
		os.Exit(1)
	}
}

func selection(args []string) ([]gate, []string, error) {
	if len(args) == 0 {
		return gates, nil, nil
	}
	for _, g := range gates {
		if g.name == args[0] {
			return []gate{g}, args[1:], nil
		}
	}
	return nil, nil, fmt.Errorf("unknown gate %q: run with deps, licenses or modules", args[0])
}

func licenseViolations(dir string, args []string) ([]string, string, error) {
	if len(args) > 0 {
		return nil, "", errors.New("licenses takes no package arguments")
	}
	manifests, err := allManifests(dir)
	if err != nil {
		return nil, "", err
	}
	var problems, summaries []string
	for _, manifest := range manifests {
		moduleDir := filepath.Dir(filepath.FromSlash(manifest))
		found, summary, err := scan(filepath.Join(dir, moduleDir))
		if err != nil {
			return nil, "", err
		}
		summaries = append(summaries, summary)
		for _, problem := range found {
			if moduleDir != "." {
				problem = filepath.ToSlash(moduleDir) + ": " + problem
			}
			problems = append(problems, problem)
		}
	}
	return problems, strings.Join(summaries, "; "), nil
}

func moduleViolations(dir string, args []string) ([]string, string, error) {
	if len(args) > 0 {
		return nil, "", errors.New("modules takes no package arguments")
	}
	return replacements(dir)
}

func runGo(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("go")
	cmd.Args = append([]string{"go"}, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -mod=readonly"))
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, fmt.Errorf("%s: %w: %s", strings.Join(cmd.Args, " "), err, bytes.TrimSpace(exit.Stderr))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", strings.Join(cmd.Args, " "), err)
	}
	return out, nil
}
