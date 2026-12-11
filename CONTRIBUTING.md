# Contributing

This guide applies to everyone who contributes to this repository:
Gapps employees, contractors, external contributors and AI assistants
working on their behalf. It follows the
[Gapps Intellectual Property Rights Policy](https://github.com/Gapps-Oy/license-templates/blob/main/IPR-POLICY.md).

## Ways to contribute

- Report a bug or request a feature by opening an issue.
- Propose a change by opening a pull request.
- Ask questions in an issue. The maintainers at Gapps review pull requests.

## Before you start

- Gapps employees and contractors work under their employment or
  consulting agreement, which assigns the rights in their work to Gapps.
  Contractors may start only after that agreement is signed.
- Keep all work in Gapps repositories or in repositories the customer has
  designated for the project. Do not fork or copy this repository to a
  personal account or personal cloud storage.
- Do not add your own tools or code that you wrote before joining Gapps or
  in your own time. Gapps does not own them, so adding them needs a signed
  written license between you and Gapps first. Consider the alternative in
  Code from outside this repository.

## Code from outside this repository

This covers your own earlier code, code from other projects, websites,
forums and answers from AI tools. Before adding it, compare two options.

- **Reuse it as is.** Keep its license, list it in NOTICE.md and follow the
  rules in Third-party components. Your own earlier code needs a signed
  written license with Gapps.
- **Write it anew.** Implement the same functionality yourself in this
  repository, using only the idea, the algorithm or the interface. Ideas
  and functionality are not protected by copyright, so new code written
  this way belongs to Gapps and needs no license, unless the method is
  patented.

Writing anew means new code, not a modified copy. Renaming, reformatting or
restructuring copied code still leaves it a modification of the original,
which needs the original author's permission.

## Making a change

Every change has a specification with acceptance criteria. Write it in an
issue or in the pull request description.

1. Create a branch from `main`.
2. Make the change and add automated tests for its acceptance criteria.
   Run the tests with `gapps-brand/bin/check-<os>-<cpu> gapps-brand/references/*.md gapps-brand/SKILL.md README.md`.
3. Open a pull request that states what the change does and why, and that
   contains the specification or links to the issue that holds it.
4. Another maintainer reviews it for purpose, correctness, readability and
   the rules in this guide. Authors cannot approve their own changes.

## Building the checker

The checker needs Go in the version of `go/versions.env` and, for the Linux
and macOS binaries, zig in its version as the C compiler. `go/build.sh`
builds all six binaries into `gapps-brand/bin` with `SHA256SUMS`. CI installs
the pinned tools with `go/install-tools.sh`, which checks each download
against its SHA-256. Commit
the binaries it builds: CI rebuilds them and fails unless they are
identical, because a reproducible build lets anyone trace a binary to its source.
A C compiler warning fails the build, so that a new warning is read and not missed.

`testdata/expected` is the specification of the checker's output. Change it only with
`testdata/run.sh gapps-brand/bin/check-<os>-<cpu> --update`, and judge from the pull
request diff of `testdata/expected` whether each new, changed or lost finding is right.

Test a change in `go/` with `go vet ./...` and `go test ./...`, the same
two with `-tags regexp2` for the Windows engine, and
`testdata/run.sh gapps-brand/bin/check-<os>-<cpu>` with and without
`NO_JIT=1`. Building with `-tags regexp2` also gives a local binary with
the Windows engine for `testdata/run.sh`.

Never edit `go/pcre2` by hand. It is an unmodified copy of a PCRE2 release that
holds only the files the checker compiles, and only `go/update-pcre2.sh` replaces
it, from a signed PCRE2 release, so that a security update of PCRE2 is a copy. The workflow `update.yml` runs on
Wednesday and opens a pull request from `auto/update` with new Go, zig and
PCRE2 versions, and opens an issue when a step fails. Dependabot opens the pull
requests for Go modules and actions on the same day. A maintainer reviews the
diff and approves it after the required checks pass, like any other change. A
release is published only after a human approves the Thursday release review.

These steps follow the
[Gapps software development process](https://github.com/Gapps-Oy/license-templates/blob/main/DEVELOPMENT-PROCESS.md).

## Third-party components

- Components under MIT, Apache 2.0, BSD or ISC may be added. List each one
  in NOTICE.md. If you copy a component's code into this repository, also
  add its license text to the LICENSES directory.
- Components under LGPL or MPL need Tech Lead review before they are added.
  Record the review in NOTICE.md.
- Components under GPL or AGPL need written approval from Gapps and, in
  customer projects, from the customer before they are added. Do not open
  the pull request without it.
- Do not copy code from websites, forums or other projects unless its
  license allows it and it is listed in NOTICE.md.

## Confidential information

- Never commit credentials, access tokens, customer data or personal data.
- Before moving code or content from a customer project into this
  repository, remove customer names, domains, IP addresses, credentials,
  customer-specific logic and file metadata, and confirm that the customer
  contract allows reuse.

## AI-assisted contributions

- Use only AI tools approved by Gapps IT and Security. Never enter Gapps
  code, trade secrets or customer data into any other AI tool.
- You are responsible for everything you commit, whoever or whatever wrote
  it. Review, test and refine AI output before committing it. Check that it
  does not reproduce third-party code or content.
- Mark AI-assisted commits with a trailer naming the tool:

  ```text
  Assisted-By: <tool and model>
  ```

- In customer projects, check the agreement and Statement of Work for
  restrictions on AI use before using AI for deliverables.

## Reporting problems

Report a suspected leak of confidential information, an accidental copyleft
inclusion or an infringement claim at once to the CEO or Legal Lead and the
Security Team. Do not discuss it outside Gapps.

## Contributions from outside Gapps

This repository is licensed under MIT for code and CC BY 4.0 for content, see LICENSE.md and LICENSE-content.md.
Under section D.6 of the
[GitHub Terms of Service](https://docs.github.com/en/site-policy/github-terms/github-terms-of-service),
content you add to this repository is licensed under the same license, and
you state that you have the right to license it on those terms.

Contribute only code and content that you wrote yourself or that you may
license under this repository's license. Follow Code from outside this
repository and Third-party components above.

Gapps employees contributing to public repositories under a Gapps identity
need Tech Lead approval first.
