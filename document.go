package marksani

// Span is a half-open byte interval [Start, End) of the original message.
// Offsets count bytes, including both bytes of a CRLF ending and invalid
// UTF-8. They are never rune indexes, UTF-16 units or screen cells. Copy
// with source[span.Start:span.End].
type Span struct {
	Start, End int
}

// Options says what the host can present. It adds diagnostics to diagrams
// and never changes parsing, roles, safety policy or limits. The zero value
// needs no rasterizer and no diagram engine.
type Options struct {
	// Images reports that the host can place images. A D2 diagram needs it;
	// a Mermaid diagram can be painted with text cells.
	Images bool
	// D2 reports that the host has a D2 engine.
	D2 bool
	// Mermaid reports that the host has a Mermaid engine.
	Mermaid bool
}

// Grade ranks how much of an interpretation the source supports. It does not
// say whether the block is sealed.
type Grade uint8

const (
	// Exact is authored syntax.
	Exact Grade = iota
	// High is the only supported completion of unfinished syntax.
	High
	// Medium is a plausible reading with positive evidence.
	Medium
	// Unsure means no reading is defensible, so the source shows as
	// literal text.
	Unsure
)

// Reason names a repair or a fallback. The empty value means none. A client
// treats a value it does not know as an unexplained fallback.
type Reason string

const (
	// ReasonUnclosedCode completes an unmatched backtick.
	ReasonUnclosedCode Reason = "unclosed code span"
	// ReasonUnclosedEmphasis completes emphasis, strong or strike.
	ReasonUnclosedEmphasis Reason = "unclosed emphasis"
	// ReasonIncompleteLink shows the label of an unfinished link or image.
	ReasonIncompleteLink Reason = "incomplete link"
	// ReasonUnclosedFormula is math without its closing delimiter.
	ReasonUnclosedFormula Reason = "unclosed formula"
	// ReasonUnclosedFence is a fenced block without its closing fence.
	ReasonUnclosedFence Reason = "unclosed fence"
	// ReasonMissingSeparator reads a table that lacks its delimiter row.
	ReasonMissingSeparator Reason = "missing table separator"
	// ReasonAmbiguous keeps a delimiter literal because no reading wins.
	ReasonAmbiguous Reason = "ambiguous delimiter"
	// ReasonExcessCells keeps body cells beyond the header width.
	ReasonExcessCells Reason = "excess cells"
	// ReasonUnorderedBlocks shows blocks whose ranges cannot be ordered.
	ReasonUnorderedBlocks Reason = "unordered blocks"
	// ReasonEngineAbsent is a diagram the host has no engine for.
	ReasonEngineAbsent Reason = "engine absent"
	// ReasonImagesAbsent is a D2 diagram the host cannot place.
	ReasonImagesAbsent Reason = "images absent"
	// ReasonBoundaryDisagreement marks blocks held until the end of the
	// message.
	ReasonBoundaryDisagreement Reason = "boundary disagreement"
	// ReasonSourceLimit is a formula or diagram above 16 KiB.
	ReasonSourceLimit Reason = "source limit"
	// ReasonDefinitionLimit is a definition beyond the definition map.
	ReasonDefinitionLimit Reason = "definition limit"
	// ReasonRegionLimit is a split forced by 64 KiB of unsealed source.
	ReasonRegionLimit Reason = "region limit"
	// ReasonPreviewLimit is tail source beyond the rich preview window.
	ReasonPreviewLimit Reason = "preview limit"
	// ReasonStepLimit is a region that used up its work allowance.
	ReasonStepLimit Reason = "step limit"
	// ReasonDepthLimit is nesting deeper than 32.
	ReasonDepthLimit Reason = "nesting limit"
	// ReasonNodeLimit is a region with too many syntax nodes.
	ReasonNodeLimit Reason = "node limit"
	// ReasonColumnLimit is a table with too many columns.
	ReasonColumnLimit Reason = "column limit"
	// ReasonCellLimit is a region with too many table cells.
	ReasonCellLimit Reason = "cell limit"
	// ReasonDiagnosticLimit is a region with too many diagnostics.
	ReasonDiagnosticLimit Reason = "diagnostic limit"
)

