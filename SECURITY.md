# Security

Report a vulnerability in the checker, its binaries or the release workflow privately through GitHub. Open the repository's Security tab and choose Report a vulnerability. Do not open a public issue for it.

The maintainers of this repository at Gapps handle the reports. They acknowledge each report, agree a fix and a disclosure date with the reporter and publish a GitHub security advisory once the fix is released.

If a report concerns a suspected leak of confidential information or an incident at Gapps, it is also passed at once to the CEO or Legal Lead and the Security Team, as the contribution guide requires.

Only the latest release and the main branch are supported.

## Supply chain

The binaries are built in the private repository regexp-checker, which holds the Go source, pins the versions of Go, zig and PCRE2, verifies every source before use and scans the result. That repository opens a pull request to this repository that carries `gapps-brand/bin/*` and `SHA256SUMS`. Which sources it accepts and how it verifies them is described in the security policy of regexp-checker.

This repository verifies what it receives. The job Binaries match their checksums checks every binary against `SHA256SUMS`. That shows that the binaries are intact within the pull request, and not who built them. The job User paths runs every binary on its own platform against the cases in `testdata/expected` and compares the findings, the fixed text and the exit code. Nothing is published without the required checks, a maintainer's approval of the pull request and a tag. A tag is created only after a human approves the release review in the environment `release` of this repository. The release workflow then records a GitHub artifact attestation for each binary. The attestation shows that a workflow of this repository published these bytes from the tagged commit. A user can check a downloaded binary with `gh attestation verify BINARY --repo Gapps-Oy/brand-book` and against `SHA256SUMS`.

At the hand-off, the reviewer compares the `SHA256SUMS` of the pull request with the `SHA256SUMS` artifact of the regexp-checker CI run named in the pull request body, using the one command given there. This comparison and the artifact attestation are the only evidence for the binaries. No build provenance is claimed.

GitHub Actions are pinned by commit SHA, and Dependabot proposes updates to them as pull requests.

## Release management decisions

Each decision has its reason. [The CI path](docs/paths/ci.md) describes the workflows.

Release cadence. Upstream projects release on Tuesday in California time, the automation updates and tests on Wednesday at 03:00 UTC, and a human reads the results on Thursday and approves publishing, first as the maintainer's approval of the hand-off pull request and then in the environment `release` here. Everything updates to the latest automatically, because a fix reaches a binary only through a rebuild, and nothing is published when it does not build or has an error, a vulnerability or a warning.

Findings policy. Every scanner finding fails the check, warnings included. The one exception is an OSV or NVD entry whose affected functions are only `pcre2_*_16` or `pcre2_*_32`, which is not applicable because the build compiles `PCRE2_CODE_UNIT_WIDTH=8` only. Every other finding fails.

Repository split. The Go source and CI live in the private repository regexp-checker, which builds, tests and scans and, after its tests pass, opens a pull request here with `gapps-brand/bin/*` and `SHA256SUMS`. The only human approval is the pull request here and the environment `release` here, because GitHub Team refuses required reviewers on environments of private repositories. This repository keeps attestation and release, because artifact attestations in private repositories need GitHub Enterprise Cloud and Gapps has GitHub Team.

Public logs. Logs, issues and deployment history here are public, so they hold no personal data, names, keys, secrets or infrastructure markings. The logs of regexp-checker are private.

Semver. Update pull requests bump the patch number and own changes bump the minor number.

Required checks. The checks required on `main` are Brand book style, User paths on each of the six binaries and Binaries match their checksums.
