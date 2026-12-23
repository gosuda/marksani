# Production mutation gate

Run it with:

```sh
just mutations
```

The harness (`mutation_test.go`, build tag `mutation`) applies one production
behavior change at a time to a copy of the real source through a `go test
-overlay` file, then runs one named oracle test. The mutant run must fail with
the recorded signal, and the same test must pass with no overlay. An anchor
that does not occur exactly once fails the harness, so a silent no-op mutation
cannot pass as a kill. Mutated copies and overlays live in the test temp
directory. The worktree is never modified.

Measured runtime on the development host: 39s cold (first build of every
mutated package), 18.2s warm for all 11 mutations plus their control runs.
That cost is dominated by recompiling each mutated package, so the gate is a
documented release command (`just mutations`, before tagging) rather than a
step in `just check` or the per-push CI matrix. `just check` is unchanged.

Minimized witnesses already exist as cases inside the named oracle tests.
This file records which case each mutation is expected to break.

| Mutation | Production site | Oracle test | Required failure signal | Witness case |
|---|---|---|---|---|
| commit on any blank | `internal/commit/scanner.go` `openLine`: container blank returns `Separator` instead of holding | `TestLists` (`internal/commit`) | `held` | `- a\n\n  b\n\nafter\n` |
| count a feed as EOF | `stream.go` `Feed`: `scanner.Finish` runs at every feed | `TestStreamCommitsParagraphsButKeepsRevisableBlocks` | `wrong stable prefix` | pending ` ```\ncode\n\n ` open fence |
| reuse a sealed slice | `region.go` `reuse`: sealed parsed doc reused even when the cut carries bindings | `TestHeldPreviewKeepsTheCitationOfItsScope` | `sealed [], want [http://held.example]` | disputed prefix, held `[x]` definition |
| bind an expired label | `internal/commit/queue.go` `resolve`: window check `d.End <= ref.Start+Window` removed | `TestExpiry` (`internal/commit`) | `end 16385` | definition ending 16385 bytes after the reference |
| pin `[t](dest)` | `internal/grammar/boundary.go` `Inspect`: every `ast.Link` recorded as a window-bound reference | `TestReferenceEvidence` (`internal/commit`) | `pinned:` | `[t](dest)` |
| disable a work charge | `internal/work/meter.go` `Charge`: always succeeds, never counts | `TestCarry` (`internal/work`) | `want stop` | `charge(1151), charge(128), charge(129)` witness |
| pair lone tildes | `internal/heal/analyze.go` `legalLength`: single tilde accepted as strike delimiter | `TestTildes` (`internal/heal`) | `"~x~ ~~~y~~~" edits:` | `~x~ ~~~y~~~` |
| drop a mapped byte | `internal/grammar/boundary.go` `Normalize`: LF byte of a CRLF pair dropped from mapped output | `TestContainedFencesAreDiagrams` | `Language:d2>` | `> ~~~d2\r\n> a -> b\r\n> ~~~\r\n` |
| activate an incomplete link | `internal/heal/verify.go` `repair`: healed link destination no longer cleared | `TestIncompleteLinksStayInert` (`internal/heal`) | `link?</u>["a"]` | `[a](/u "ti` |
| run an open diagram | `figure.go` `fenced`/`figure`: `OpenFence` guard removed, diagram gate ignores open fences | `TestOnlyClosedSmallFencesAreDiagrams` | `is diagram, want code_block` | `~~~mermaid\ngraph\n` |
| accept a revision gap | `stream.go` `deliver`: `Revision` is `Base+2` | `TestStreamDelivery` (`internal/proptest`) | `invalid patch` | every patch of the live session (`Revision == Base+1` checked by `view.apply`) |
