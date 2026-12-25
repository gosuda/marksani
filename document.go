package marksani

type Span struct {
	Start, End int
}

type BlockKind string

const (
	Paragraph     BlockKind = "paragraph"
	Heading       BlockKind = "heading"
	Rule          BlockKind = "rule"
	Quote         BlockKind = "quote"
	UnorderedList BlockKind = "unordered_list"
	OrderedList   BlockKind = "ordered_list"
	ListItem      BlockKind = "list_item"
	CodeBlock     BlockKind = "code_block"
	DisplayMath   BlockKind = "display_math"
	Table         BlockKind = "table"
	TableHeader   BlockKind = "table_header"
	TableRow      BlockKind = "table_row"
	TableCell     BlockKind = "table_cell"
	Literal       BlockKind = "literal"
)

type Task string

const (
	TaskOpen Task = "open"
	TaskDone Task = "done"
)

type Fence string

const (
	OpenFence   Fence = "open"
	ClosedFence Fence = "closed"
)

type Alignment string

const (
	AlignLeft   Alignment = "left"
	AlignCenter Alignment = "center"
	AlignRight  Alignment = "right"
)

type Block struct {
	Kind     BlockKind
	Span     Span
	Children []Block
	Runs     []Run
	Level    int
	Start    int
	Tight    bool
	Task     Task
	Language string
	Fence    Fence
	Align    Alignment
}

type RunKind string

const (
	Text         RunKind = "text"
	InlineCode   RunKind = "code"
	InlineMath   RunKind = "math"
	SoftBreak    RunKind = "soft_break"
	HardBreak    RunKind = "hard_break"
	Image        RunKind = "image"
	PendingImage RunKind = "pending_image"
)

type Style uint8

const (
	Strong Style = 1 << iota
	Emphasis
	Strike
)

type Run struct {
	Kind     RunKind
	Span     Span
	Text     string
	Style    Style
	Link     string
	Title    string
	ImageURL string
	// LinkStart is the original byte offset of the opening [ or < when Link is nonempty or PendingLink is true.
	LinkStart   int
	PendingLink bool
}

type Patch struct {
	Sealed  []Block
	Tail    []Block
	Through int
	Final   bool
}
