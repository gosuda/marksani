# Terminal math

Pass the original source and a view of the parsed formula (such as `formula.Term()` from `github.com/gosuda/marksani/math`) to `Linearize`. Pass nil for prose, including prices. The renderer never scans prose for math. `Cannot` returns the source as data, not as safe terminal output. Apply the host's control-character policy before printing. `Cells` measures one printable line in grapheme clusters with wide and fullwidth characters occupying two cells and ambiguous characters one.

The math adapter implements `Expression.Parts` on a view of each immutable node. Return a kind, value and ordered child views. Use `atom` for one identifier, number or operator, `operator` for a named function or operator name that needs word spacing, `symbol` for a TeX command name, `row` for a sequence and `group` for visible parentheses. Use `fraction` with numerator then denominator, `root` with radicand alone or index then radicand, and `sub` or `sup` with base then script. Nest opposite scripts for a shared base. Pass unsupported kinds such as `matrix` through without flattening. Keep operator precedence in the tree. Do not parse TeX again.

Nesting a `row` only joins sequences. The adapter must emit a `group` wherever parentheses carry meaning, as in `(a+b)×c` or `(x²)³`. The reader groups compound script bases and fraction operands. In indexed roots it groups comma-bearing sequences so that `root((x,a),b)` and `root(x,(a,b))` remain distinct. See [math/term.go](../math/term.go) and [adapter_test.go](adapter_test.go) for the full formula adapter and tests.

`Exact` preserves mathematical meaning. Both `\iff` and `\Leftrightarrow` read as ⇔ with this grade, even though the math font can draw a longer arrow for `\iff`. `Approximate` includes slash fractions, indexed roots and scripts that need explicit ASCII grouping. Represent division with a `fraction` node. A literal slash in an atom has ambiguous scope, so the reader refuses it. It also refuses invalid UTF-8, controls, format characters (including bidirectional overrides), line separators and paragraph separators. Refusal returns the original source with `Cannot`.

The reader accepts up to 32 levels including the root. Each node costs one unit plus its value length in bytes against a shared limit of 4096. Kind names can contain at most 16 bytes. The reader refuses an entire expression if any child is unsupported or exceeds a limit.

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
