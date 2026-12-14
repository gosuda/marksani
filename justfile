set windows-shell := ["bash", "-eu", "-c"]

check:
    @files=$(find . -type d \( -name .git -o -name .worktrees -o -name vendor \) -prune -o -name '*.go' -type f -exec gofmt -l {} +) && \
        if test -n "$files"; then printf 'Run gofmt on:\n%s\n' "$files"; exit 1; fi
    go vet ./...
    golangci-lint run
    go test -race ./...
