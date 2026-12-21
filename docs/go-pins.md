# Go toolchain updates

**Propose Go updates** runs daily at 04:23 UTC. To retry, use **Run workflow**
on the default branch. The job compares the three module directives with the
[Go release list](https://go.dev/dl/?mode=json). It stops if the index is
unavailable, a pin is invalid, or any pin is newer than the latest stable release.

The repository must allow GitHub Actions to create pull requests. The job uses
the built-in token, opens at most one PR per release and leaves merging to a
reviewer. A writer must select **Approve workflows to run** for the
[checks on an automated PR](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow).
Require **Check** on Linux, macOS and Windows before merging. Linux also runs
the D2 and Mermaid race tests.

If PR creation fails after the push, fix the reported error and retry. The job
reuses the remote branch only if its tree matches the planned update. It never
rewrites that branch. Reopen a closed PR to resume its review.

Run the release selection tests offline with `go test ./internal/cmd/gopins`.
