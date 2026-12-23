# Terminal math

Pass a formula from `math.Parse` to `Linearize`. It reads the parsed tree once and never parses TeX again, so the same formula drives image placement and Unicode. When the terminal cannot place an image, print `Reading.Text` and reserve `Reading.Cells`. `Cells` also measures a line of prose in grapheme clusters, with wide and fullwidth characters occupying two cells and ambiguous characters one. The renderer never scans prose for math.

The reader accepts literal symbols, numbers, `\text` without a slash, the command symbols in its table, rows, fractions, plain and indexed roots, subscripts, superscripts, primes, and `\left(` with `\right)` around one segment. Spacing commands and style switches are invisible. Any other construct, such as arrays, accents, alphabet commands, sized delimiters, tags, other fences and commands outside the table, refuses the whole formula with `Cannot`. `\sum_{i=1}^{n}` reads as `∑ᵢ₌₁ⁿ` and `f''` as `f″`.

Braces group a script base, and the reader groups compound script bases and fraction operands, so `(a+b)×c`, `(x²)³`, `x/((x+α)/2)` and `(x/2)y` keep their meaning. In indexed roots it groups comma-bearing sequences so that `root((x,a),b)` and `root(x,(a,b))` remain distinct. A named function such as `sin` keeps a space before a following letter.

`Exact` preserves mathematical meaning. Both `\iff` and `\Leftrightarrow` read as ⇔ with this grade, even though the math font can draw a longer arrow for `\iff`. `Approximate` includes slash fractions, indexed roots and scripts that need explicit ASCII grouping. Represent division with a fraction. A literal slash has ambiguous scope, so the reader refuses it. It also refuses invalid UTF-8, controls, format characters (including bidirectional overrides), line separators and paragraph separators inside any atom.

`Cannot` returns the formula source in `Text` as data safe to print: every control or format character that is not whitespace becomes U+FFFD, including bidirectional overrides; whitespace controls, line separators, paragraph separators and a CRLF pair become one space; an invalid byte becomes U+FFFD. `Fallback` gives the same printable form for a source that `math.Parse` refused, for example a body over 16,384 bytes whose error keeps the exact source. Text from this package therefore never carries a control or bidirectional character of the formula. Copy still uses the host's original bytes.

The parser bounds the tree: at most 16,384 bytes, 64 nesting levels and 10,000 nodes. The reader adds no limit of its own and refuses an expression only for a construct it cannot read.

## Evidence for image placement

Read `Capability.Protocol` to select the output path. Value copies retain the same evidence. If the field differs from the protocol selected by `Detect`, `Encode` returns an empty placement and `ErrUnsupported`. Run `Detect` again when the terminal changes.

The caller owns terminal queries, timeouts and matching replies to pending requests. `Detect` does no I/O. Supply the foreground status, outer terminal program, pixel dimensions of one cell and end-to-end scrolling evidence for the selected protocol. Leave unproved flags false. A terminal name alone never enables images.

| Terminal or layer | Evidence required | Source |
| --- | --- | --- |
| kitty and compatible terminals | Graphics `OK` for the outstanding nonzero query ID | [kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/#querying-support-and-available-transmission-mediums) |
| iTerm2 | Local `iTerm.app` and confirmed inline file support. Set `Multipart` only for multipart support. | [iTerm2 inline images](https://iterm2.com/documentation-images.html) |
| xterm with sixel | Primary DA option 4, not device class 4. Supply the verified pixel limits in SixelRaster and the current register count in SixelRegisters (at least 216). | [xterm control sequences](https://invisible-island.net/xterm/ctlseqs/ctlseqs.html) |
| tmux | One layer with a verified TmuxFrameBytes limit for the complete escaped envelope, verified outer replies and scrolling. Set `Tmux` even when TERM starts with `screen`. Set `Passthrough` only when `allow-passthrough` permits the pane: `on` for visible panes or `all` even for invisible panes. | [tmux manual](https://man.openbsd.org/tmux.1#allow-passthrough) |
| GNU Screen | No supported placement path. Set `Screen` to force text. Nested layers also use text. | [GNU Screen control sequences](https://www.gnu.org/software/screen/manual/html_node/Control-Sequences.html) |

`Capability.Encode` takes a valid Go RGBA image, available columns and rows, and a fresh nonzero kitty ID. Reserve `Rows` in the layout before painting `Graphics` at the rectangle's upper left. The spaces describe the footprint, not extra lines to append after the image. The host owns cursor restoration and should advance by the reserved rectangle, independent of protocol cursor movement. Kitty uses `C=1`. Do not replay committed output on resize. Recompute future placements with updated geometry. Terminals can evict or reflow historical images.

The output limit is 4 MiB including passthrough. Inputs are limited to two million pixels, 16384 pixels per side and 4096 rows of cells. Kitty and multipart iTerm2 split base64 at 4096 bytes. Legacy iTerm2 uses a single OSC below 1 MiB. Sixel uses a 6 by 6 by 6 color cube, treats alpha below 128 as transparent and sends one continuous DCS when enabled. Through tmux, the entire image must fit in one passthrough envelope. Composite on the desired background first for smooth antialiasing. On encoding failure use text. On partial write failure stop rather than appending a second rendering.
