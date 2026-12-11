# CI checks the published binaries

**Role.** The GitHub Actions workflows `.github/workflows/binaries.yml`, `release-review.yml` and `release.yml`.

**Goal.** Prove that every published binary behaves the same on its own operating system and CPU with the Gapps vocabulary, and that the committed binaries are the ones that were approved for publishing.

**Trigger.** A pull request, a push to `main` or a manual run starts `binaries.yml`. A push to `main` that changes the binaries starts the release review, and a tag `v*` starts the release.

## Steps

The Go source, the build and the scans live in the private repository regexp-checker. This repository holds the published binaries, the cases that depend on the Gapps vocabulary and the release. The workflow `binaries.yml` runs three kinds of job.

The job Brand book style checks the repository's own Markdown with the Linux binary. Every finding fails the job, `huomio` included.

The workflow starts one job named User paths for each binary on a GitHub runner of the same platform. These are Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs `testdata/run.sh` with its binary. The script runs one case per user path on `testdata/cases/draft.md`, which is checked against the vocabulary in `gapps-brand/vocabulary`. The cases are findings as JSON, `--fix` on a file and on stdin, text output from a file and from stdin, and the draft with `NO_JIT=1`, which must give the same output as with the JIT. The script compares stdout, stderr, the fixed file and the exit code of every case with `testdata/expected` after turning Windows line ends into Unix ones, so a job fails both when a binary is wrong and when one platform differs from the others. On Linux and macOS the job runs the cases a second time with `NO_JIT=1`, which uses the PCRE2 interpreter. The Windows jobs cover the regexp2 engine. The cases of the engine itself, which are a missing rules folder and a rule that is too slow, are tested in regexp-checker.

The job Binaries match their checksums verifies every binary against `gapps-brand/bin/SHA256SUMS`.

## Two user rules

The expected results depend on the vocabulary, but the build of the code does not depend on the expected results any more. The original Finnish words of the user are "Odotetut tulokset riippuvat sanastosta, mutta koodin käännös ei ole riippuvainen Odotetuista tuloksista enää."

The build of the code does not depend on the comparison of a reproducible build any more. The original Finnish words of the user are "koodin käännös ei ole riippuvainen Toistettavan käännöksen vertailusta enää."

The consequence is that the build and the CI of regexp-checker never read `testdata/expected` of this repository. The cases that depend on the vocabulary stay here and test the published binaries. The build job in regexp-checker has no comparison of a reproducible build as a condition. This repository verifies the checksums and the attestations of the binaries it receives.

## Publish flow

Nothing is published by a workflow alone. The path from a new upstream release to a published binary has these stages.

```mermaid
flowchart TD
    D[Wednesday 03:00 UTC, regexp-checker downloads Go, zig and PCRE2] --> V{Checksum and signature match?}
    V -- no --> S1[Stop, nothing is written]
    V -- yes --> B[Build every binary, C compiler warnings are errors]
    B --> T[Tests and scans, every finding fails]
    T --> R[Rebuild and compare, the build must be reproducible]
    B -- fails --> F[Issue with the log excerpt in regexp-checker, nothing is passed on]
    T -- fails --> F
    R -- fails --> F
    R --> H{Thursday, a reviewer approves the environment release in regexp-checker?}
    H -- no --> S3[No pull request to brand-book, not published]
    H -- yes --> PR[Pull request to brand-book with gapps-brand/bin and SHA256SUMS]
    PR --> RC{Required checks pass in brand-book?}
    RC -- no --> S2[Not merged]
    RC -- yes --> M[Merge to main]
    M --> G[Release review draws the note and a human approves the tag]
    G --> A[release.yml attests build provenance and publishes binaries and SHA256SUMS]
```

The stages before the pull request are described in the CI path of regexp-checker.

## Decisions

Each decision here has its reason, so that a reader can reproduce it. The security policy states the same decisions from the security side.

### Release cadence

Upstream projects release on Tuesday in California time. The Wednesday run at 03:00 UTC updates everything to the latest release and tests it. Dependabot picks a GitHub Action or Go module only when it is at least seven days old, so such a release of Tuesday is picked on the Wednesday of the following week. On Thursday a human reads the test results and approves publishing. The seven days apply to Dependabot only, because zizmor's dependabot-cooldown audit requires them. The Go toolchain, zig and PCRE2 have no age limit, and the Wednesday to Thursday review is their cooldown. The reason for the fixed days is that a security fix reaches a binary only through a rebuild, so everything updates automatically to the latest, and a fixed day for the human review keeps the approval deliberate and not a reaction to each upstream release. Nothing is published when it does not build or has an error, a vulnerability or a warning.

### Findings policy

Every scanner finding fails the check, warnings included. A scanner that is allowed to warn teaches readers to ignore it. There is one exception. An OSV or NVD entry whose affected functions are only `pcre2_*_16` or `pcre2_*_32` is not applicable, because the build compiles `PCRE2_CODE_UNIT_WIDTH=8` only. An entry that names any other function, or no function, fails.

### Repository split

The Go source and the CI live in the private repository regexp-checker. It builds, tests, scans and checks reproducibility. After its Wednesday tests pass, it opens a pull request to this repository that carries `gapps-brand/bin/*` and `SHA256SUMS`. This repository keeps the attestation and the release. The reason is that artifact attestations in a private repository need GitHub Enterprise Cloud, and Gapps has GitHub Team, so attestations that a public verifier can check are made only in the public repository. See [using artifact attestations to establish provenance for builds](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds).

GitHub Team refuses required reviewers on environments of private repositories. The only human approval is therefore the pull request to this repository together with the environment `release` here.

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
| `binaries.yml` | Binaries match their checksums |

The release job is named Build, attest and publish the binaries.

The secrets of the update and the tag live in the repositories that use them. The checks of regexp-checker are listed in its own CI path.

## Release review

`.github/workflows/release-review.yml` starts on a push to `main` that changes `gapps-brand/bin`, and by hand. It computes the next semver tag, waits for the check runs of the commit, holds a draft release note that links the green ones in a draft GitHub release, and fails when one is not green. A second job in the environment `release` then waits for a required reviewer. After the approval it creates the tag, and the tag starts `release.yml`, which attaches the binaries to the draft release and publishes it. The tag is the only way to publish, and a tag ruleset limits who can create one.

## What blocks publishing

Any of the following stops a release. A failure before the hand-off in regexp-checker, such as a download whose checksum or signature does not match, a build that fails or has a compiler warning, a failing test or scan, or a build that is not reproducible, opens no pull request. A `SHA256SUMS` that does not match the binaries fails the checksum job. A path case on any of the six platforms whose output differs from `testdata/expected`, including the interpreter run with `NO_JIT=1` on Linux and macOS, fails the paths job, and a finding in the repository's own text fails the style job. A failing required check on the hand-off pull request, or a missing approval by a maintainer, keeps it from merging. Without the approval in the release review there is no tag, and only a tag `v*` starts `release.yml`.

## Data models

The input is the case file in `testdata/cases` and the two CSV files in `gapps-brand/vocabulary`. Every binary writes the `finding` array, the fixed text and the text output, and the comparison is on the whole bytes. The data models of the checker are described in the documents of regexp-checker.

## When it fails

A failing job prints the diff between `testdata/expected` and the binary's output. `testdata/expected` is the specification of the output with this vocabulary, so it changes only on purpose. When the change is intended, for example a new rule or term, `testdata/run.sh gapps-brand/bin/check-<os>-<cpu> --update` writes the new expected output, and the diff of `testdata/expected` shows the change in the pull request. The reviewer judges from that diff whether each new, changed or lost finding is right.
