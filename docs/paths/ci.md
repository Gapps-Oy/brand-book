# CI checks the published binaries

**Role.** The GitHub Actions workflows `.github/workflows/binaries.yml`, `codeql.yml` and `release.yml`.

**Goal.** Prove that every published binary gives the findings that the user paths describe on its own operating system and CPU with the Gapps vocabulary, and that the committed binaries are the ones that were approved for publishing.

**Trigger.** Pull requests and manual runs start `binaries.yml`. On pushes to main, `release.yml` calls the same checks before publication.

## Steps

The Go source, the build and the scans live in the private repository regexp-checker. This repository holds the published binaries, the cases that depend on the Gapps vocabulary and the release. The workflow `binaries.yml` runs four kinds of job.

The job Brand book style checks the repository's own Markdown with the Linux binary. The files are the tracked `*.md` files except the licence files, `NOTICE.md`, `CONTRIBUTING.md` and `testdata`. The checker exits 0 when no finding is a `virhe`, 1 when one is and 2 when a file or the rules cannot be read or a rule was too slow, so only a `virhe` finding or exit 2 fails the job. A `huomio` finding is printed and does not fail it.

The workflow starts one job named User paths for each binary on a GitHub runner of the same platform. These are Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs the Go test in `testdata/cases_test.go` with its binary, as `go test` in `testdata` with `BINARY` naming the binary. The test runs one case per user path on `testdata/cases/draft.md`, which is checked against the vocabulary in `gapps-brand/vocabulary`. The cases are findings as JSON, `--fix` on a file and on stdin, text output from a file and from stdin, and the draft with `NO_JIT=1`, which must give the same findings as with the JIT. The test compares only the data model that the user paths describe with `testdata/expected`. That is the rule, the matched text, the position, the severity, the message and the suggestion of each finding, the fixed text of `--fix` and the exit code. It does not compare bytes such as key order, spacing or the text of stderr, because the findings are feedback on prose and engines and platforms need not print identically. On Linux and macOS the job runs the cases a second time with `NO_JIT=1`, which uses the PCRE2 interpreter. The Windows jobs cover the regexp2 engine. The cases of the engine itself, which are a missing rules folder and a rule that is too slow, are tested in regexp-checker.

The job Vocabulary compiles with the shipped binaries runs once for each of the same six binaries and platforms. Each binary loads `gapps-brand/vocabulary` as it starts and compiles every pattern. A pattern that the binary cannot compile, or a syntax error, gives an error on stderr and the exit code 2, and the job fails. The job runs on every pull request and every push to `main`, so a vocabulary change is tested against the binaries that are shipped at that time.

The job Binaries match their checksums verifies every binary against `gapps-brand/bin/SHA256SUMS`.

The workflow `codeql.yml` runs CodeQL with the `security-and-quality` queries on the checker source in `go/`, once for Go and once for C and C++, which covers the cgo wrappers and the vendored PCRE2 and sljit. It starts on a pull request, a push to `main`, every Monday and by hand. Both languages use the manual build mode, and the build step compiles the cgo binary in `go/` for Linux with `go build -trimpath -buildvcs=false`, with the Go version of `go/go.mod`. The workflow has the permission `contents: read`, and each job adds only `security-events: write`. The actions are pinned by full commit SHA with a version comment. The analysis writes SARIF files and does not upload them itself. The job uploads them with a category for each language and then fails when any SARIF run holds a result, so every finding fails the check, warnings included. The workflow has no suppression, no query filter, no ignored path and no configuration file that excludes anything. It does not check that `go/` exists, so it fails until the first source hand-off is merged.

## Two user rules

The expected results depend on the vocabulary, but the build of the code does not depend on the expected results.

The build of the code does not depend on any comparison of a reproducible build.

