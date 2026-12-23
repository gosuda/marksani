set windows-shell := ["bash", "-eu", "-c"]

gates:
    go run ./internal/cmd/gate deps
    go run ./internal/cmd/gate licenses
    go run ./internal/cmd/gate modules

check: gates
    @files=$(find . -type d \( -name .git -o -name .worktrees -o -name vendor \) -prune -o -name '*.go' -type f -exec gofmt -l {} +) && \
        if test -n "$files"; then printf 'Run gofmt on:\n%s\n' "$files"; exit 1; fi
    go vet ./...
    golangci-lint run
    go test -race ./...
    go -C testdata/consumer test -mod=readonly -race -count=1 ./...

mutations:
    go test -tags mutation -run '^TestProductionMutations$' -count=1 -v ./internal/conformance/mutation
