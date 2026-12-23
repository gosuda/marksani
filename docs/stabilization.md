# Marksani stabilization plan

Fix the font callback deadlock first. Correct the Markdown cases that lose
content in parallel. Changing the line endings alone can remove a list
item, and an image label can lose the word that identifies the image.

## Scope and evidence

This proposal targets [99099bc](https://github.com/gosuda/marksani/commit/99099bcafdf2776a2c65126c45de11e2d20fc424).
The [baseline workflow](https://github.com/gosuda/marksani/actions/runs/49805762892)
passed on Linux, macOS and Windows. Linux also tested the two diagram adapters.

The local checks used a Linux source copy in an offline GOPATH.
Go 1.27.4 ran `go vet` and the existing race tests for all eight root-module packages.
The checks used dependency sources from the versions in `go.mod`, including Goldmark
v2.1.17. These are diagnostic runs. Repeat each case with the repository's
required Go version before merging a fix. The probes used the in-memory
font fixture and test engines. They do not establish behavior for every
installed font or diagram engine.

| Order | Work | Completion check |
| --- | --- | --- |
| P1 | 01 to 11 | Callbacks complete and the specific content, selections and geometry below survive. |
| P2 | 12 to 18 | Boundary cases pass alongside their ordinary and over-limit controls. |
| Contract decisions | 19 to 29 | Document the chosen behavior and test both sides of each boundary. |
| Engineering checks | 30 to 37 | Add each check to the change it protects. Keep optional dependencies outside the root module. |

Items 01 to 18 have observed inputs and results. Each expected result is
a proposed acceptance criterion. Items 17 and 18 propose more specific
fallback rules. Items 19 to 37 are follow-up work. Some cover behavior
that the library already documents.

For every short Markdown example, compare the blocks a `Stream` delivers
with independent expected values. Split the input at every byte, including
between CR and LF. Apply each new `Sealed` slice once, replace `Tail`,
and compare the final result with the batch result. Require each `Span`
to copy the expected bytes of the input. Quoted strings use Go escapes.

## P1. Fix hangs and incorrect output

### 01. Release the font lock before calling a text face

[Font.Layout](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/layout.go#L152-L178) holds `Font.mu` during
[measurement](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/layout.go#L307-L312) and [outline collection](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/layout.go#L206-L228).
Render `x`, then lay out `\text{y}` on the same font. Let the second
`TextFace.MeasureText` call `Paths` on the first layout. A five-second
child test timed out in [Font.appendOutline](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/outline.go#L8-L12)
while trying to acquire the same mutex.

Protect mutable face access inside font operations. Copy any borrowed
geometry before releasing that protection. Call application code with the
lock released. Run the reentry test in a bounded child process and require
a glyph visit. Repeat from `AppendOutline` and race concurrent layouts
against path reads on the same font.

### 02. Keep empty list items on CRLF input

`"- a\r\n-\r\n- b\r\n"` produces two items. The first absorbs the
middle marker as text. LF alone yields three items. The
[scanner](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/marksani.go#L95-L106) strips CR only for its boundary decision.
[Goldmark's marker check](https://github.com/yuin/goldmark/blob/c40a6e60696c6c66d20943a9189c70705f7ad2c3/parser/list.go#L73-L78) still sees CR.

Correct the shared parse path, preferably through a tested Goldmark fix.
If normalization is local, map every boundary back to original bytes,
including repaired UTF-8. Require three items and an empty middle selection
at `[5,8)`. Replay CommonMark cases 278, 280, 281, 283, 284 and 315 in
both line-ending forms. These six changed list structure in a sweep of
the 652 CommonMark inputs.

### 03. Preserve code, autolinks and breaks in image descriptions

For ``![use `foo` today](https://x.test)`` the HTML alternative reads
`use  today`. The image run reads `use foo today`. An autolink label
`<https://x.test>` disappears. A hard break in `"x  \ny"` contributes
literal `<br>` text to the attribute.

Use the [plain label traversal](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/inline_runs.go#L166-L199) for both
outputs. [Goldmark's HTML walker](https://github.com/yuin/goldmark/blob/c40a6e60696c6c66d20943a9189c70705f7ad2c3/renderer/html/html.go#L829-L837)
handles text leaves but misses the other leaf kinds. Encode the final
attribute once. Decode it in the test and compare it and `Image.Text`
with explicit strings. Include nested emphasis, quotes and an ampersand.

### 04. Preserve leading newlines and NUL replacements in literal HTML

Append `"\nB"`, `"\r\nB"` or `"\x00B"` to 32,768 copies of `a`.
The [fallback](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/render.go#L48-L59) opens a fresh `<pre>`. Concatenating
the elements' text after HTML parsing with parse5 returned just `B` after
the prefix in all three cases. The blocks retain `"\nB"` or `"\ufffdB"`.

Use a [CRLF-aware boundary](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/block_stream.go#L20-L31) for both outputs.
Replace NUL for display. Protect a leading newline from the HTML parser's
initial newline removal, for example with an empty inline element before
that newline. Check parsed text at offsets 32,767 through 32,769, including
a CRLF across the cut. Keep literal escaping and the next heading intact.

### 05. Keep rule ink within the exported formula

With the fixture at size 1,000, `\overline{x\hspace{-1em}}` and its
underline equivalent give a width of 500 and a rule of width −500.
`Paths` visits x = −500. [The line builders](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scripts.go#L362-L381)
use the signed advance as the rectangle width.
[Containment](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/layout.go#L206-L216) assumes the endpoints are ordered.

Keep signed advances for positioning. Derive the bar from the covered
ink interval. Require one positive-width rule over the glyph and all
path coordinates inside the output. Check SVG and PNG with the same
input. [The existing negative-space case](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/contain_test.go#L43-L65)
contains no rule, so its rule loop can pass without checking one.

### 06. Normalize inline code consistently

For ``"`a\r\nb`"`` the HTML code contains `"a\r b"` while the block
run contains `"a b"`. [The projection](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/inline_runs.go#L147-L164)
has its own CRLF handling. Use one code-span normalization rule for the
HTML and block paths. Require `"a b"` and the original span `[1,5)`.
Compare CommonMark 121, 335, 336, 337, 640 and 641 after converting LF
to CRLF. Include a tab between spaces and a multiline label. Coordinate
with 02 to avoid two source maps.

### 07. Keep an escaped pipe in the last table cell

`"a|b\n---|---\nc|d\\|\n"` ends with a cell containing `d` and a
backslash. Both outputs lose the pipe. [Goldmark](https://github.com/yuin/goldmark/blob/c40a6e60696c6c66d20943a9189c70705f7ad2c3/extension/table.go#L182-L193)
removes a terminal pipe before it scans the escapes.
Fix row tokenization at the shared parser. Require `d|` in both outputs
and `[14,17)` for the [cell selection](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/block_projection.go#L248-L266).
Appending a separate outer pipe must preserve that result. Retain an
ordinary unescaped outer delimiter as a control.

### 08. Exclude list markers from nested code selections

In `"> -\t\tx\n"` the nested code block selects `[2,7)`, including
the list marker. The run starts at byte 4. [Indent reconstruction](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/block_projection.go#L204-L216)
counts from the physical line start. Bound it by the consumed parent
prefix and account for tab padding. Require `[4,7)`, selecting `"\tx\n"`.
Repeat with CRLF, nested lists and [existing quote cases](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/container_selection_test.go#L88-L100).

### 09. Count indentation columns before scanning math

`" \t$x$"` produces a match at `[2,5)`. A tab alone and four spaces
both suppress it. [scanParagraph](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scan.go#L87-L97) checks byte
prefixes. Expand indentation to the first four-column tab stop at the
start of the paragraph. One to three spaces followed by a tab must
protect the code. Keep `$x$` visible to the scanner after an ordinary
paragraph line, as [the continuation tests](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scan_test.go#L135-L140) require.

### 10. Keep inline code out of math delimiters

In ``"$a `b$` and $c$"`` the first formula closes inside the code span
with span `[0,6)`. The [outer scanner](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scan.go#L92-L109) skips code but
[the closing search](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scan.go#L221-L230) does not.
Share the matched code intervals. End the tentative search at protected
code and resume after it. No closed match may consume the code. The
independent `$c$` must still match. Keep unmatched and escaped backticks
as controls. Avoid rescanning the whole paragraph per opener.

### 11. Read the actual SVG viewport

Return this SVG from a test engine for a closed fence.

```xml
<svg xmlns:m="urn:meta" m:viewBox="0 0 3 4" viewBox="0 0 7 8"/>
```

[The renderer](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/diagram.go#L122-L166) reports 3 by 4 because
it compares only the local name. It also accepts duplicate attributes,
a foreign root, and `0x1p+2` or `1_2` as dimensions.

Accept an unqualified root or the SVG namespace. Require exactly one
unqualified `viewBox`. Within the documented space-separated subset,
accept decimal and exponent forms with XML whitespace. Keep finite
positive dimensions. Both attribute orders must give 7 by 8. A prefixed
SVG root with `"-2 0 1e2 5.5"` must give 100 by 5.5. For invalid input
require `ErrViewBox`, original fence bytes and an empty figure.

## P2. Fix boundary cases

### 12. Count only retained matrix cells

`matrix(16, MaxColumns)` from [the existing tests](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/parse_test.go#L452-L480)
parses at 4,096 cells. Add `\\` just before `\end{matrix}` and the
parser reports `CodeLimit`. [row](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/environment.go#L135-L169)
counts a cell that [finish](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/environment.go#L185-L197) discards.
Exclude only the discarded final row. Accept both spellings with optional
whitespace or a trailing comment. Keep a real 4,097th cell over budget,
including an explicitly empty cell in a retained row.

### 13. Retain missing brace marks

Make the fixture face report no glyph for `⏞` and `⏟`. For
`\overbrace{x}` and `\underbrace{x}`, [brace](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scripts.go#L384-L400)
returns the base alone. The spoken label still announces the brace.
Use the supplied text face for a missing mark, as
[accentGlyph](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scripts.go#L349-L359) does. Verify the fallback
mark appears above or below the base. Keep the existing wide-glyph and
assembly tests for fonts that supply the marks.

### 14. Make suggested formula corrections valid

`\text{^}` suggests `\^`. Applying that suggestion gives
`CodeUnknownCommand`. [The diagnostic](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/parse.go#L923-L930)
and [escape table](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/parse.go#L873) disagree.
Generate the suggestion only for accepted escapes. For a caret without
a supported spelling, explain the restriction. Feed every suggested
escape back to `Parse` and check the resulting character and byte span.

### 15. Make terminal cell counts independent of host defaults

Setting `displaywidth.DefaultOptions.EastAsianWidth` to true changes
`α` from one cell to two for prose, an exact symbol and a refused
expression. [Linearize](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/text.go#L34-L45) uses the global
default. The [documented rule](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/README.md#L3) assigns one
cell to ambiguous characters. Use a local `displaywidth.Options{}`.
Test both host settings serially, restore the prior value, and keep
combining marks and fullwidth characters as controls.

### 16. Keep a one-byte fence language at EOF

`~~~c` produces an open block with language `c` and HTML without
`language-c`. A newline restores the class. The
[block path](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/block_projection.go#L179-L193) compensates for
[Goldmark's end-of-line check](https://github.com/yuin/goldmark/blob/c40a6e60696c6c66d20943a9189c70705f7ad2c3/parser/fcode_block.go#L51-L66).
Resolve the info string once for both outputs. Extend
[the preview tests](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/source_boundary_test.go#L58-L79) to HTML.
Cover tilde and backtick openers, empty info, `c` and `go`. An open
fence must remain open until a real closer arrives.

### 17. Avoid charging a rejected table to the cell budget

Build this 784-byte paragraph with `strings.Repeat`.

```go
src := "|**caption**" + strings.Repeat("|a", 128) + "|\n" +
    strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128)
```

The [guard](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/render.go#L135-L149) emits literal text. Removing one
body line restores the paragraph and its emphasis. The header has 129
cells for 128 columns, so [Goldmark rejects the table](https://github.com/yuin/goldmark/blob/c40a6e60696c6c66d20943a9189c70705f7ad2c3/extension/table.go#L126-L139)
before constructing body rows.

Skip the estimate only when the header provably has too many cells.
Mirror escape handling from 07. Preserve the conservative limit when
the count is uncertain. With the same 128 body lines, headers of 127
and 128 cells must still trigger fallback because the parser pads short
headers. With 127 body lines, the 128-column table is at the limit.

### 18. Define invalid UTF-8 repair at the 32 KiB cut

Append `"\xff\xffB"` to 32,766, 32,767 and 32,768 copies of `x`.
Both outputs show one, two and one replacement characters respectively.
[spill](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/marksani.go#L140-L150) splits the middle run.
[Repair](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/render.go#L37-L45) then operates independently on each piece.

Use one replacement per contiguous invalid run, consistent with the
unsplit path. Track continuation across pieces without buffering an
unbounded run. Preserve source coverage even when a continuation adds
no display text. Test two consecutive windows, actual U+FFFD, and a
valid scalar that spans a cut. Changing caller chunk sizes alone must
never change the final display.

## Contract decisions

### 19. Release ordinary comparisons at paragraph boundaries

`"x < y\n\n"` followed by 5,000 copies of `"hello\n\n"` produces
two literal pieces. [mayContinue](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/marksani.go#L109-L122) treats
every less-than sign as a reason to hold the region. Exclude a less-than
sign followed by whitespace when no other hold condition applies.
Require the first paragraph to commit before the suffix arrives. Keep
actual HTML blocks, references and open lists pending.

### 20. Recognize blank lines that contain spaces or tabs

`"first\n \n"` followed by the same suffix also becomes literal.
[endLine](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/marksani.go#L95-L107) accepts only zero-length separators.
Treat space-only and tab-only lines as separators where an empty line
already permits a commit. Use the same rule when exiting literal mode.
Test that a following heading renders and that blank lines inside an
open fence never seal it early.

### 21. Define bare CR as a line ending

`"# A\r\r# B\r"` produces one heading. LF and CRLF produce two.
Both [Markdown](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/marksani.go#L84-L93) and [math](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scan.go#L45-L52)
look for LF. After 02, handle a lone CR without counting a split CRLF
twice. Defer the decision on a trailing CR until the next byte or EOF.
Check headings, code fences and original byte ranges across all cuts.

### 22. Recover a later formula after an invalid dollar closer

`"$x$3 and $z$"` becomes one closed match whose body the parser refuses.
[The single-dollar rule](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/scan.go#L242-L245) deliberately keeps
`"$x$3"` open. Preserve that provisional behavior. In finalized text,
recover the independent `$z$` after an invalid candidate. Require the
preceding prose to survive unchanged. Test prices, escaped dollars and
Unicode digits. Reuse the intervals from 10.

### 23. Bound active diagram work after cancellation

[Render](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/diagram.go#L86-L109) stops waiting when canceled.
A channel-held test engine left one, then two, then three workers active
after three sequential cancellations. Releasing the engine returned the
count to zero. This follows the [documented contract](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/README.md#L30-L34).

Provide an opt-in engine wrapper with a shared concurrency limit. Acquire
a slot with the caller's context and hold it until `SVG` actually returns.
With capacity one, cancel the first caller after entry. A second canceled
request must never reach the engine. After release, a third must succeed.
Use channels for ordering. Keep hard resource limits in the host process
supervisor.

### 24. Define ownership of diagram output

[Figure.SVG](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/diagram.go#L140-L166) retains the engine's slice.
Reusing one buffer changed the first figure's SVG to 8 by 9 while its
saved dimensions remained 3 by 4. Specify that successful engines
transfer the returned buffer and must stop writing it. A pooling adapter
can clone at its own boundary. Keep the first figure across a second call
to each built-in engine and compare with a saved byte copy under `-race`.
Keep the existing borrowed-source contract for `LiteralError`.

### 25. Classify malformed diagram output consistently

For an empty buffer or `<svg`, [root decoding](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/diagram.go#L122-L136)
returns an XML error or EOF. Truncation after a complete opening tag
matches `ErrViewBox` as well. Give callers a common invalid-output
classification. Preserve existing `errors.Is` matches, decoder causes,
and the original bytes. Distinguish engine failure, cancellation and
output size in the same test table.

### 26. Stop renderer-owned XML work on cancellation

[Validation](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/diagram.go#L111-L138) checks the context before
decoding, then skips the whole subtree before reading dimensions.
After 11, reject a bad viewport before scanning the body. For accepted
roots, check cancellation between bounded reads and still verify the
closing element and trailing data. Cancel from a counting reader and
assert that validation stops before the last chunk. Keep the exact
16 MiB success case.

### 27. Bind image output to the detected terminal protocol

With the test environment and only `Scrolling: true`, [Detect](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/capability.go#L32-L47)
returns Unicode. Assigning `Kitty` or `ITerm` to the exported field
then lets [Encode](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/graphics.go#L47-L68) produce graphics
for a 2 by 2 image. Preserve the detected protocol privately and reject
mismatches with `ErrUnsupported` and an empty placement. Test value
copies and genuine positive replies. Preserve source compatibility for
readers of `Protocol`.

### 28. Preserve expression boundaries in terminal text

[Rows](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/text.go#L121-L146) flatten both nested forms of
`a+b×c` to the same `Exact` reading. Define a row as a sequence.
Require the adapter to emit `group` for meaningful parentheses.
[Indexed roots](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/text.go#L159-L170) also join operands with
a comma. Group comma-bearing arguments or return `Cannot`. Test
`(a+b)×c` against `a+b×c` and `root((x,a),b)` against `root(x,(a,b))`.
Keep `sin(x)` unchanged.

### 29. Keep adjacent links independently selectable

[The consumer example](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/document_consumer_test.go#L121-L142) groups
consecutive runs by destination. `[a](https://a.org)[b](https://a.org)`
therefore gives one hit target whose selection crosses markup.
Preserve a label's opening offset as its identity in the consumer
projection. Verify two selections here and one for
`[**a**b](https://a.org)`. Document the limitation before changing the
public `Run` type. URL equality alone cannot identify an authored link.

## Engineering checks

### 30. Separate fixture profiles from supported behavior

[The corpus sweep](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/document_ranges_test.go#L12-L31) checks source
ranges and UTF-8. It does not compare rendered meaning with each tree.
Classify all 818 rows by applicable output and stage. Require a reason
for every excluded profile, and reject unclassified new rows.

For example, [healing-64](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/testdata/corpus/README.md#L22-L26) describes
a paragraph preview for `"Notes\n-"`. Both default previews already
show a level-two heading, consistent with the batch comparisons.
Keep healing separate. Also classify `tables-3`, extended GFM autolinks
and `math-19` explicitly. Mutating a supported expected heading level
or a label must fail the semantic check even if all byte ranges remain valid.

### 31. Exercise repeated delivery on actual streams

[Block fuzzing](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/block_stream_test.go#L148-L185) takes two writes and
one preview before finishing. [The property suite](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/internal/proptest/check_test.go#L20-L58)
uses a synthetic line renderer. Reuse its deterministic chunk schedules
on the public stream. Include empty writes, multiple previews without
writes, skipped previews and multiple seals in one delivery.

Accumulate block deltas and compare against each accepted prefix.
Track `Through` independently of block spans because separators and
hidden syntax belong to no block. Mutate a
returned block and ensure later observations remain correct. Prove
the harness detects a dropped seal and a duplicate seal.

### 32. Test real adapters through the public renderer

The [D2](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/d2/d2_test.go#L14-L26) and
[Mermaid](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/diagram/mermaid/mermaid_test.go#L8-L19) tests call the engines
directly. In the [Linux adapter job](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/.github/workflows/check.yml#L53-L59),
create a temporary Go workspace with the three local modules and a small
consumer. Deliver a closed diagram from a `Stream` sink to `diagram.Renderer`.
Require nonempty SVG, finite positive dimensions and one layout per seal.
Verify an open fence stays in preview before EOF and a refused diagram preserves
its source. Run overlapping renders under `-race`. Leave the root module
files unchanged.

### 33. Make real-font coverage visible

[Font tests](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/bundled_test.go#L10-L40) skip when
`MARKSANI_FONT_DIR` is absent. The [workflow](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/.github/workflows/check.yml#L26-L59)
does not provision the fonts. Add a dedicated Linux check with pinned
STIX Two Math, Hanken Grotesk and Pretendard files, digests and license
records. Require the three named tests in `bundled_test.go` to run and
pass. Missing files must fail that job. Keep the ordinary development
suite independent of downloads.

### 34. Round-trip sparse sixel output

[The current round trip](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/terminal_test.go#L28-L50) uses an
opaque 129 by 67 image. Exercise [gap splitting and alpha handling](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/sixel.go#L25-L50)
with first pixels at columns 255, 256 and 510, a fully transparent band,
a partial final band and a cropped image with a larger stride. Decode the
result and compare occupied pixels. Alpha 127 must stay transparent and
128 must select the expected palette entry. Repeat through tmux.

### 35. Verify the math-to-terminal adapter

[The adapter contract](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/README.md#L3-L9) describes `Parts`.
[Tests](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/text_test.go#L10-L24) construct stand-in trees.
Add an external example that projects parsed nodes without reparsing
TeX. Check grouped scripts, fractions, unsupported matrices and a refusal
that preserves the source. Document the grade for `\iff`. The
[parser](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/math/commands.go#L124-L130) maps it to ⟺ while
[terminal tests](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/termmath/text_test.go#L90-L98) require ⇔ with
`Exact`. Specify whether equivalence of meaning permits this substitution.

### 36. Stage corpus regeneration before publishing files

[The converter](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/internal/corpus/cmd/convert/main.go#L29-L52) writes
the first family before downloading the second. Generate and validate
both in a temporary directory before replacing either file. Inject a
second-download or decode error and compare both old files byte for byte.
Test replacement failure separately, including recovery after the first
rename. Two renames alone do not make an atomic pair. Keep the existing
pinned sources, notices and digest verification.

### 37. Update Go pins together before unrelated PRs fail

[Check](https://github.com/gosuda/marksani/blob/99099bcafdf2776a2c65126c45de11e2d20fc424/.github/workflows/check.yml#L30-L45) compares all three module
pins to a moving stable release. Keep that policy. Add a scheduled
comparison with the stable release list and prepare a single update PR
when the patch version changes. Exclude prereleases, deduplicate by
target version and never lower a pin. Test no change, a newer stable
patch, and one stale adapter. Require the existing Depot matrix and
both adapter checks before merging.

## Delivery order

Start 01 independently. Pair 02 with 06 and 07 with 17. Apply the same
code-span rules to 03 after 06. Put 09 and 10 before 22, and 11 before
26. Add the relevant checks from 30 to 35 with each fix. Keep a failing
case and the fix in the same review. Leave unrelated policy decisions
out of that change.

Run the repository checks on the required Go release.

```sh
just check
go -C diagram/d2 test -mod=readonly -race ./...
go -C diagram/mermaid test -mod=readonly -race ./...
```
