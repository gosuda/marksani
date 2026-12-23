package heal

import (
	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/work"
)

type Grade uint8

const (
	Exact Grade = iota + 1
	High
	Medium
	Unsure
)

func (g Grade) String() string {
	switch g {
	case Exact:
		return "exact"
	case High:
		return "high"
	case Medium:
		return "medium"
	case Unsure:
		return "unsure"
	}
	return ""
}

type Rule uint8

const (
	RuleCode     Rule = 4
	RuleEmphasis Rule = 5
	RuleLink     Rule = 6
	RuleMath     Rule = 7
	RuleFence    Rule = 8
	RuleTable    Rule = 9
	RuleStop     Rule = 10
)

type Affinity uint8

const (
	Before Affinity = iota + 1
	After
)

type Edit struct {
	Input, Projected block.Span
	Grade            Grade
	Rule             Rule
}

func (e Edit) Virtual() bool {
	return e.Input.Start == e.Input.End && e.Projected.End > e.Projected.Start
}

type Edits []Edit

func (es Edits) Project(source int, affinity Affinity) int {
	projected := source
	for _, e := range es {
		if e.Virtual() && (e.Input.Start < source || e.Input.Start == source && affinity == After) {
			projected += e.Projected.End - e.Projected.Start
		}
	}
	return projected
}

func (es Edits) Source(projected int) int {
	source := projected
	for _, e := range es {
		if e.Virtual() && projected > e.Projected.Start {
			source -= min(projected, e.Projected.End) - e.Projected.Start
		}
	}
	return source
}

type Kind uint8

const (
	Text Kind = iota + 1
	Code
	Emphasis
	Strong
	Strike
	Link
	Image
	Formula
	Autolink
	HTML
)

type Break uint8

const (
	SoftBreak Break = iota + 1
	HardBreak
)

type Value struct {
	Kind               Kind
	Input, Projected   block.Span
	Body               []block.Span
	Children           []Value
	Destination, Title string
	Grade              Grade
	Rule               Rule
	Pending, Display   bool
	Break              Break
}

type Reading struct {
	Values []Value
	Edits  Edits
	Reason work.Reason
}
