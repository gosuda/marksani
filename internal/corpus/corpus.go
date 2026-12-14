package corpus

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

type Case struct {
	ID         string  `json:"id"`
	Source     string  `json:"source"`
	License    string  `json:"license"`
	Markdown   string  `json:"markdown"`
	HTML       *string `json:"html,omitzero"`
	Expected   Node    `json:"expected"`
	Rule       string  `json:"rule,omitempty"`
	Confidence string  `json:"confidence,omitempty"`
	Role       string  `json:"role,omitempty"`
}

type Node struct {
	Kind        string  `json:"kind"`
	Text        *string `json:"text,omitzero"`
	Children    []Node  `json:"children,omitempty"`
	Destination *string `json:"destination,omitzero"`
	Title       *string `json:"title,omitzero"`
	Info        *string `json:"info,omitzero"`
	Start       *string `json:"start,omitzero"`
	Align       *string `json:"align,omitzero"`
	Checked     *bool   `json:"checked,omitzero"`
}

func Load(dir fs.FS) ([]Case, error) {
	files, err := fs.Glob(dir, "*.jsonl")
	if err != nil {
		return nil, fmt.Errorf("list corpus: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("no corpus files")
	}
	var cases []Case
	seen := make(map[string]bool)
	for _, name := range files {
		file, err := dir.Open(name)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", name, err)
		}
		rows, scanErr := scan(file, seen, name)
		if err := errors.Join(scanErr, file.Close()); err != nil {
			return nil, fmt.Errorf("%s:%w", name, err)
		}
		cases = append(cases, rows...)
	}
	return cases, nil
}

func scan(file fs.File, seen map[string]bool, name string) ([]Case, error) {
	var rows []Case
	s := bufio.NewScanner(file)
	for s.Scan() {
		row, err := decode(s.Bytes())
		if err != nil {
			return nil, fmt.Errorf("%d: %w", len(rows)+1, err)
		}
		if (name == "healing.jsonl") != (row.Role != "") {
			return nil, fmt.Errorf("%d: role must appear only and always in healing.jsonl", len(rows)+1)
		}
		if seen[row.ID] {
			return nil, fmt.Errorf("%d: duplicate id %q", len(rows)+1, row.ID)
		}
		seen[row.ID] = true
		rows = append(rows, row)
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("%d: read row: %w", len(rows)+1, err)
	}
	if len(rows) == 0 {
		return nil, errors.New("1: empty family")
	}
	return rows, nil
}

func decode(data []byte) (Case, error) {
	var row struct {
		Case
		Input *string `json:"markdown"`
	}
	if err := json.Unmarshal(data, &row, json.RejectUnknownMembers(true)); err != nil {
		return Case{}, fmt.Errorf("decode row: %w", err)
	}
	if row.Input == nil {
		return Case{}, errors.New("missing markdown")
	}
	if err := row.validateSource(); err != nil {
		return Case{}, fmt.Errorf("validate source: %w", err)
	}
	row.Markdown = *row.Input
	if !row.validHealing() {
		return Case{}, errors.New("invalid healing metadata")
	}
	if err := row.Expected.validate("document"); err != nil {
		return Case{}, fmt.Errorf("expected: %w", err)
	}
	return row.Case, nil
}

func (c Case) validateSource() error {
	if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Source) == "" {
		return errors.New("missing id or source")
	}
	if c.License == "CC-BY-SA-4.0" && c.HTML == nil {
		return errors.New("missing html for CC-BY-SA-4.0 license")
	}
	if c.License == "Apache-2.0" && c.Source != "original" {
		return errors.New("invalid original source")
	}
	if c.License != "CC-BY-SA-4.0" && c.License != "Apache-2.0" {
		return fmt.Errorf("invalid license %q", c.License)
	}
	return nil
}

var rule = regexp.MustCompile(`^H([1-9]|1[0-9]|2[0-4])$`)

func (c Case) validHealing() bool {
	if c.Rule == "" {
		return c.Confidence == "" && c.Role == ""
	}
	if !rule.MatchString(c.Rule) {
		return false
	}
	switch c.Confidence {
	case "high", "medium":
		return c.Role == "heal" || c.Role == ""
	case "literal":
		return c.Role == "keep" || c.Role == "opaque" || c.Role == ""
	}
	return false
}

const (
	blocks  = "paragraph heading1 heading2 heading3 heading4 heading5 heading6 rule quote code_block html_block list ordered_list table display_math"
	inlines = "text emphasis strong strike break code html link image checkbox math pending_link pending_image"
)

var children = map[string]string{
	"document": blocks, "quote": blocks, "item": blocks + " " + inlines,
	"list": "item", "ordered_list": "item", "table": "head body", "head": "row", "body": "row", "row": "header cell",
	"paragraph": inlines, "heading1": inlines, "heading2": inlines, "heading3": inlines,
	"heading4": inlines, "heading5": inlines, "heading6": inlines, "header": inlines, "cell": inlines,
	"emphasis": inlines, "strong": inlines, "strike": inlines, "link": inlines, "pending_link": inlines,
}

func contains(kinds, kind string) bool {
	for k := range strings.FieldsSeq(kinds) {
		if k == kind {
			return true
		}
	}
	return false
}

func (n Node) validate(allowed string) error {
	if !contains(allowed, n.Kind) {
		return fmt.Errorf("unexpected kind %q", n.Kind)
	}
	leaf := contains("text code code_block html html_block image pending_image math display_math", n.Kind)
	if leaf != (n.Text != nil) || !n.validAttributes() {
		return fmt.Errorf("invalid fields for %s", n.Kind)
	}
	if n.Align != nil && (!contains("cell header", n.Kind) || !contains("left center right", *n.Align)) {
		return fmt.Errorf("invalid fields for %s", n.Kind)
	}
	for _, child := range n.Children {
		if err := child.validate(children[n.Kind]); err != nil {
			return fmt.Errorf("%s: %w", n.Kind, err)
		}
	}
	return nil
}

var start = regexp.MustCompile(`^[0-9]{1,9}$`)

func (n Node) validAttributes() bool {
	addressed := n.Kind == "link" || n.Kind == "image"
	if addressed != (n.Destination != nil) || !addressed && n.Title != nil {
		return false
	}
	return (n.Info == nil || n.Kind == "code_block") &&
		n.validStart() &&
		(n.Checked != nil) == (n.Kind == "checkbox")
}

func (n Node) validStart() bool {
	if n.Kind != "ordered_list" {
		return n.Start == nil
	}
	return n.Start == nil || start.MatchString(*n.Start)
}
