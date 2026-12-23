# Marksani dialect

This is what a client can rely on: how Marksani reads source bytes, what it publishes and where it stops. It describes `DialectRevision` 1. The Go API reference is in the [package documentation](doc.go).

Each rule family below names the checked examples that hold it, in [dialect_examples_test.go](dialect_examples_test.go). Case IDs such as `healing-4` are rows of the [example corpus](testdata/corpus/README.md).

## Compatibility

Marksani is at v0.

- A minor release may change the Go API. Its release notes say how.
- A patch release keeps the blocks of every corpus input: the same structure, text, spans, grades, reasons and diagnostics.
- `DialectRevision` changes whenever a role, a limit, a grade or a healing rule changes.
- Persist the source bytes, not blocks. Re-read them with the release you run.

The same bytes give the same sealed blocks however they are split into chunks and however often the client previews. A limit or unsupported syntax produces a diagnostic, never a stream error.

## Base syntax

CommonMark with tables, task lists, `~~strikethrough~~`, CJK-aware emphasis and math. LF, CRLF and bare CR end a line. Invalid UTF-8 bytes are displayed as U+FFFD.

- Strikethrough takes exactly two tildes on each side. A single tilde is text, so `100~200` stays a range.
- An asterisk next to CJK punctuation can still open or close emphasis, so `**(주)**삼성` is bold. Underscores keep the CommonMark word rules.
- Only `<…>` autolinks are links. A bare `www.example.org` or `https://…` is text.
- There are no footnotes. `[^1]: x` is an ordinary link definition.
- A code fence with language `math`, `latex` or `tex` is code, and `\begin{…}` is text.
- Raw HTML is never interpreted. An HTML block is a `Literal` block and inline HTML is text, both showing the source.

Examples: `Example_dialectRoles`, `Example_dialectTargets`, `Example_dialectMath`; corpus rows `cjk-1` to `cjk-32` and `math-23` to `math-26`.

## Blocks and runs

A patch holds sealed blocks and the live tail. `Block.Kind` is one of:

| Kind | Content |
| --- | --- |
| `paragraph` | `Runs` |
| `heading` | `Level` 1 to 6, `Runs` |
| `rule` | none |
| `quote` | `Children` |
| `unordered_list`, `ordered_list` | `list_item` children, `Tight`, `StartNumber` when ordered |
| `list_item` | `Task` (`open`, `done` or empty), `Children` |
| `code_block` | `Language`, `Fence` (empty for indented code), body `Runs` |
| `formula` | display math on its own line: `Fence`, TeX `Runs` |
| `diagram` | a closed `mermaid` or `d2` fence: `Language`, `Fence`, source `Runs` |
| `table` | one `table_header` then `table_row` children, each with `table_cell` children carrying `Align` and `Runs` |
| `literal` | readable source: raw HTML, a definition beyond its limit, a region at a limit, or blocks whose ranges cannot be ordered |
| `trivia` | no content; owns blank lines and link definitions between other blocks |

A run is `text`, `code`, `soft_break`, `hard_break`, `image` or `formula`, with `Style` bits `Strong`, `Emphasis`, `Strike` and `Linked`. A client that meets an unknown kind or reason shows the block's source bytes as plain text.

Only a validated absolute HTTP or HTTPS target, with a host and without user information, fills `Run.Link` or `Run.ImageURL`. Every other target leaves them empty. Every run inside a link has the `Linked` style, also when the link has no usable target, so a client can show that the source was a link without offering an action. A standalone image run does not have it; an image inside a link does, because it is a run inside that link. Images are inert: Marksani never loads one.

Examples: `Example_dialectRoles`, `Example_dialectTables`, `Example_dialectTargets`.

## Spans and copy

A `Span` is a half-open byte range of the original message. It counts bytes, including both bytes of CRLF and every invalid byte. It is never a rune, UTF-16 or cell offset. `Run.Text` is for display only; copy from the retained source.

