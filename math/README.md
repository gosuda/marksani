# Reading and drawing formulas

Call `Scan(source)` on Markdown text. Each match has two half-open byte ranges. `Span` includes the delimiters and `Body` excludes them. For fenced `math`, the span includes the fence lines and their line endings. The scanner accepts LF, CRLF and bare CR. Copy with `source[m.Span.Start:m.Span.End]`. Keep the input unchanged, including line endings and invalid UTF-8.

`$...$` and `\(...\)` are inline. `$$...$$`, `\[...\]` and `math` fences use display style. A single dollar needs non-space content on the inside of both delimiters. A closing dollar before any Unicode digit or letter does not count. A single dollar before a digit starts math only if the next unescaped dollar closes it on the same line and the body contains one of `\ ^ _ = + - * / < >`. The exception is `$0$`. Thus `$5 and $6` and `$5$` stay text, but `$2+3$` is math. A single dollar before `(` or `{` does not open math. Names like `$HOME$` with two or more uppercase ASCII letters and nothing else stay text. `\$` is literal. The scanner skips backtick code, indented code and other fences. Pass the eligible text of each Markdown container separately. The scanner does not parse links, HTML or list prefixes.

`Open` means no matching closer was found. Show the source and keep it pending. Never parse a guessed closer. Scan the mutable paragraph again when it grows. A digit or letter in the next chunk can invalidate a closing `$`. For example, `$x$3` stays open. In `$x$3 and $z$`, the scanner resumes at the next unescaped dollar and returns only `$z$`. A matched backtick span also ends the search. A formula cannot cross it or close inside it. Only commit matches when the enclosing text is final.

Pass `source[m.Body.Start:m.Body.End]` to `Parse`. On success, `Formula.Source` holds those exact bytes. On refusal, `*Error` holds the same `Source`, a diagnostic `Code`, a byte `Span` relative to the body and a message. A body longer than 16,384 bytes is refused before any byte is read, with `CodeSourceLimit`. A message names an unknown command as written, or quotes it when it holds non-printing bytes, so the source and the reason can be shown together. Use `Formula.Spoken()` for a reading without fonts. For example, `\frac{a}{b}` reads as “fraction a over b end fraction”. Treat the parsed tree and its slices as read-only.

## Drawing

Load trusted OpenType bytes with `ParseFont`. Pass a `TextFace` for text and missing glyphs. `NewTextFont` takes the primary face first, then fallback faces. No fonts are embedded. The reference faces are [STIX Two Math 2.13 b171](https://github.com/stipub/stixfonts/tree/v2.13b171), Hanken Grotesk and Pretendard, all under the SIL Open Font License 1.1. To run the real-face checks, set `MARKSANI_FONT_DIR` to a directory containing `STIXTwoMath-Regular.otf`, `HankenGrotesk-400.ttf` and `Pretendard-400.otf`. The other tests build a small OpenType face in memory. The real-face checks require the recorded STIX Two Math file, version `2.13 b171` under the SIL Open Font License 1.1, with SHA-256 `3a5f3f26f40d5698b3c62dd085d48d6663696a3f80825aab8b553d5097518e8c`. One of them requires the layout of `x` to equal values recorded from that file: glyph 3354, advance 559 plus a MATH italic correction of 10 per thousand units of an em, ink from 10 units below to 479 units above the baseline and all 32 outline segments. HarfBuzz reports the glyph, the advance and the outline of that file; the italic correction comes from its MATH table.

`font.LayoutEm(formula, text, m.Display)` gives width, ascent, descent and positions in em. The origin is the left edge on the baseline. Positive y points down. `Glyphs` use the math face and its glyph IDs. `Texts` use the document face and its fallback chain. `Rules` are filled rectangles. Iterate `Boxes` for source ranges and their geometry. `Layout` with an explicit `Options.Size` also supports pixel-sized output with OpenType device corrections.

`Paths` visits the same geometry with a top-left origin. Consume each slice before the callback returns. `WriteSVG` emits outlines, not HTML or source text. `WritePNG` accepts a scale, for example 24 pixels per em. `Expression` returns parent-first semantic nodes with spoken labels and outward-rounded integer bounds in layout units. Use pixel layout for pixel hit testing.

## Limits compared with KaTeX

The [KaTeX supported functions](https://katex.org/docs/supported.html) cover more than this parser. The following are examples of differences by function group. The exact command and environment lists are in [commands.go](commands.go).

| Group | Supported here | Outside this grammar |
| --- | --- | --- |
| Fractions, roots and scripts | `frac`, `dfrac`, `tfrac`, `binom`, indexed `sqrt`, primes, limits | `genfrac`, `cfrac`, `over`, `atop`, `dbinom`, `tbinom`, `substack` |
| Accents and annotations | `vec`, `widehat`, `widetilde`, bars, arrows and braces over or under a base where defined | `cancel`, `boxed`, `overset`, `underset`, `xrightarrow` |
| Arrays and alignment | Matrix variants, `array` with `lcr` and vertical rules, `cases`, `aligned`, `alignedat`, `gathered`, `align`, `gather`, `equation`, explicit tags | `CD`, `split`, `alignat`, `darray`, `hline`, `multicolumn`, automatic numbering |
| Symbols and operators | Greek, common sets, relations, arrows, sums, integrals, named functions and `operatorname` | `oiint`, `bigstar`, `nparallel`, `leftrightharpoons`, package extensions such as `ce` |
| Style, spacing and fonts | Four math styles, `text`, `mathrm`, `mathbf`, `mathit`, `mathsf`, `mathtt`, `mathbb`, `mathcal`, `hspace` in em or mu | `mathfrak`, `mathscr`, `boldsymbol`, `color`, `textcolor`, `raisebox`, `phantom`, absolute lengths |
| Macros and external effects | No expansion, including local definitions | `def`, `newcommand`, `let`, package loading, file and shell commands, `href`, `url`, `includegraphics`, HTML commands |

A formula may contain at most 16,384 bytes, 64 nesting levels and 10,000 counted nodes. A longer body is refused before any of its bytes is read, with `CodeSourceLimit` and the exact source kept on the error. An array allows 256 rows, 256 columns and 4,096 cells. Explicit space is limited to ±10 em. Layout refuses more than 200,000 drawing items and caps stretch assemblies at 1,024 parts. PNG output is limited to 4,000,000 pixels and 16 MiB of encoded data.
