# Marksani

Use the latest stable Go release for builds, libraries, tests, and examples. Check the patch release at https://go.dev/dl/ before changing a Go pin. Update the root and both diagram modules together. Do not use a release candidate or downgrade a pin to match an older local toolchain.

Run `just check` at the root. Run `go -C diagram/d2 test -mod=readonly -race ./...` and `go -C diagram/mermaid test -mod=readonly -race ./...` for the separate adapter modules. Keep engine dependencies out of the root renderer.
