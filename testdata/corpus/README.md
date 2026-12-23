# Markdown examples

`corpus.Load(os.DirFS("testdata/corpus"))` reads the families in filename order and keeps row order. Pass a directory relative to the calling test. A bad row fails the load with a filename and a one-based line number.

Each UTF-8 JSON line is one object, shorter than 64 KiB including its newline. Use unique `id` strings across all files. `source` names the origin, `license` gives its SPDX identifier, `markdown` is the exact input string (possibly empty), and `expected` is the meaning, not a screen image or serialized rendering. Do not execute or display `html` as trusted content. It records the original reference answer for specification examples, including raw markup and unsafe links.

## Meaning

A node has a `kind` and optional ordered `children`. Omitted children mean zero children. The root is `document`. Its children and those of `quote` are blocks:

* `paragraph`, `heading1` through `heading6`: inline children.
* `rule`: no children. `code_block`, `html_block` and `display_math`: string `text`, no children. Optional `info` is the code language token, not the entire fence line.
* `list` and `ordered_list`: `item` children. Ordered lists may carry a decimal `start` string (default 1). Items may mix blocks with inline children for tight lists.
* `table`: `head` and optional `body`, each containing `row` nodes. Rows contain `header` or `cell` with inline children and optional `align` (`left`, `center`, `right`).

Inline kinds:

* `text`, `code`, `html` and `math` carry string `text`. Soft breaks are newlines in text. A hard `break` stands alone. Code blocks keep the reference answer's trailing newline. Math excludes delimiters and the line breaks separating them from the formula.
* `emphasis`, `strong`, `strike`, `link` and `pending_link` contain inlines. `image` and `pending_image` carry alt `text`. Only complete links and images carry `destination` (required, possibly empty) and optional `title`.
* `checkbox` carries boolean `checked`.

## Profiles

`commonmark` and `gfm` record the upstream dialects, not instructions to apply both dialects simultaneously. The pinned GFM examples use double tildes for strikes. The `cjk` profile leaves single tildes alone. Rows 1 through 15 cover emphasis, 16 through 30 cover tilde ranges and strikes, and 31 and 32 are extra controls. `math` covers complete inputs with math enabled, including currency, escape, length and opaque-region guards. `fences` and `tables` exercise model output beyond the specifications.

`healing` records provisional stream suffixes. Compare these trees before end of input only. In healing-64, H22 suppresses a tentative one- or two-character setext underline while the next character might start a list item. At end of input, Notes followed by a lone hyphen is a level-two heading. Three hyphens already form a complete underline in healing-65. Each `rule` has a `role`: `heal` for an intended repair, `keep` for a counterexample and `opaque` for a protected look-alike. `confidence` is `high` or `medium` for a repair and `literal` for no repair. Literal means ordinary Markdown still applies. Other families can mark repairs with a rule and confidence without a role. No repair changes the input bytes.

| Rules in order | Subject |
| --- | --- |
| H1, H2, H3, H4 | nested emphasis, trailing spaces, partial closer, lone marker |
| H5, H6, H7, H8 | flanking, intraword stars, escaped runs, competing openers |
| H9, H10 | CJK punctuation and ranges, delimiter work limit |
| H11, H12, H13, H14 | code runs, block boundaries, closer order, opaque fences |
| H15, H16, H17, H18 | pending images and links, missing destination opener, balanced parentheses, surrounding emphasis |
| H19, H20, H21 | display math, inline math, incomplete HTML |
| H22, H23, H24 | tentative setext underline, comparison in a list, partial table |

## Renderer checks

`TestCorpusMeaning` assigns every case ID to a final-output profile or an
explicit exclusion. A new ID needs a reviewed entry. All rows still run
through the source range checks, including those excluded from the
semantic comparison.

| Rows | Final block check |
| --- | --- |
| CommonMark, CJK, fences, GFM except 621 to 631 | Compare structure and visible runs. |
| GFM 621 to 631 | Excluded because extended autolinks are disabled. |
| Tables 2 and 4 | Compare cell structure, alignment and text. |
| Table 1 | Excluded because the missing delimiter row requires H24. |
| Table 3 | Excluded because the default table syntax requires a backslash before a pipe inside inline code. |
| Math 7 to 22 | Check ordinary Markdown for these literal and protected examples. In math-19 the root leaves the dollars and newline visible. The separate math scanner can recognize a multiline formula. |
| Other math rows | Excluded because a renderer with math enabled produced the reference trees. |
| Healing | Excluded because these trees describe a provisional repair stage. The default preview and final result can both differ from a healing tree. |

The block comparison includes heading levels, list starts, task state,
code language, hard breaks, inline styles and image labels. Raw markup
counts as the source that is shown. It ignores link destinations because
the output policies differ.
It combines adjacent text runs with the same style, accounts for tight
list paragraphs and restores the reference newline in unfinished code.

## Reference data and regeneration

The CommonMark and GFM JSONL files, including their adapted trees, are separately licensed test data under CC BY-SA 4.0. See [NOTICE](NOTICE) for the pinned inputs, attribution, changes and licence text. The other families are original Apache-2.0 examples.

`just gates` scans the module zip for licences. Every `*.jsonl` or font file needs an entry in the nearest NOTICE: a paragraph that names the file, credits its maker with a copyright line or the word original, and names one of Apache-2.0, CC-BY-SA-4.0 or OFL-1.1. A licence other than Apache-2.0 keeps its file under `testdata` and its full text in `LICENSES/<identifier>.txt` beside the NOTICE.

From the repository root run `go run ./internal/corpus/cmd/convert`. The command downloads both pinned inputs, verifies their SHA-256 digests and regenerates the two files. Run `git diff --exit-code -- testdata/corpus` to check for drift. Only the pinned CommonMark examples use example numbers to distinguish authored HTML from generated tags.
