# CI checks the published binaries

**Role.** The GitHub Actions workflows `.github/workflows/binaries.yml`, `codeql.yml`, `release-review.yml` and `release.yml`.

**Goal.** Prove that every published binary gives the findings that the user paths describe on its own operating system and CPU with the Gapps vocabulary, and that the committed binaries are the ones that were approved for publishing.

**Trigger.** A pull request, a push to `main` or a manual run starts `binaries.yml`. A push to `main` that changes `gapps-brand/bin` or `gapps-brand/vocabulary` starts the release review, and a tag `v*` starts the release.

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

Nothing is published by a workflow alone. The path from a new upstream release to a published binary has these stages. The only human approvals are the pull request to this repository and the environment `release` here.

```mermaid
flowchart TD
    D[Wednesday 03:00 UTC, regexp-checker downloads Go, zig and PCRE2] --> V{Checksum and signature match?}
    V -- no --> S1[Stop, nothing is written]
    V -- yes --> B[Build every binary, C compiler warnings are errors]
    B --> T[Tests and scans, every finding fails]
    B -- fails --> F[Issue with the log excerpt in regexp-checker, nothing is passed on]
    T -- fails --> F
    T --> PR[Pull request to brand-book with gapps-brand/bin and SHA256SUMS]
    PR --> RC{Required checks pass in brand-book?}
    RC -- no --> S2[Not merged]
    RC -- yes --> A{Thursday, a maintainer approves the pull request?}
    A -- no --> S3[Not merged]
    A -- yes --> M[Merge to main]
    M --> G[Release review draws the note and a human approves the tag in the environment release]
    G --> P[release.yml attests the binaries and publishes them with SHA256SUMS]
```

The stages before the pull request are described in the CI path of regexp-checker.

## Decisions

Each decision here has its reason, so that a reader can reproduce it. The security policy states the same decisions from the security side.

### Release cadence

Upstream projects release on Tuesday in California time. The Wednesday run at 03:00 UTC updates everything to the latest release and tests it. Dependabot picks a GitHub Action or Go module only when it is at least seven days old, so such a release of Tuesday is picked on the Wednesday of the following week. On Thursday a human reads the test results and approves publishing. The seven days apply to Dependabot only, because zizmor's dependabot-cooldown audit requires them. The Go toolchain, zig and PCRE2 have no age limit, and the Wednesday to Thursday review is their cooldown. The reason for the fixed days is that a security fix reaches a binary only through a rebuild, so everything updates automatically to the latest, and a fixed day for the human review keeps the approval deliberate and not a reaction to each upstream release. Nothing is published when it does not build or has an error, a vulnerability or a warning.

### Findings policy

Every scanner finding fails the check, warnings included. A scanner that is allowed to warn teaches readers to ignore it. There is one exception. An OSV or NVD entry whose affected functions are only `pcre2_*_16` or `pcre2_*_32` is not applicable, because the build compiles `PCRE2_CODE_UNIT_WIDTH=8` only. An entry that names any other function, or no function, fails.

### Repository split

The Go source and the CI live in the private repository regexp-checker. It builds, tests and scans. After its Wednesday tests pass, it opens a pull request to this repository that carries `gapps-brand/bin/*` and `SHA256SUMS`. This repository keeps the attestation and the release. The reason is that artifact attestations in a private repository need GitHub Enterprise Cloud, and Gapps has GitHub Team, so attestations that a public verifier can check are made only in the public repository. The attestation shows that a workflow of this repository published these bytes from this commit. It is not a claim about how the binaries were built. See [using artifact attestations](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds).

GitHub Team refuses required reviewers on environments of private repositories. The only human approval is therefore the pull request to this repository together with the environment `release` here. Regexp-checker has no approval step.

### Public logs

Logs, issues and deployment history of this repository are public. They hold no personal data, no names, no keys or secrets and no infrastructure markings. The logs of regexp-checker are private. The reason is that a public log cannot be taken back, so what is not allowed in the repository is not allowed in a log either. The repository itself is English only.

### Updates

Dependabot owns the GitHub Actions of this repository, which are pinned by full commit SHA with a version comment. The Go modules, the Go toolchain, zig and PCRE2 are updated in regexp-checker.

### Semver