- A block copies `source[Block.Span.Start:Block.Span.End]`, which includes its markers and other hidden syntax. Top-level blocks cover the source without gaps or overlaps. Children lie inside their container.
- A run copies `source[Run.Span.Start:Run.Span.End]`, keeping its spelling: the whole entity or escape, both bytes of CRLF, the marker and ending of a break.
- Inside a `text` run each displayed character owns the bytes it came from. An endpoint inside a decoded entity or escape, a line ending, a run of invalid bytes or a replaced control or bidi character moves to the edge of that unit.
- `code`, `formula`, `soft_break`, `hard_break` and `image` runs copy whole. A run's span covers its content only, not backticks, delimiters or brackets.
- When quote prefixes or indentation split a code span or formula over lines, `Run.Body` lists the content ranges. Concatenate them to copy the content.
- Copy TeX of a `formula` block, and copy the source of a `code_block` or `diagram`, by concatenating the spans of its runs.
- A selection across runs is one continuous interval from the first mapped byte to the last, including the hidden syntax between them.
- A closing delimiter that Marksani supplies has no source: no run carries it and no copy includes it. A cell added to pad a short table row has an empty span.
- A message copies as all of its bytes.

Examples: `Example_dialectSpansAndCopy`.

## Closure and the live tail

A sealed block never changes. The tail is the unsealed suffix and each patch replaces it. The end of the message never supplies a closing delimiter.

What seals while bytes arrive:

- A blank line outside an open construct seals the paragraphs, headings and rules before it. A closing fence seals a top-level code block.
- A list, quote, indented code block or HTML block waits for a line that shows it has ended.
- A reference link waits for its definition, for at most `ReferenceWindow` bytes. It and everything after it stay in the tail meanwhile.
- A `$$` or `\[` alone on a line holds every following line until its closing delimiter, a line that starts a heading, quote, list, fence or HTML block, a forced split or `Finish`.
- A CR at the end of a chunk waits for the next byte to decide whether it is CRLF.

How unfinished syntax reads, in the tail and after `Finish`:

| Unfinished | Reading |
| --- | --- |
| Code fence | `Fence` is `open`, grade High. In the tail, a last line that could still become the closing fence stays out of the body until its newline. |
| Display formula | `Fence` is `open`; grade High. It never becomes a diagram or closed formula without its delimiter. |
| `mermaid` or `d2` fence | An open `code_block`; it becomes a `diagram` only when its closer arrives. |
| Code span, emphasis, strong, strike | Completed, grade High. |
| Link or image with a started target | The label is shown with no target, grade Medium. |
| `$x` with mathematical evidence | Inline formula, grade Medium. |
| `\(x` | Inline formula, grade High. |
| Table without its delimiter row | A table, grade Medium, once it meets the rule below. In the tail a last row still being written is included. |
| `-` or `=` under a paragraph | A Setext heading at once. |
| `<` that starts markup and has no `>` | Stays literal, grade Unsure. The inline block gets no repair, except closing a code span that opens before it. |

A `Preview` parses at most `MaxPreviewBytes` of the tail as Markdown, up to the last line end inside that window, and shows the rest as a `literal` block with `preview limit`. A preview never changes what will be sealed.

Examples: `Example_dialectLiveTail`, `TestDialectPreviewWindow`, `TestDialectPreviewFenceCloser`, `TestDialectHeldRegions`.

## Grades and reasons

| Grade | Value | Meaning |
| --- | --- | --- |
| `Exact` | 0 | Authored syntax. |
| `High` | 1 | One supported completion. |
| `Medium` | 2 | A plausible reading with positive evidence. |
| `Unsure` | 3 | No defensible reading. The delimiter stays literal text. |

A higher number is less certain. A sealed block keeps its grades.

| Reason | Where |
| --- | --- |
| `unclosed code span` | run, High |
| `unclosed emphasis` | run, emphasis, strong or strike, High |
| `incomplete link` | run, Medium |
| `unclosed formula` | run, High or Medium |
| `unclosed fence` | code body runs, High |
| `missing table separator` | table diagnostic and its runs, Medium |
| `ambiguous delimiter` | run, Unsure |
| `excess cells` | table diagnostic |
| `unordered blocks` | literal block |
| `engine absent`, `images absent` | diagram diagnostic |
| `boundary disagreement` | first block held by a disagreement |
| `source limit` | figure or formula beyond `MaxFigureBytes` |
| `definition limit` | definition shown as `literal` |
| `region limit` | a forced split |
| `preview limit` | tail beyond the preview window |
| `step limit`, `nesting limit`, `node limit`, `column limit`, `cell limit`, `diagnostic limit` | region shown as one `literal` block |

## Healing rules

A repair never adds source bytes, a target or a closer. It never changes a block that is already sealed, crosses a block boundary or edits code, fences, math or other protected syntax. When equally supported readings disagree, the delimiter stays literal.

