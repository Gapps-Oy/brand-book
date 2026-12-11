# CI checks that every binary gives the same output

**Role.** The GitHub Actions workflow `.github/workflows/binaries.yml`.

**Goal.** Prove that every shipped binary behaves the same on its own operating system and CPU, and that the committed binaries come from the source in `go/`.

**Trigger.** A pull request, a push to `main` or a manual run.

## Steps

The workflow starts one job per binary on a GitHub runner of the same platform: Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs `testdata/run.sh` with its binary. The script runs one case per user path on `testdata/cases/draft.md`: findings as JSON, `--fix` on a file and on stdin, text output from a file and from stdin, a missing rules folder and a rule that times out. It compares stdout, stderr, the fixed file and the exit code of every case with `testdata/expected`, after turning Windows line ends into Unix ones, so a job fails both when a binary is wrong and when one platform differs from the others.

Other jobs rebuild every binary and require the committed files and `SHA256SUMS` to match, scan the Go module with govulncheck, run `go test` and check the repository's own Markdown with the Linux binary.

## Data models

The input is the case files in `testdata/cases` and the two CSV files, or the rules in `testdata/rules-timeout` for the timeout case. Every binary writes the `finding` array, the fixed text and the text output, and the comparison is on the whole bytes. See [data models](data-models.md).

## When it fails

A failing job prints the diff between `testdata/expected` and the binary's output. When the change is intended, for example a new rule or term, `testdata/run.sh gapps-brand/bin/check-<os>-<cpu> --update` writes the new expected output, and the diff of `testdata/expected` shows the change in the pull request. The reviewer judges from that diff whether each new, changed or lost finding is right. The output no longer has to match the Python checker it was ported from.
