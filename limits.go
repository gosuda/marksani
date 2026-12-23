package marksani

import (
	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/heal"
	"github.com/gosuda/marksani/internal/work"
)

// The dialect limits. Each one is part of the dialect of DialectRevision, and
// no option enlarges or disables them. A region is a stretch of source that is
// read once, such as one paragraph, one list or one fenced block. dialect.md
// describes what happens at each limit.
const (
	// ReferenceWindow is the number of bytes after the opening bracket of a
	// reference link within which its definition must end to bind it.
	ReferenceWindow = commit.Window
	// MaxDefinitions is the number of link labels that are kept between two
	// forced splits.
	MaxDefinitions = commit.MaxDefinitions
	// MaxDefinitionBytes is the number of bytes of labels, targets and titles
	// that are kept between two forced splits.
	MaxDefinitionBytes = commit.MaxDefinitionBytes
	// MaxRegionBytes is the number of unsealed bytes that forces a split.
	MaxRegionBytes = work.MaxRegionBytes
	// MaxPreviewBytes is the number of tail bytes that a Preview parses as
	// Markdown. The rest of the tail is Literal source.
	MaxPreviewBytes = work.MaxPreviewBytes
	// MaxDepth is the deepest syntax tree of a region, counting containers,
	// their items, blocks and inline nodes.
	MaxDepth = work.MaxDepth
	// MaxNodes is the number of syntax nodes of a region.
	MaxNodes = work.MaxNodes
	// MaxColumns is the number of columns of a table.
	MaxColumns = work.MaxColumns
	// MaxCells is the number of table cells of a region.
	MaxCells = work.MaxCells
	// MaxDiagnostics is the number of diagnostics of a region. One slot is
	// reserved for the limit that a region reaches.
	MaxDiagnostics = work.MaxDiagnostics
	// MaxFigureBytes bounds a diagram fence, both fence lines included, and
	// the TeX body of a formula.
	MaxFigureBytes = block.MaxDiagramBytes
	// StepsPerByte is the work allowance that each byte of a region adds.
	StepsPerByte = work.StepsPerByte
	// BaseSteps is the work allowance of a region before its first byte.
	BaseSteps = work.BaseSteps
	// CitationStepsPerByte is the allowance added per byte when a region is
	// read again to resolve its reference links.
	CitationStepsPerByte = grammar.ParseCost
	// RepairReserve is the number of steps per region byte that a repair must
	// leave unused. A repair that would not leave them is not tried.
	RepairReserve = work.RepairReserve
	// MaxRepairs is the number of candidate repairs that are parsed and
	// checked in one region.
	MaxRepairs = work.MaxCandidates
	// MaxLinkCandidates is the number of bracket pairs followed by an opening
	// parenthesis that are examined in one inline block for an unfinished
	// link.
	MaxLinkCandidates = heal.MaxLinkCandidates
)