// Diagnostic explains a decision at an original source interval.
type Diagnostic struct {
	Span   Span
	Reason Reason
}

// BlockKind is the role of a Block. The set is closed: a client that meets
// an unknown value shows the bytes of the block as plain text.
type BlockKind string

const (
	// Paragraph is inline runs that form one block of text.
	Paragraph BlockKind = "paragraph"
	// Heading is an ATX or Setext heading. Level is its level.
	Heading BlockKind = "heading"
	// Rule is a thematic break. It has no content.
	Rule BlockKind = "rule"
	// Quote is a block quote. Children are the quoted blocks.
	Quote BlockKind = "quote"
	// UnorderedList is a bullet list. Children are its ListItem blocks.
	UnorderedList BlockKind = "unordered_list"
	// OrderedList is a numbered list. Children are its ListItem blocks and
	// StartNumber is the number of its first item.
	OrderedList BlockKind = "ordered_list"
	// ListItem is one item of a list. Task is its task state and Children
	// are its blocks.
	ListItem BlockKind = "list_item"
	// CodeBlock is fenced or indented code. Language, Fence and Runs
	// describe it.
	CodeBlock BlockKind = "code_block"
	// Formula is a display formula on its own. Fence reports whether its
	// closing delimiter was written and Runs hold its TeX source.
	Formula BlockKind = "formula"
	// Diagram is a closed mermaid or d2 fence of at most 16 KiB. Language
	// names its engine and Runs hold its source.
	Diagram BlockKind = "diagram"
	// Table is a table. Children are one TableHeader followed by its
	// TableRow blocks.
	Table BlockKind = "table"
	// TableHeader is the first row of a Table.
	TableHeader BlockKind = "table_header"
	// TableRow is one body row of a Table.
	TableRow BlockKind = "table_row"
	// TableCell is one cell of a row. Align is its column alignment and
	// Runs are its inline runs.
	TableCell BlockKind = "table_cell"
	// Literal is source shown as text. Marksani publishes it for a raw HTML
	// block, for a definition beyond its limit, when a region reaches a
	// limit and when block ranges cannot be put in source order.
	Literal BlockKind = "literal"
	// Trivia owns source that displays nothing, such as blank lines and link
	// reference definitions. It appears only at the top level.
	Trivia BlockKind = "trivia"
)

// Task is the task state of a ListItem.
type Task string

const (
	// TaskOpen is an unchecked task item.
	TaskOpen Task = "open"
	// TaskDone is a checked task item.
	TaskDone Task = "done"
)

// Fence is the closure state of a fenced CodeBlock, a Formula or a Diagram.
// A closed state needs an authored closer; the end of input never supplies
// one.
type Fence string

const (
	// OpenFence has no closing delimiter.
	OpenFence Fence = "open"
	// ClosedFence has its closing delimiter.
	ClosedFence Fence = "closed"
)

// Alignment is the column alignment of a TableCell. The zero value is unset.
type Alignment string

const (
	AlignLeft   Alignment = "left"
	AlignCenter Alignment = "center"
	AlignRight  Alignment = "right"
)

// Block is one immutable block of a Patch. Kind decides which fields carry
// content; the others are zero values. Span is the outer range and includes
// markers and other hidden syntax. The top-level blocks of a view tile the
// source they cover, with Trivia owning separator lines. Children lie inside
// Span in source order and do not tile it.
type Block struct {
	// ID keys a top-level block within its generation: the Generation of
	// its Patch, a '#' and the decimal Span.Start. Children have no ID.
	ID       string
	Kind     BlockKind
	Span     Span
	Children []Block
	Runs     []Run
	// Level is the level of a Heading, from 1 to 6.
	Level int
	// StartNumber is the number of the first item of an OrderedList.
	StartNumber int
	// Tight reports whether a list separates its items by single newlines.
	Tight bool
	// Task is the task state of a ListItem.
	Task Task
	// Language is the first word of the info string of a fenced CodeBlock or
	// a Diagram.
	Language string
	// Fence is the closure of a fenced CodeBlock, a Formula or a Diagram and
	// unset for indented code.
	Fence Fence
	// Align is the column alignment of a TableCell and unset for the default.
	Align Alignment
	// Diagnostics explains limit and fallback decisions about the block.
	Diagnostics []Diagnostic
}

