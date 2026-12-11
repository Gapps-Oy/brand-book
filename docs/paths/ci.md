# CI checks that every binary gives the same output

**Role.** The GitHub Actions workflows `.github/workflows/binaries.yml`, `update.yml`, `release-review.yml` and `release.yml`.

**Goal.** Prove that every shipped binary behaves the same on its own operating system and CPU, and that the committed binaries come from the source in `go/`.

**Trigger.** A pull request, a push to `main` or a manual run. The Wednesday update, a push to `main` that changes the binaries or `go/`, and a tag `v*` start the other three.

## Steps

The workflow starts one job per binary on a GitHub runner of the same platform: Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs `testdata/run.sh` with its binary. The script runs one case per user path on `testdata/cases/draft.md`: findings as JSON, `--fix` on a file and on stdin, text output from a file and from stdin, a missing rules folder, a rule that is too slow and the draft with `NO_JIT=1`, which must give the same output as with the JIT. It compares stdout, stderr, the fixed file and the exit code of every case with `testdata/expected`, after turning Windows line ends into Unix ones, so a job fails both when a binary is wrong and when one platform differs from the others. On Linux and macOS the job runs the cases a second time with `NO_JIT=1`, which uses the PCRE2 interpreter. The Windows jobs cover the regexp2 engine.

The job Binaries match the source installs the Go and zig versions of `go/versions.env`, checks each download against its SHA-256, rebuilds every binary with `go/build.sh` and requires the committed files and `SHA256SUMS` to be identical. The build is reproducible, so a binary can be traced to its source, and any difference fails the job. The build treats every C compiler warning as an error, so that a new warning is read and not missed. The job Go vulnerabilities and tests runs govulncheck, `go vet` and `go test` for both engines, and the style job checks the repository's own Markdown with the Linux binary.

## Publish flow

Nothing is published by a workflow alone. The upstream projects release on Tuesday in California time, the update workflow runs on Wednesday at 03:00 UTC, and a human approves a release in the release review on Thursday. The path from a new upstream release to a published binary has these stages.

```mermaid
flowchart TD
    D[Download Go, zig and PCRE2] --> V{Checksum and signature match?}
    V -- no --> S1[Stop, nothing is written]
    V -- yes --> B[Build every binary, C compiler warnings are errors]
    B --> T[go vet, go test and govulncheck for both engines]
    T --> C[Paths cases on six platforms, JIT and interpreter on Linux and macOS]
    B -- fails --> F[Issue with the log excerpt, pull request marked failed]
    T -- fails --> F
    C -- fails --> F
    C --> PR[Pull request from auto/update, opened with the App token, required checks run on it]
    F --> PR
    PR --> RC{Required checks pass?}
    RC -- no --> S2[Not merged]
    RC -- yes --> M[Auto-merge to main, only when every update step passed]
    M --> RR[release-review.yml drafts the release note and links the green check runs]
    RR --> H{A reviewer approves the environment release?}
    H -- no --> S3[No tag, not published]
    H -- yes --> G[Tag v* created with the App token]
    G --> RV[release.yml requires the commit on main, then repeats rebuild, comparison, tests and both cases]
    RV --> A[Attest provenance and publish binaries and SHA256SUMS]
```

## Updates

`.github/workflows/update.yml` runs on Wednesday at 03:00 UTC, after the Tuesday releases in California, and by hand. `go/update-versions.sh` does the finding and verifying. It updates the Go toolchain, zig and PCRE2 to the latest release, because a security fix reaches the binaries only through a rebuild. It reads the latest Go release from go.dev, whose download page lists the SHA-256 of each file, and requires the archive to carry a valid signature by a subkey of the Google Linux Packages Signing Authority key `EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796`, imported from `go/go-signing-key.asc`. It reads the latest zig release, whose tarball must match the index checksum and carry a minisign signature by the zig key pinned in the workflow, and records the musl version of zig's `lib/libc/musl` as `MUSL_VERSION`. It reads the latest PCRE2 release, whose tarball must carry a GPG signature by the maintainer key `A95536204A3BB489715231282A98E77EB6F24CA8`, imported from `go/pcre2-signing-key.asc`. Both fingerprints are constants in the script, so a replaced key file is not enough to change who may sign. It writes `go/versions.env`, replaces `go/pcre2` through `go/update-pcre2.sh` with exactly the files the checker compiles, sets the go directive of `go/go.mod` to the new toolchain, rebuilds and tests everything as above, and looks up proxy.golang.org for a newer major module path of each direct Go module, which it reports in the pull request body without changing `go/go.mod`.

The workflow opens or updates the pull request from `auto/update` even when a build or test step failed. The body then names the failing steps, and an issue with the log excerpt is opened. A pull request created with the default workflow token starts no workflows, so the workflow creates a GitHub App token with `actions/create-github-app-token` and opens the pull request with it, and the required checks run on it normally. Auto-merge is enabled only when every step passed, and it waits for the required checks.

The update workflow owns the Go toolchain, zig and PCRE2. Dependabot owns the Go modules and the GitHub Actions, which are pinned by commit SHA, and runs on Wednesday at 03:00 UTC as well. Neither bumps what the other owns. `.github/dependabot.yml` states the split.

## Release review

`.github/workflows/release-review.yml` starts on a push to `main` that changes `gapps-brand/bin` or `go/`, and by hand. It computes the next semver tag. The tag is `v0.1.0` when no tag exists, a patch step when every commit since the last tag came from the update workflow, and a minor step otherwise. It waits for the check runs of the commit, holds a draft release note that links the green ones in a draft GitHub release, and fails when one is not green. A second job in the environment `release` then waits for a required reviewer. After the approval it creates the tag with the App token, and the tag starts `release.yml`, which attaches the binaries to the draft release and publishes it. The tag is the only way to publish, and a tag ruleset limits who can create one.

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