The consequence is that the build and the CI of regexp-checker never read `testdata/expected` of this repository. The cases that depend on the vocabulary stay here and test the published binaries. The build job in regexp-checker has no comparison of a reproducible build as a condition. This repository verifies the checksums of the binaries it receives, in the job Binaries match their checksums. It verifies no attestation. No workflow runs `gh attestation verify`, and attestations are created only at release by `release.yml`.

## Publish flow

A maintainer reviews the changes. For `auto/update-checker`, use the command in the pull request to compare the checksum file to the private CI artifact. Review the filtered source too.
Merge through protected main after approval and required checks. A push to a tag cannot start publication.
Main runs the style, platform cases, vocabulary and checksum jobs. All must pass. Only changes under `gapps-brand/` qualify. Changes to repository documentation, tests or the source mirror alone do not release.
The workflow finds the merged pull request for the exact commit. The first release is `v0.1.0`. Later changes default to patch. Apply one label before merge to override it.

| Label | Result from v1.2.3 |
| --- | --- |
| None | v1.2.4 |
| `release:minor` | v1.3.0 |
| `release:major` | v2.0.0 |
| `release:skip` | No release |

Conflicting labels stop the job. The serialized job attests the six files and uses the release App to create the tag on the tested commit, upload the binaries and manifest to a draft and publish it. Rerun a failed job to resume the same tag. A published version stays unchanged. An older commit already covered by a newer release is skipped.

### Setup

Install a private release App only on brand-book with Contents write access. Set repository Actions secrets `RELEASE_APP_CLIENT_ID` and `RELEASE_APP_PRIVATE_KEY`. Restrict creation of `v*` tags to that App and keep updates and deletions blocked in a separate rule without bypass. Protect main with a required approval, dismissal of stale reviews and required binary checks. Keep release credentials separate from the hand-off App. No release environment approval is needed.

### Findings policy

Every scanner finding fails the check, warnings included. A scanner that is allowed to warn teaches readers to ignore it. There is one exception. An OSV or NVD entry whose affected functions are only `pcre2_*_16` or `pcre2_*_32` is not applicable, because the build compiles `PCRE2_CODE_UNIT_WIDTH=8` only. An entry that names any other function, or no function, fails.

### Repository split

The Go source and the CI live in the private repository regexp-checker. It builds, tests and scans. After its main checks pass, it opens a pull request to this repository that carries `gapps-brand/bin/*` and `SHA256SUMS`. This repository keeps the attestation and the release. The reason is that artifact attestations in a private repository need GitHub Enterprise Cloud, and Gapps has GitHub Team, so attestations that a public verifier can check are made only in the public repository. The attestation shows that a workflow of this repository published these bytes from this commit. It is not a claim about how the binaries were built. See [using artifact attestations](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds).

### Public logs

Logs, issues and deployment history of this repository are public. They hold no personal data, no names, no keys or secrets and no infrastructure markings. The logs of regexp-checker are private. The reason is that a public log cannot be taken back, so what is not allowed in the repository is not allowed in a log either. The repository itself is English only.

### Updates

Dependabot owns the GitHub Actions of this repository, which are pinned by full commit SHA with a version comment. The Go modules, the Go toolchain, zig and PCRE2 are updated in regexp-checker.

## Data models

The input is the case file in `testdata/cases` and the two CSV files in `gapps-brand/vocabulary`. Every binary writes the `finding` array, the fixed text and the text output. The comparison covers the data model that the user paths describe, which is the fields of each finding, the fixed text and the exit code, and not the bytes. The data models of the checker are described in the documents of regexp-checker.

## When it fails

A failing job prints the diff between `testdata/expected` and the data the binary gave. `testdata/expected` is the specification of the data model with this vocabulary, so it changes only on purpose. When the change is intended, for example a new rule or term, `UPDATE_EXPECTED=1 BINARY=../gapps-brand/bin/check-<os>-<cpu> go test ./...` in `testdata` writes the new expected data, and the diff of `testdata/expected` shows the change in the pull request. The reviewer judges from that diff whether each new, changed or lost finding is right.
