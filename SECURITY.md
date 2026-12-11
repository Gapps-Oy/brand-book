# Security

Report a vulnerability in the checker, its binaries or the release workflow privately through GitHub. Open the repository's Security tab and choose Report a vulnerability. Do not open a public issue for it.

The maintainers of this repository at Gapps handle the reports. They acknowledge each report, agree a fix and a disclosure date with the reporter and publish a GitHub security advisory once the fix is released.

If a report concerns a suspected leak of confidential information or an incident at Gapps, it is also passed at once to the CEO or Legal Lead and the Security Team, as CONTRIBUTING.md requires.

Only the latest release and the main branch are supported.

## Supply chain

The binaries are built from this repository with the Go toolchain, zig as the C compiler and linker for Linux and macOS, PCRE2 with its JIT compiler sljit, and the Go module regexp2 for Windows. `go/versions.env` pins the versions of Go, zig and PCRE2.

Every source is verified before use, so that a tampered download or a swapped release cannot enter a binary. Go modules are checked against `go/go.sum` and the Go checksum database. The Go and zig downloads are checked against the SHA-256 in `go/versions.env`. The update workflow accepts a Go release only with a valid signature by a subkey of the Google Linux Packages Signing Authority key with fingerprint EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796, which Google lists at www.google.com/linuxrepositories and which is kept in `go/go-signing-key.asc`. It accepts a zig release only with a valid minisign signature by the zig key pinned in `.github/workflows/update.yml`, and a PCRE2 release only with a valid signature by the maintainer key with fingerprint A95536204A3BB489715231282A98E77EB6F24CA8, kept in `go/pcre2-signing-key.asc` as the PCRE2 repository's security policy names it. Both fingerprints are constants in `go/update-versions.sh`, so replacing a key file alone changes nothing. A change to a key file, to those constants or to anything under `.github/` needs a review by the code owners in `.github/CODEOWNERS`. `go/versions.env` also records the musl version that zig links into the Linux binaries, read from zig's own sources. GitHub Actions are pinned by commit SHA, and Dependabot proposes updates to them and to the Go modules as pull requests. govulncheck scans the module for both engines in every pull request.

`.github/workflows/update.yml` runs on Wednesday and only opens a pull request, with a GitHub App token so that the required checks run on it like on any other pull request. It enables auto-merge only when every step passed, and opens an issue with a log excerpt when one failed. Nothing is published without the required checks and a tag, and a tag is created only after a human approves the release review on Thursday in the protected environment `release`. The release workflow then requires the tagged commit to be on `main`, rebuilds every binary, requires it to be identical to the committed file and to `SHA256SUMS`, runs the tests and records build provenance as GitHub artifact attestations.

## Release management decisions

Each decision has its reason. [The CI path](docs/paths/ci.md) describes the workflows.

1. Release cadence. Upstream projects release on Tuesday in California time, the automation updates and tests on Wednesday at 03:00 UTC, and a human reads the results and approves publishing on Thursday in the environment `release`. Everything updates to the latest automatically, because a fix reaches a binary only through a rebuild, and nothing is published when it does not build or has an error, a vulnerability or a warning.
2. Updater ownership. Dependabot owns the Go modules and the GitHub Actions. `update.yml` owns Go, zig, PCRE2 and musl. Neither bumps what the other owns, so no line has two owners. A new major module path is only reported in the update pull request and changed by a person.
3. Findings policy. Every scanner finding fails the check, warnings included. The one exception is an OSV or NVD entry whose affected functions are only `pcre2_*_16` or `pcre2_*_32`, which is not applicable because the build compiles `PCRE2_CODE_UNIT_WIDTH=8` only. Every other finding fails.
4. Repository split. The Go source and CI live in the private repository Gapps-Oy/regexp-checker, which builds, tests, scans and checks reproducibility and, after the Thursday approval, opens a pull request here with `gapps-brand/bin/*` and `SHA256SUMS`. This repository keeps attestation and release, because artifact attestations in private repositories need GitHub Enterprise Cloud and Gapps has GitHub Team.
5. Public logs. Logs, issues and deployment history here are public, so they hold no personal data, names, keys, secrets or infrastructure markings. The logs of regexp-checker are private.
6. Pinned signing keys. Go, PCRE2 and zig downloads need a signature by a pinned key. The Go key and the PCRE2 key are files in `go/` with fingerprints fixed in `go/update-versions.sh`, and the zig minisign key is the `ZIG_PUBKEY` variable of `update.yml`. A key is rotated only in a pull request that changes the key and its pin together and is reviewed by the code owners, so that no automation chooses who may sign.
7. Semver. Update pull requests bump the patch number and own changes bump the minor number.
8. Required checks and secrets. The checks required on `main` are Brand book style, User paths on each of the six binaries, Binaries match their checksums, CodeQL go, CodeQL c-cpp, C library vulnerabilities, Go vulnerabilities in the binaries, Workflow security and Shell scripts. The secrets are `UPDATE_APP_CLIENT_ID`, `UPDATE_APP_PRIVATE_KEY` and `NVD_API_KEY`.

## JIT and executable memory

On Linux and macOS the checker compiles each pattern to machine code with the PCRE2 JIT, which needs executable memory. When the system refuses it, the pattern runs in the PCRE2 interpreter with the same limits and the same output. `NO_JIT=1` forces the interpreter. The Windows binaries use regexp2, which needs no executable memory, because Arbitrary Code Guard and endpoint protection on Windows can block a JIT.
