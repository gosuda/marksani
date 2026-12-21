# Regenerate the reference examples

Run `go run ./internal/corpus/cmd/convert` at the repository root. The converter
checks both downloads against the pins in `testdata/corpus/NOTICE`, writes the
results to `testdata/corpus/.convert`, then reads both files with the corpus
loader before replacing either reference file.

The staging directory excludes concurrent converters. The two renames do
not constitute an atomic snapshot for readers. Run tests after generation
finishes. If the second replacement fails, the converter restores the first
file and returns an error.

## Recovery

An interrupted process or failed rollback can leave the staging directory
in place. Check that no converter is running. Inspect the working tree and
retain any local edits, including the old CommonMark file in
`.convert/commonmark.previous` if present. Move the staging directory outside
the corpus directory, rerun the command and check both outputs with
`git diff --exit-code -- testdata/corpus`. The command never resumes a
partial download.
