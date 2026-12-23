package commit

import (
	"github.com/yuin/goldmark/v2/ast"

	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

const Window = 16 << 10

const (
	MaxDefinitions     = 1024
	MaxDefinitionBytes = 64 << 10
)

type Proof string

const (
	Separator       Proof = "separator"
	FenceClose      Proof = "fence-close"
	Forced          Proof = "forced"
	EOF             Proof = "eof"
	Disagreement          = "boundary-disagreement"
	DefinitionLimit       = "definition-limit"
)

type Binding struct {
	Start      int
	Definition grammar.Definition
}

type Cut struct {
	End, Through int
	Proof        Proof
	Diagnostic   string
	Deferred     bool
	Carry        Mode
	Bindings     []Binding
}

type Parsed struct {
	Start, Opaque, Excess int
	Doc                   ast.Node
	Source                []byte
	Offsets               grammar.Offsets
	Meter                 work.Meter
}

type candidate struct {
	cut    Cut
	refs   []grammar.Reference
	parsed Parsed
}

type DisplayMath interface {
	Opens(line string) (closer string, ok bool)
	Closes(line string, closer string) bool
}
