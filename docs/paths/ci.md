# CI checks that every binary gives the same output

**Role.** The GitHub Actions workflows `.github/workflows/binaries.yml`, `update.yml` and `release.yml`.

**Goal.** Prove that every shipped binary behaves the same on its own operating system and CPU, and that the committed binaries come from the source in `go/`.

**Trigger.** A pull request, a push to `main` or a manual run. The weekly update and a tag `v*` start the other two.

## Steps

The workflow starts one job per binary on a GitHub runner of the same platform: Windows x86 and ARM, Linux x86 and ARM, and macOS ARM and Intel. Each job runs `testdata/run.sh` with its binary. The script runs one case per user path on `testdata/cases/draft.md`: findings as JSON, `--fix` on a file and on stdin, text output from a file and from stdin, a missing rules folder, a rule that is too slow and the draft with `NO_JIT=1`, which must give the same output as with the JIT. It compares stdout, stderr, the fixed file and the exit code of every case with `testdata/expected`, after turning Windows line ends into Unix ones, so a job fails both when a binary is wrong and when one platform differs from the others. On Linux and macOS the job runs the cases a second time with `NO_JIT=1`, which uses the PCRE2 interpreter. The Windows jobs cover the regexp2 engine.

The job Binaries match the source installs the Go and zig versions of `go/versions.env`, checks each download against its SHA-256, rebuilds every binary with `go/build.sh` and requires the committed files and `SHA256SUMS` to be identical. The build treats every C compiler warning as an error. The job Go vulnerabilities and tests runs govulncheck, `go vet` and `go test` for both engines, and the style job checks the repository's own Markdown with the Linux binary.

## Updates

`.github/workflows/update.yml` runs weekly and by hand. It reads the latest Go release from go.dev, the latest zig release, whose tarball must carry a minisign signature by the zig key pinned in the workflow, and the latest PCRE2 release, whose tarball must carry a signature by the maintainer key in `go/pcre2-signing-key.asc`. It writes `go/versions.env`, replaces `go/pcre2` through `go/update-pcre2.sh` with exactly the files the checker compiles, updates the Go modules and rebuilds and tests everything as above. Only then does it commit to the branch `auto/update` and open or update a pull request. A pull request opened with the workflow token starts no other workflow, so the update workflow dispatches `binaries.yml` on the branch, and its checks report on the pull request.

The update workflow owns the Go toolchain, zig and PCRE2. Dependabot owns the Go modules and the GitHub Actions, which are pinned by commit SHA. Neither bumps what the other owns.

## What blocks publishing

Nothing is merged or published by a workflow alone. Any of these stops a release:

1. A download whose checksum or signature does not match.
2. A build that fails, or a C compiler warning.
3. A failure in `go vet`, `go test` or govulncheck.
4. Binaries that differ from a rebuild of the source.
5. A failing required check on the pull request, or a missing approval by a maintainer.
6. No tag. Only a tag `v*` starts `release.yml`, which repeats the rebuild, the comparison, the tests and both `testdata/run.sh` runs before it attests and publishes the binaries.

## Data models

The input is the case files in `testdata/cases` and the two CSV files, or the rules in `testdata/rules-timeout` for the timeout case. Every binary writes the `finding` array, the fixed text and the text output, and the comparison is on the whole bytes. See [data models](data-models.md).

## When it fails

A failing job prints the diff between `testdata/expected` and the binary's output. When the change is intended, for example a new rule or term, `testdata/run.sh gapps-brand/bin/check-<os>-<cpu> --update` writes the new expected output, and the diff of `testdata/expected` shows the change in the pull request. The reviewer judges from that diff whether each new, changed or lost finding is right. The output no longer has to match the Python checker it was ported from.
