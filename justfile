set windows-shell := ["bash", "-eu", "-c"]

check:
    @files=$(find . -type d \( -name .git -o -name .worktrees -o -name vendor \) -prune -o -name '*.go' -type f -exec gofmt -l {} +) && \
        if test -n "$files"; then printf 'Run gofmt on:\n%s\n' "$files"; exit 1; fi
    go vet ./...
    @if command -v golangci-lint >/dev/null; then golangci-lint run; else printf 'golangci-lint not installed; skipping lint\n'; fi
    go test -race ./...