Every release tag is `vMAJOR.MINOR.PATCH`. An update pull request bumps the patch number, and an own change bumps the minor number. The first tag is `v0.1.0`. A major bump is a decision of a person. `release-review.yml` computes the tag, patch when every commit since the last tag came from an update and minor otherwise.

### Required checks

The job names are read from the workflows. A branch ruleset on `main` requires these checks.

| Workflow | Job name |
| --- | --- |
| `binaries.yml` | Brand book style |
| `binaries.yml` | User paths on each of the six binaries, such as `User paths on check-linux-amd64` |
| `binaries.yml` | Vocabulary compiles with the shipped binaries on each of the six binaries, such as `Vocabulary compiles with the shipped binaries on check-linux-amd64` |
| `binaries.yml` | Binaries match their checksums |
| `codeql.yml` | CodeQL on go |
| `codeql.yml` | CodeQL on c-cpp |

The release job in `release.yml` is named Attest and publish the binaries. It builds nothing. It runs after the job Verify and test the tagged binaries.

The secrets of the update and the tag live in the repositories that use them. The checks of regexp-checker are listed in its own CI path.

## Release review

`.github/workflows/release-review.yml` starts on a push to `main` that changes `gapps-brand/bin` or `gapps-brand/vocabulary`, and by hand. Before it computes a tag it waits for the six jobs Vocabulary compiles with the shipped binaries on the commit and stops unless all six passed. It then computes the next semver tag, waits for the check runs of the commit, holds a draft release note that links the green ones in a draft GitHub release, and fails when one is not green. A second job in the environment `release` then waits for a required reviewer. After the approval it creates the tag, and the tag starts `release.yml`, which first requires the tagged commit to be on `main`, verifies the checksums and runs the user path cases on the Linux x86 binary with the JIT and with the interpreter. It then attests the binaries, attaches them with `SHA256SUMS` to the draft release and publishes it. The tag is the only way to publish, and a tag ruleset limits who can create one.

Before the approval the reviewer checks the hand-off. The pull request body names the source commit and the run id of the regexp-checker CI run. The reviewer runs the one command given in that body, `gh run download RUN -R Gapps-Oy/regexp-checker -n binaries -D DIR && diff DIR/SHA256SUMS gapps-brand/bin/SHA256SUMS` with the run id in place of RUN. The command downloads the `SHA256SUMS` artifact of that run and compares it with the `SHA256SUMS` of the pull request. A match shows that the checksums carried by the pull request are the ones that run produced. This comparison and the artifact attestation are the only evidence for the binaries. No build provenance is claimed. The check does not rebuild the binaries and does not verify that the source commit named in the body produced them.

## What blocks publishing

Any of the following stops a release. The job Vocabulary compiles with the shipped binaries is not a required check, because a vocabulary may contain any rules, odd ones included, and compiling with the binaries is not a requirement for it. Its result shows in the pull request and stops neither a merge nor a release. A failure before the hand-off in regexp-checker, such as a download whose checksum or signature does not match, a build that fails or has a compiler warning, or a failing test or scan, opens no pull request. A `SHA256SUMS` that does not match the binaries fails the checksum job. A path case on any of the six platforms whose data-model output differs from `testdata/expected`, including the interpreter run with `NO_JIT=1` on Linux and macOS, fails the paths job, and a `virhe` finding in the repository's own text fails the style job. A failing required check on the hand-off pull request, or a missing approval by a maintainer, keeps it from merging. Without the approval in the release review there is no tag, and only a tag `v*` starts `release.yml`. A tagged commit that is not on `main`, a `SHA256SUMS` mismatch or a failing Linux x86 path case in `release.yml` stops the publishing.

## Data models

The input is the case file in `testdata/cases` and the two CSV files in `gapps-brand/vocabulary`. Every binary writes the `finding` array, the fixed text and the text output. The comparison covers the data model that the user paths describe, which is the fields of each finding, the fixed text and the exit code, and not the bytes. The data models of the checker are described in the documents of regexp-checker.

## When it fails

A failing job prints the diff between `testdata/expected` and the data the binary gave. `testdata/expected` is the specification of the data model with this vocabulary, so it changes only on purpose. When the change is intended, for example a new rule or term, `UPDATE_EXPECTED=1 BINARY=../gapps-brand/bin/check-<os>-<cpu> go test ./...` in `testdata` writes the new expected data, and the diff of `testdata/expected` shows the change in the pull request. The reviewer judges from that diff whether each new, changed or lost finding is right.
