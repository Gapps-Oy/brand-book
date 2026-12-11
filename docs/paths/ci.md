# CI checks that every binary gives the same output

**Role.** The GitHub Actions workflow `.github/workflows/binaries.yml`.

**Goal.** Prove that every shipped binary behaves the same on its own operating system and CPU, and that the committed binaries come from the source in `go/`.

**Trigger.** A pull request, a push to `main` or a manual run.

## Steps

The workflow starts one job per binary on a GitHub runner of the same platform: Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs its binary with `--json` on every Markdown file of the repository. It then builds a file that holds every `oikea_muoto` term in prose, code, links and comments and runs `--fix` on a file, `--fix` on stdin and a check on stdin, on that file and on the README. The outputs are uploaded, and a last job requires all six sets to be byte for byte the same once Windows line ends are turned into Unix ones.

Other jobs rebuild every binary and require the committed files and `SHA256SUMS` to match, scan the Go module with govulncheck and check the repository's own Markdown with the Linux binary.

## Data models

The input is the repository's Markdown files and the two CSV files. Every binary writes the `finding` array, the fixed text and the text output, and the comparison is on the whole bytes. See [data models](data-models.md).

## When it fails

A failing comparison names the binary whose output differs from the Linux x86 one. The cause is found by running both on the same file, and it is fixed in `go/main.go` before `go/build.sh` rebuilds the binaries. A change in what the checker finds is compared with the Python reference by `compare.py` in the benchmark repository before it is merged.
