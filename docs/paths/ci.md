# CI checks every binary against Python

**Role.** The GitHub Actions workflow `.github/workflows/binaries.yml`.

**Goal.** Prove that every shipped binary gives the same findings as the Python checker on its own operating system and CPU.

**Trigger.** A pull request or a push to `main` that changes `gapps-brand/`, `go/` or the workflow, or a manual run.

## Steps

The workflow starts one job per binary on a GitHub runner of the same platform: Windows x86 and ARM, Linux x86 and ARM, and macOS ARM. Each job runs the Python checker and the binary with `--json` on every Markdown file of the repository and compares the two arrays. It then builds a file that holds every `oikea_muoto` term in prose, code, links and comments and requires `--fix` on a file, `--fix` on stdin and a check on stdin to give the same bytes as Python, line ends included. The job fails when they differ.

## Data models

The input is the repository's Markdown files and the two CSV files. Both checkers write the `finding` array, and the comparison is on the whole array, field by field and in order. See [data models](data-models.md).

## When it fails

A failing job names the platform whose binary differs. The cause is found by running both checkers on the same file and comparing the findings, as `compare.py` in the benchmark repository does, and fixed in `go/main.go` before `go/build.sh` rebuilds the binaries.
