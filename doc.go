// Package marksani turns the bytes of a Markdown message into immutable
// blocks while the message is being written. A client feeds the bytes as they
// arrive, applies the patches a sink receives and paints the blocks itself.
// Marksani produces no HTML, terminal output or images, runs no engine and
// opens no target.
//
// A complete message needs one feed:
//
//	text := []byte("# Notes\n\n- [x] done\n")
//	stream := marksani.NewStream("message-7", bytes.NewReader(text), sink)
//	err := stream.Feed(text)
//	if err == nil {
//		err = stream.Finish()
//	}
//
// # Stream lifetime
//
// A Stream has one writer: no two of its methods may run at the same time,
// and a sink does not call them. Separate streams are independent and may run
// concurrently.
//
// NewStream takes no Options or one and panics on more. Options only adds
// diagnostics to diagrams; it never changes parsing, roles, safety policy or
// limits.
//
// Feed consumes the next chunk. A chunk may end anywhere, including inside a
// UTF-8 sequence or a CRLF ending, and its end never closes a line or the
// message. An empty chunk does nothing. The stream publishes only bytes that
// it reads back from the SourceStore, so the host retains a chunk in the
// store before it feeds the chunk.
//
// Feed publishes only when it seals blocks, and the sink receives that patch
// before Feed returns. Its Tail keeps what is left of the bytes that an
// earlier patch covered and never takes in newly fed bytes, so a client that
// shows text while it is being written calls Preview itself, when its display
// is ready. Each Preview parses the unsealed bytes again, at most 8 KiB of
// them as Markdown, so request it at the display refresh rate and not after
// every chunk. A Preview delivers nothing when the last patch already covers
// every fed byte. A Feed that seals can publish a patch that stops short of
// the last fed byte, and a Preview with no byte fed since then publishes the
// rest. A client that prints only finished blocks never calls Preview.
//
// Finish supplies the end of the message. It seals every accepted byte and
// delivers one final patch, also for an empty message. After Finish returns
// nil, Feed, Preview and Finish return ErrFinished and deliver nothing.
//
// # Sealed blocks and the live tail
//
// A view is the sealed blocks followed by the tail. The sink is synchronous:
// a patch is complete before the call that produced it returns.
//
// A sealed block is final. No later byte changes it, each one is delivered
// once, and they arrive in source order. The tail is the unsealed suffix of
// the message that a patch advertises. The Tail of every patch replaces the
// previous tail, also when it is empty. A tail block may grow, shrink, change
// Kind or disappear.
//
// A blank line outside an open construct seals the paragraphs, headings and
// rules before it, and a closing fence seals a top-level code block. A list,
// quote, table, indented code block or HTML block waits for a line that shows
// it has ended. A reference link waits for its definition, for at most
// 16 KiB. A $$ or \[ alone on its line holds every following line until
// its closing delimiter, a line that starts a heading, quote, list,
// fence or HTML block, a forced split or Finish. A CR at the end of a
// chunk is provisional: it ends a line once the next byte is not LF.
//
// Each boundary is checked against the parser. After a disagreement nothing
// more is sealed until Finish, even across the 64 KiB split: the later blocks
// stay in the tail and in memory, and the first of them carries
// ReasonBoundaryDisagreement when it seals.
//
// # Generations, revisions and block IDs
//
// NewStream names the message with a generation, and every patch repeats it.
// A replaced message is a new stream with a new generation. A client drops
// the patches of a generation it no longer shows.
//
// The first patch of a generation has Base zero. Every later patch has the
// Revision of the view it applies to as its Base, and Revision is Base plus
// one. A patch whose Base differs from the revision of the view was not
// produced for that view.
//
// Through is the number of fed bytes the view accounts for. It never
// decreases and the final patch has Through equal to the bytes fed. From the
// end of the previously sealed blocks, the top-level blocks of Sealed followed
// by Tail cover every byte up to Through, in source order and without overlap.
//
// The ID of a top-level block is the generation, a '#' and the decimal
// Span.Start. A block that starts at the same byte keeps its ID while it is in
// the tail, when it grows and when it is sealed. IDs are unique among the
// top-level blocks of a view, the ID of a sealed block is never delivered
// again, and Children have no ID.
//
// # Byte spans and copy
//
// A Span is a half-open byte interval of the original message. Offsets count
// bytes: both bytes of a CRLF ending and every invalid byte. They are never
// rune indexes, UTF-16 units or screen cells.
//
// Text is for display only. Copy from the bytes the host retained:
//
//   - A run copies as source[run.Span.Start:run.Span.End]. Its spelling is
//     preserved: both bytes of a CRLF ending, the whole entity or escape, and
//     the marker and line ending of a break.
//   - Inside a Text run, each character owns the bytes it displays. A
//     character of plain text owns its encoding. A line ending, a decoded
//     entity or escape, a run of invalid bytes or a replaced character owns
//     all of its bytes. A selection endpoint inside such a unit moves to the
//     edge of the unit: selecting part of plain text copies those bytes, and
//     selecting part of an entity copies the entity.
//   - An InlineCode, InlineFormula, SoftBreak, HardBreak or Image run copies
//     whole. When Body is set, an InlineCode or InlineFormula run copies its
//     content as the concatenation of the Body ranges.
//   - The TeX of a Formula block and the source of a Diagram or CodeBlock are
//     the concatenation of their run spans, without fences, delimiters,
//     indentation or quote prefixes.
//   - A selection across runs copies from the first byte it maps to, to the
//     last, which includes the markup between them and nothing outside.
//   - A block copies by Block.Span, which includes its markers and other
//     hidden syntax.
//   - A message copies as all of its bytes.
//
// # Blocks
//
// Kind decides which fields of a Block carry content; the others are zero
// values. A client that meets a value it does not know shows the bytes of the
// block as plain text.
//
// Block.Span is the outer range of the block. It starts at the first marker or
// character and ends after the last line of the block. It includes hidden
// syntax. Top-level blocks tile the source: Trivia owns the blank lines and
// link reference definitions between other blocks. Children lie inside the
// Span of their container, in source order, and Runs are in display order.
//
// A fenced CodeBlock carries the first word of its info string as Language
// and its body as Runs. A closed mermaid or d2 fence of at most 16 KiB,
// counting both fence lines, is a Diagram. A Diagram that the Options
// cannot show keeps its exact source and carries ReasonEngineAbsent, or
// ReasonImagesAbsent for a d2 diagram whose host cannot place images.
//
// A paragraph that holds only display math is a Formula block. Fence reports
// whether a CodeBlock, Formula or Diagram has its authored closer; the end of
// the message never supplies one. A closing run that is still being written
// stays out of a previewed code body until a newline or the end decides it.
//
// A TableCell carries the alignment of its column. A table pads a short row
// with cells whose Span is empty and keeps the cells of a long row, with
// ReasonExcessCells on the table. A ListItem carries its task state in Task;
// a task is state, not an action.
//
// A Literal block carries readable source in Text runs. Marksani publishes one
// for a raw HTML block, for a link reference definition beyond its limit, when
// a region reaches a limit and when block ranges cannot be put in source
// order. Its Diagnostics name the limit.
//
// # Math
//
// Math is written $x$, $$x$$, \(x\) or \[x\]. A dollar pair needs no space
// inside its edges and no digit after its closer, so prices stay text. An
// unclosed single dollar is math only with a command or script in it. Display
// math does not contain a blank line: one splits it into two paragraphs.
// Because \[ and \( open math, a backslash before a bracket does not show a
// literal bracket in this dialect.
//
// # Repairs
//
// Unfinished syntax keeps its most plausible reading, both in the tail and
// after the message ends. Each run carries a Grade and, above Exact, the
// Reason: unclosed code spans and emphasis are completed (High), an unfinished
// link or image shows its label with no target (Medium), unfinished math is
// High or Medium, an open fence is High and a table without a delimiter row
// after consistent rows is read as a table (Medium). A delimiter with no
// defensible reading stays literal text with grade Unsure. A repair never adds
// source bytes, a target or a closer.
//
// # Runs
//
// Run.Text is valid UTF-8 with entities and escapes decoded, every line ending
// shown as one newline (a space inside InlineCode), each contiguous run of
// invalid bytes replaced by U+FFFD, and each control or bidi character other
// than tab and newline replaced by U+FFFD. Text is data: never markup, an
// escape sequence or permission to act.
//
// Raw HTML is never interpreted. An HTML block is a Literal block and inline
// HTML is a Text run, and both show the source as written. A client escapes it
// like any other Text.
//
// A run inside a link has the Linked style, also when the link has no usable
// target. Only a validated absolute HTTP or HTTPS destination fills Link or
// ImageURL. Every other destination leaves the field empty and the text
// inert. Marksani never opens a link and never loads an image. Group the runs
// of one link by LinkStart, which is the byte of its opening bracket or angle
// bracket. Read LinkStart only where Link is not empty, because a link may
// open at byte zero.
//
// # Limits
//
// Marksani bounds its work on untrusted input with fixed limits. No option
// enlarges or disables them, and reaching one never fails the stream. Unsealed
// source is split after 64 KiB at the last complete line, or inside one long
// line at the last complete character; the split carries ReasonRegionLimit,
// the rest of a long line and an open code fence continue across it, and link
// definitions do not reach across it. A region that nests deeper than 32
// levels or has more than 16,384 nodes, 256 columns, 4,096 table cells or 256
// diagnostics, or that exhausts its work allowance, is published as one
// Literal block. The work allowance of a region is 128 steps per byte plus
// 1,024. A region whose reference links resolve is read a second time and gets
// 48 more steps per byte for it. Resolving a citation charges its
// destination and title bytes to the citing region. Unfinished syntax is
// repaired only while the repair leaves 8 steps per byte for the rest of
// the region, and otherwise stays text. The first 1,024 link definitions
// or 64 KiB of their labels, targets and titles are kept. A preview parses
// at most 8 KiB as Markdown and shows the rest as Literal source. Each
// value is an exported constant, such as MaxRegionBytes, and part of the
// dialect; dialect.md describes every limit.
//
// # Errors
//
// Use errors.Is. After a successful Finish every call matches ErrFinished.
// A SourceStore that does not return bytes the stream was already fed, and a
// Sink that returns an error, end the stream: the call returns an error that
// matches ErrSource or ErrSink and ErrFailed, unwraps to the error the store
// or sink returned, and comes back from every later call. Delivery stops
// there and is not retried.
//
// To resume, the host starts a stream with a new generation on the same
// SourceStore, feeds the retained bytes as one chunk, calls Finish, and
// replaces its view with the patches that stream delivers. Sealed blocks
// never change, so the rebuilt view starts with the same blocks as the sealed
// ones it replaces; only their IDs differ with the generation. A host that
// cannot replace what it showed, such as one that printed rows, skips as many
// leading blocks as it has printed.
//
// # Compatibility
//
// This is v0. A minor release may change the Go API and says so in its
// release notes. A patch release preserves the blocks of every corpus input.
// Roles, limits, grades and reading rules belong to the dialect: a change to
// them changes DialectRevision. Revision 1 is the first published dialect.
// Persist the source bytes, not blocks. The file dialect.md states the
// dialect and CHANGELOG.md the changes of each release.
package marksani
