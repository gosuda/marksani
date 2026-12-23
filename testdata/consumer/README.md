# External consumer check

This module is an external consumer of `github.com/gosuda/marksani`. It imports
only the public root package, provides its own `SourceStore` and `Sink`, and
has no dependency on Dalgona or on any internal package. It lives under
`testdata/` so the root module's `go test ./...` and linter do not pick it up;
`just check` and CI run it explicitly:

```sh
go -C testdata/consumer test -mod=readonly -race -count=1 ./...
```

`main.go` feeds one whole message and finishes it. `main_test.go` covers:

- a whole feed followed by `Finish`, sealed blocks tiling the source, and
  `ErrFinished` after the stream ends;
- chunked feeds (one chunk ends inside a UTF-8 sequence) with `Preview`
  between chunks, producing the same sealed blocks as the whole feed;
- a host `SourceStore` that starts failing mid-message: `Finish` returns
  `ErrSource` wrapping the host error, and later calls return the same failure;
- a host `Sink` that refuses the first patch: `Feed` returns `ErrSink`
  wrapping the host error and the sink is not called again.

## Pre-tag replace

There is no tagged marksani release yet, so `go.mod` carries
`replace github.com/gosuda/marksani => ../..` for verification against the
working tree. At the first tag, remove the replace, require the released
version, and re-run `go mod tidy`. The replace is local to this module; no
other module in the repository uses one.

## Recorded dependencies

`go list -deps` for this module reaches, beyond the standard library and this
module itself, only the marksani root module (its public package and its
internal packages) and these goldmark v2 packages:

```text
github.com/yuin/goldmark/v2/ast
github.com/yuin/goldmark/v2/extension
github.com/yuin/goldmark/v2/extension/ast
github.com/yuin/goldmark/v2/parser
github.com/yuin/goldmark/v2/renderer
github.com/yuin/goldmark/v2/renderer/html
github.com/yuin/goldmark/v2/text
github.com/yuin/goldmark/v2/util
```

In particular it never reaches the D2 or elegant-mermaid engines,
go-text/typesetting, or golang.org/x/image: those belong to the delegated
math, termmath and diagram modules, not to the root package a consumer
imports. Reproduce with:

```sh
go -C testdata/consumer list -deps -test -f '{{if not .Standard}}{{.ImportPath}}{{end}}' . | sort -u
```

## Remaining release dependency

A rehearsal inside a disposable Dalgona checkout is not part of this module:
it depends on the Dalgona adoption work, which is separate from this
repository. This module proves the public API from a clean external module;
the Dalgona rehearsal remains a release step, not a substitute for it.
