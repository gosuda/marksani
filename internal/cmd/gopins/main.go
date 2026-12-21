// Command gopins reads the Go download index on stdin and prints the
// stable release to propose, or nothing if all three modules are current.
package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/version"
	"io"
	"log"
	"os"
	"regexp"
)

var patch = regexp.MustCompile(`^go[0-9]+\.[0-9]+\.[0-9]+$`)

func main() {
	target, err := proposal(os.Stdin, os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	if _, err := os.Stdout.WriteString(target); err != nil {
		log.Fatal(err)
	}
}

func isPatch(v string) bool {
	return patch.MatchString(v) && version.IsValid(v)
}

func latest(index io.Reader) (string, error) {
	var releases []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := json.UnmarshalRead(index, &releases); err != nil {
		return "", fmt.Errorf("read Go download index: %w", err)
	}
	var newest string
	for _, r := range releases {
		if r.Stable && isPatch(r.Version) && version.Compare(r.Version, newest) > 0 {
			newest = r.Version
		}
	}
	if newest == "" {
		return "", errors.New("Go download index has no stable patch release")
	}
	return newest, nil
}

func proposal(index io.Reader, pins []string) (string, error) {
	if len(pins) != 3 {
		return "", errors.New("expected Go pins for the root, D2 and Mermaid modules")
	}
	newest, err := latest(index)
	if err != nil {
		return "", err
	}
	var target string
	for _, pin := range pins {
		v := "go" + pin
		if !isPatch(v) {
			return "", fmt.Errorf("invalid Go patch pin %q", pin)
		}
		switch version.Compare(v, newest) {
		case 1:
			return "", fmt.Errorf("refusing to lower %s to %s", v, newest)
		case -1:
			target = newest
		}
	}
	return target, nil
}
