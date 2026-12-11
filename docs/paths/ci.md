# CI checks that every binary gives the same output

**Role.** The GitHub Actions workflows `.github/workflows/binaries.yml`, `update.yml`, `release-review.yml` and `release.yml`.

**Goal.** Prove that every shipped binary behaves the same on its own operating system and CPU, and that the committed binaries come from the source in `go/`.

**Trigger.** A pull request, a push to `main` or a manual run. The Wednesday update, a push to `main` that changes the binaries or `go/`, and a tag `v*` start the other three.

## Steps

The workflow starts one job per binary on a GitHub runner of the same platform: Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs `testdata/run.sh` with its binary. The script runs one case per user path on `testdata/cases/draft.md`: findings as JSON, `--fix` on a file and on stdin, text output from a file and from stdin, a missing rules folder, a rule that is too slow and the draft with `NO_JIT=1`, which must give the same output as with the JIT. It compares stdout, stderr, the fixed file and the exit code of every case with `testdata/expected`, after turning Windows line ends into Unix ones, so a job fails both when a binary is wrong and when one platform differs from the others. On Linux and macOS the job runs the cases a second time with `NO_JIT=1`, which uses the PCRE2 interpreter. The Windows jobs cover the regexp2 engine.

The job Rebuild and test the tagged source of `release.yml` installs the Go and zig versions of `go/versions.env`, checks each download against its SHA-256, rebuilds every binary with `go/build.sh` and requires the committed files and `SHA256SUMS` to be identical. The build is reproducible, so a binary can be traced to its source, and any difference fails the job. The build treats every C compiler warning as an error, so that a new warning is read and not missed. The same job runs govulncheck, `go vet` and `go test` for both engines, and the job Brand book style checks the repository's own Markdown with the Linux binary.

## Publish flow

Nothing is published by a workflow alone. The Go source and its CI live in the private repository Gapps-Oy/regexp-checker. This repository keeps the committed binaries, the attestation and the release. The path from a new upstream release to a published binary has these stages.

```mermaid
flowchart TD
    D[Wednesday 03:00 UTC, regexp-checker downloads Go, zig and PCRE2] --> V{Checksum and signature match?}
    V -- no --> S1[Stop, nothing is written]
    V -- yes --> B[Build every binary, C compiler warnings are errors]
    B --> T[go vet, go test, govulncheck, CodeQL and the C library lookup, every finding fails]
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
    M --> G[Tag v* created with the App token]
    G --> A[release.yml attests build provenance and publishes binaries and SHA256SUMS]
```

## Decisions

Each decision here has its reason, so that a reader can reproduce it. SECURITY.md states the same decisions from the security side.

### 1. Release cadence

Upstream projects release on Tuesday in California time. The Wednesday run at 03:00 UTC updates everything to the latest release and tests it. On Thursday a human reads the test results and approves publishing in the environment `release`. The reason is that a security fix reaches a binary only through a rebuild, so everything updates automatically to the latest, and a fixed day for the human review keeps the approval deliberate and not a reaction to each upstream release. Nothing is published when it does not build or has an error, a vulnerability or a warning.

### 2. Who owns which update

Dependabot owns the Go modules and the GitHub Actions, which are pinned by full commit SHA with a version comment. `.github/workflows/update.yml` owns the Go toolchain, zig, PCRE2 and the musl version of zig, which Dependabot cannot update. Neither bumps what the other owns, so two pull requests never change the same line. Dependabot does not move a Go module to a new major module path, because that changes the import path. The update workflow looks up proxy.golang.org for a newer major path of each direct module and names it in the pull request body, and a person makes that change as an own change.

### 3. Findings policy

Every scanner finding fails the check, warnings included. A scanner that is allowed to warn teaches readers to ignore it. There is one exception. An OSV or NVD entry whose affected functions are only `pcre2_*_16` or `pcre2_*_32` is not applicable, because the build compiles `PCRE2_CODE_UNIT_WIDTH=8` only. `go/vulncheck-c.sh` prints such an entry with that reason and does not fail on it. An entry that names any other function, or no function, fails.

### 4. Repository split

The Go source and the CI move to the private repository Gapps-Oy/regexp-checker. It builds, tests, scans and checks reproducibility. After the Thursday approval in its environment `release`, it opens a pull request to this repository that carries `gapps-brand/bin/*` and `SHA256SUMS`. This repository keeps the attestation and the release. The reason is that artifact attestations in a private repository need GitHub Enterprise Cloud, and Gapps has GitHub Team, so attestations that a public verifier can check are made only in the public repository. See [using artifact attestations to establish provenance for builds](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds).

### 5. Public logs

Logs, issues and deployment history of this repository are public. They hold no personal data, no names, no keys or secrets and no infrastructure markings. The logs of regexp-checker are private. The reason is that a public log cannot be taken back, so what is not allowed in the repository is not allowed in a log either. The repository itself is English only.

### 6. Pinned signing keys

A download is accepted only with a signature by a pinned key. Go needs a valid signature by a subkey of the Google Linux Packages Signing Authority key `EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796`, kept in `go/go-signing-key.asc`. PCRE2 needs a signature by the maintainer key `A95536204A3BB489715231282A98E77EB6F24CA8`, kept in `go/pcre2-signing-key.asc`. zig needs a minisign signature by the zig public key in the `ZIG_PUBKEY` variable of `update.yml`. Both fingerprints are constants in `go/update-versions.sh`, so a replaced key file alone does not change who may sign.