| Rules | Behavior |
| --- | --- |
| H1–H4 | A trailing opener or half closer is completed, innermost first, before trailing spaces or an escaping backslash. `**bold*` is bold. A lone marker with no content stays text. |
| H5–H7 | A delimiter must be able to open. Underscores inside identifiers, glob-like `*` next to paths, arithmetic such as `3*9` and escaped runs stay text. Emphasis runs longer than three, and `~` runs other than two, are never completed. |
| H8 | Two runs of the same character and length that could both bind are competing, so neither is repaired. |
| H9 | CJK punctuation is authored syntax, not a repair. |
| H10 | At most `MaxRepairs` candidate repairs are parsed per region, and only while they leave `RepairReserve` steps per byte. |
| H11–H13 | An unmatched backtick span closes within its block with the opening length. Surrounding emphasis closes after it. A repair that would form a line fence is refused. |
| H14 | Fence and code content is opaque: no repair inside it. |
| H15–H18 | A link or image with a complete label and a started target shows the label. At most `MaxLinkCandidates` `](` pairs are examined per inline block. |
| H19–H20 | `$$`, `\[` and `\(` open math. A `$` pair needs no space inside its edges, and its opener is not followed by `(` or `{`. It may not close before a digit, around an all-capitals name such as `$PATH$`, or, when it starts with a digit, without an operator or before a letter. An unclosed `$` is math only with a command, `^`, `_` or, not starting with a digit, an operator. |
| H21 | Partial HTML is shown as source. |
| H22–H23 | A trailing underline is a heading at once, and `- > 42` is a quote in a list item. |
| H24 | A table without a delimiter row needs a paragraph of at least three lines that all have the same width and outer pipes, with a header of at least two distinct labels. Otherwise the lines stay a paragraph. A delimiter row makes it an ordinary table. |

Some labelled corpus rows name a different reading from revision 1:

