#!/usr/bin/env bash
set -euo pipefail
root=$(git rev-parse --show-toplevel)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$root/testdata/adapters/render_test.go" "$work"
cd "$work"
export GOWORK=off
go mod init example.org/marksani-adapters
go work init . "$root" "$root/diagram/d2" "$root/diagram/mermaid"
export GOWORK="$work/go.work"
go test -race -count=1 .
git -C "$root" diff --exit-code -- go.mod go.sum diagram/{d2,mermaid}/go.{mod,sum}