// RunKind is the role of a Run.
type RunKind string

const (
	// Text is displayed text, including the body of a CodeBlock, Formula,
	// Diagram or Literal block.
	Text RunKind = "text"
	// InlineCode is a code span. Text is its content without the backticks.
	InlineCode RunKind = "code"
	// SoftBreak is a line ending inside a paragraph. Text is a newline.
	SoftBreak RunKind = "soft_break"
	// HardBreak is a forced line ending. Text is a newline.
	HardBreak RunKind = "hard_break"
	// Image is an inert image. Text is its label and Span covers only the
	// label.
	Image RunKind = "image"
	// InlineFormula is math. Text is its TeX source without delimiters.
	InlineFormula RunKind = "formula"
)

// Style is the decoration of a Run, combined as bits.
type Style uint8

// Strong, Emphasis and Strike mark a run inside bold, italic or struck text.
// Linked marks a run inside a link, also one without a usable target.
const (
	Strong Style = 1 << iota
	Emphasis
	Strike
	Linked
)

// Run is one displayed stretch of a block. It maps Text back to the bytes
// it was written as.
type Run struct {
	Kind RunKind
	// Span holds the original bytes of the run. A Text run covers the
	// whole spelling of what it displays: an entity, an escape, or both
	// bytes of a CRLF ending. A SoftBreak or HardBreak covers its marker
	// and line ending. An InlineCode, InlineFormula or Image run covers
	// only its content or label, without backticks, delimiters, brackets or
	// destination. A cell added to pad a short table row has an empty Span.
	// A closing delimiter that Marksani supplies has no source and no run.
	Span Span
	// Text is what a client may display: valid UTF-8 with entities and
	// escapes decoded, every line ending shown as one newline (one space
	// inside InlineCode), each contiguous run of invalid bytes shown as
	// U+FFFD, and every control or bidi character except tab and newline
	// replaced by U+FFFD. Text is data, never markup, an escape sequence or
	// permission to act.
	Text string
	// Style is the decoration that encloses the run.
	Style Style
	// Link is the validated absolute HTTP or HTTPS destination of the link
	// that encloses the run. It is empty outside a link and for every other
	// destination, which stays inert text. Marksani never opens it.
	Link string
	// Title is the title of the enclosing link, or of an Image.
	Title string
	// ImageURL is the validated absolute HTTP or HTTPS destination of an
	// Image. It is empty for every other destination. Marksani never loads
	// it.
	ImageURL string
	// LinkStart is the original byte offset of the opening bracket or
	// angle bracket of the link that encloses the run. It is set only where
	// Link is not empty. Group the runs that share both to find the runs of
	// one link. A link can open at byte zero.
	LinkStart int
	// Display reports an InlineFormula written as display math.
	Display bool
	// Body lists the content ranges of an InlineCode or InlineFormula run
	// whose lines have stripped indentation or quote prefixes between them.
	// It is nil when Span holds exactly the content.
	Body []Span
	// Grade is Exact for authored syntax.
	Grade Grade
	// Reason names the repair or fallback behind the run or is empty.
	Reason Reason
}

// Patch is one immutable publication of a Stream.
type Patch struct {
	// Generation is the message identity given to NewStream.
	Generation string
	// Base is the Revision of the view the patch applies to. It is zero
	// for the first patch of a generation.
	Base uint64
	// Revision is Base plus one, the revision of the view after the patch.
	Revision uint64
	// Through is the number of source bytes the view accounts for after
	// the patch. It never decreases.
	Through int
	// Sealed holds the blocks sealed since the previous patch, in source
	// order. Append them once.
	Sealed []Block
	// Tail holds the live tail after the patch and replaces the previous tail,
	// also when it is empty.
	Tail []Block
	// Final reports the last patch of a stream. It has no Tail.
	Final bool
}