- `healing-22` (`**Memo:**below`) and `healing-31` (` ``a`b` `) stay literal with grade Unsure.
- `healing-35` (`` `value `` followed by a blank line and `next`) completes the code span inside the first paragraph.
- `healing-61` shows partial HTML as source rather than removing it.
- `healing-64` reads `Notes` and `-` as a heading at once, and `healing-67` reads a quote.
- `tables-1` has a header and one row without a delimiter, so it stays a paragraph.

Examples: `TestDialectHealingRules` runs every labelled repair case and the rows listed above, and checks that no other `keep` or `opaque` row is repaired; `TestDialectRepairCaps`; `Example_dialectMath`; `Example_dialectTables`.

## Held regions

**References.** A reference binds forward only when its definition ends within `ReferenceWindow` bytes after the reference's opening bracket, even when both arrive in one chunk. Otherwise the label stays text for good: a sealed citation is never patched. The first definition of a label wins, and a definition binds any later reference until a forced split.

**Definition map.** `MaxDefinitions` labels or `MaxDefinitionBytes` bytes of labels, targets and titles are kept. A definition that does not fit, and the definitions after it in the same region, are shown as `literal` blocks. Resolving a citation charges the destination and title bytes to the citing paragraph's region whenever the citation is resolved while reading that region. A short paragraph citing a long destination can therefore reach the step limit from the destination alone: `[r]` citing a 1,510-byte destination is one `literal` block (`step limit`), while the same paragraph citing a 1,010-byte destination stays a paragraph. The citation allowance is earned per byte of the citing region, not per byte of the destination, and repeated citations charge again.

**Forced split.** When the unsealed source reaches `MaxRegionBytes`, Marksani splits it at the last complete line, or inside one long line at the last complete character, and marks the split `region limit`. An open code fence continues as a `code_block` with the same language until its real closer, including a fence inside a quote or list. In a preview, a last line of a continued fence that could still become its closer stays out of the body until its newline. A multi-line paragraph split at a line boundary continues as an ordinary `paragraph` with its inline syntax parsed. Only the rest of a split long line, a continued HTML block and a continued display-math block come out as `literal`. Definitions do not reach across the split. A split list can lose tightness and a split table its columns. This is a restriction of this dialect, not CommonMark.

**Boundary disagreement.** Every boundary is checked against the parser. After a disagreement nothing more is sealed until `Finish`, including at forced splits. The later text stays in the tail, the held parts stay in memory and nothing is spooled to the host, so memory and tail grow with the rest of the message. `MaxRegionBytes` still bounds each part that is parsed. The first held block reports `boundary disagreement` when it seals.

Examples: `TestDialectReferenceWindow`, `TestDialectForcedSplit`, `TestDialectHeldRegions`.

## Engines

`Options` only adds diagnostics to diagrams; it never changes parsing, roles, limits or the dialect. Without options a closed diagram keeps its exact source and reports `engine absent`. A `d2` diagram with an engine but without `Images` reports `images absent`. Painting, engines, sanitizing SVG and worker processes belong to the host.

Examples: `Example_dialectDiagrams`.

## Limits

No option enlarges or disables a limit. A region is a stretch of source read once, such as one paragraph, list or fenced block.

| Constant | Value | When reached |
| --- | --- | --- |
| `ReferenceWindow` | 16,384 bytes | The reference stays text. |
| `MaxDefinitions` | 1,024 labels | Later definitions are `literal`, `definition limit`. |
| `MaxDefinitionBytes` | 65,536 bytes | The same. |
| `MaxRegionBytes` | 65,536 bytes | Forced split, `region limit`. |
| `MaxPreviewBytes` | 8,192 bytes | The rest of a previewed tail is `literal`, `preview limit`. |
| `MaxDepth` | 32 | Syntax-tree levels, counting containers, items, blocks and inline nodes: 30 nested quotes or 15 nested list items with text fit. Beyond it the region is `literal`, `nesting limit`. |
| `MaxNodes` | 16,384 | Region is `literal`, `node limit`. |
| `MaxColumns` | 256 | Region is `literal`, `column limit`. |
| `MaxCells` | 4,096 | Cells of all tables in the region; region is `literal`, `cell limit`. |
| `MaxDiagnostics` | 256 | A region keeps up to 255 diagnostics; one slot is reserved. Beyond that it is `literal`, `diagnostic limit`. Split and disagreement notes are not counted. |
| `MaxFigureBytes` | 16,384 bytes | A `mermaid` or `d2` fence, both fence lines included, stays a `code_block`; a display formula body (with its line breaks) is `literal`; an inline formula is text. All report `source limit`. |
| `StepsPerByte` | 128 | With `BaseSteps`, the work allowance of a region. Beyond it the region is `literal`, `step limit`. Charges carry across chunks. |
| `BaseSteps` | 1,024 | Added once per region. |
| `CitationStepsPerByte` | 48 | Added per byte when a region is read again to resolve its references. |
| `RepairReserve` | 8 steps per byte | A repair that would not leave this much is not tried and the delimiter stays text. |
| `MaxRepairs` | 4 | Later repairs in the region are not tried. |
| `MaxLinkCandidates` | 8 | Later unfinished links in the inline block stay text. |

A preview gets the same allowance on its own input and never charges the final reading. Lookahead keeps at most four bytes of an incomplete character or a CR.

Examples: `TestDialectLimitValues`, `TestDialectRegionLimits`, `TestDialectFigureLimits`, `TestDialectRepairCaps`, `TestDialectReferenceWindow`, `TestDialectForcedSplit`, `TestDialectPreviewWindow`.

## Painter limits

These bound the optional packages, not the dialect.

| Constant | Value |
| --- | --- |
| `math.MaxSourceBytes` | 16 KiB |
| `math.MaxDepth`, `math.MaxNodes` | 64, 10,000 |
| `math.MaxRows`, `math.MaxColumns`, `math.MaxCells` | 256, 256, 4,096 |
| `math.MaxLayoutItems` | 200,000 |
| `math.MaxExportPixels`, `math.MaxExportBytes` | 4,000,000 pixels, 16 MiB |
| `diagram.MaxSourceBytes`, `diagram.MaxD2SourceBytes` | 16 KiB, 8 KiB |
| `diagram.MaxSVGBytes`, `diagram.Timeout` | 16 MiB, 2 s |
| `mermaid.MaxNodes`, `mermaid.MaxEdges`, `mermaid.MaxTextBytes` | 1,000, 2,000, 64 KiB |
| `termmath.MaxImageSide`, `termmath.MaxImagePixels` | 16,384, 2,000,000 pixels |
| `termmath.MaxPlacementRows`, `termmath.MaxPlacementBytes` | 4,096, 4 MiB |

The host owns process isolation: Marksani runs no worker processes, keeps no job queue, caps no memory and sets no deadline for math. `diagram.Timeout` stops waiting for an engine but cannot stop one that ignores cancellation. `diagram.Limit` caps concurrent engine calls, not waiting ones.