A key is rotated only in a reviewed pull request. The pull request names the vendor page that publishes the new key, changes the key file and the constant or variable together, and needs a review by the code owners in `.github/CODEOWNERS`. The reason is that an automatic rotation would let an attacker who controls a download also choose the key that approves it.

### 7. Semver

Every release tag is `vMAJOR.MINOR.PATCH`. An update pull request bumps the patch number, and an own change bumps the minor number. The first tag is `v0.1.0`. A major bump is a decision of a person. `release-review.yml` computes the tag, patch when every commit since the last tag came from the update workflow and minor otherwise.

### 8. Required checks and secrets

The job names are read from the workflows. A branch ruleset on `main` requires these checks.

| Workflow | Job name |
| --- | --- |
| `binaries.yml` | Brand book style |
| `binaries.yml` | User paths on each of the six binaries, such as `User paths on check-linux-amd64` |
| `binaries.yml` | Binaries match their checksums |
| `security.yml` | CodeQL go and CodeQL c-cpp |
| `security.yml` | C library vulnerabilities |
| `security.yml` | Go vulnerabilities in the binaries |
| `security.yml` | Workflow security |
| `security.yml` | Shell scripts |

The jobs that need the Go source, which are CodeQL, C library vulnerabilities, Shell scripts and the rebuild in `release.yml` named Rebuild and test the tagged source, move to regexp-checker with the source. The release job is named Build, attest and publish the binaries, and the update job is named Update the toolchain and PCRE2.

The secrets are `UPDATE_APP_CLIENT_ID` and `UPDATE_APP_PRIVATE_KEY`, which hold the GitHub App that opens the update pull request and creates the tag, and `NVD_API_KEY`, which raises the NVD rate limit and is optional. The first two are read by `update.yml` and `release-review.yml`.

## Updates

`.github/workflows/update.yml` runs on Wednesday at 03:00 UTC, after the Tuesday releases in California, and by hand. `go/update-versions.sh` does the finding and verifying. It updates the Go toolchain, zig and PCRE2 to the latest release. It reads the latest Go release from go.dev, whose download page lists the SHA-256 of each file, and requires the archive to carry a valid signature by the pinned Google key. It reads the latest zig release, whose tarball must match the index checksum and carry a minisign signature by the pinned zig key, and records the musl version of zig's `lib/libc/musl` as `MUSL_VERSION`. It reads the latest PCRE2 release, whose tarball must carry a signature by the pinned maintainer key. It writes `go/versions.env`, replaces `go/pcre2` through `go/update-pcre2.sh` with exactly the files the checker compiles, sets the go directive of `go/go.mod` to the new toolchain, rebuilds and tests everything, and reports a newer major module path in the pull request body without changing `go/go.mod`.

The workflow opens or updates the pull request from `auto/update` even when a build or test step failed. The body then names the failing steps, and an issue with the log excerpt is opened. A pull request created with the default workflow token starts no workflows, so the workflow creates a GitHub App token with `actions/create-github-app-token` and opens the pull request with it, and the required checks run on it normally. Auto-merge is enabled only when every step passed, and it waits for the required checks.

## Release review

`.github/workflows/release-review.yml` starts on a push to `main` that changes `gapps-brand/bin` or `go/`, and by hand. It computes the next semver tag, waits for the check runs of the commit, holds a draft release note that links the green ones in a draft GitHub release, and fails when one is not green. A second job in the environment `release` then waits for a required reviewer. After the approval it creates the tag with the App token, and the tag starts `release.yml`, which attaches the binaries to the draft release and publishes it. The tag is the only way to publish, and a tag ruleset limits who can create one.

## What blocks publishing

Any of these stops a release.

1. A Go or zig download whose SHA-256 does not match `go/versions.env`, a zig tarball without a valid minisign signature, or a PCRE2 tarball without a valid signature by the maintainer key.
2. A build that fails, or a C compiler warning, which is an error through the cgo flags `-Wall -Wextra -Werror`.
3. A failure in `go vet`, `go test` or govulncheck, for the PCRE2 build, the `regexp2` build and the Windows build.
4. Binaries that differ from a rebuild of the source, or a `SHA256SUMS` that does not match them.
5. A path case on any of the six platforms whose output differs from `testdata/expected`, including the interpreter run with `NO_JIT=1` on Linux and macOS, or a failure of the style job.
6. A failing required check on the pull request, or a missing approval by a maintainer.
7. No approval in the release review, so no tag. Only a tag `v*` starts `release.yml`.
8. A tagged commit that is not on `main`, or a failure in the job `verify`, which repeats the rebuild, the comparison, the tests and both `testdata/run.sh` runs. Only then does the job `release` attest and publish the binaries.

## Data models

The input is the case files in `testdata/cases` and the two CSV files, or the rules in `testdata/rules-timeout` for the timeout case. Every binary writes the `finding` array, the fixed text and the text output, and the comparison is on the whole bytes. See [data models](data-models.md).

## When it fails

A failing job prints the diff between `testdata/expected` and the binary's output. `testdata/expected` is the specification, so it changes only on purpose. When the change is intended, for example a new rule or term, `testdata/run.sh gapps-brand/bin/check-<os>-<cpu> --update` writes the new expected output, and the diff of `testdata/expected` shows the change in the pull request. The reviewer judges from that diff whether each new, changed or lost finding is right. The output no longer has to match the Python checker it was ported from.
