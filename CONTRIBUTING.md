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
   Run the tests with `cd testdata && BINARY=../gapps-brand/bin/check-<os>-<cpu> go test -count=1 ./...`, and check the text with
   `gapps-brand/bin/check-<os>-<cpu> gapps-brand/references/*.md gapps-brand/SKILL.md README.md`.
3. Open a pull request that states what the change does and why, and that
   contains the specification or links to the issue that holds it.
4. Another maintainer reviews it for purpose, correctness, readability and
   the rules in this guide. Authors cannot approve their own changes.

## Changing the checker

The source of the checker lives in the private repository regexp-checker, and its build and update
rules are in that repository's own contribution guide. The copy in `go/` comes with each hand-off and
is never edited here. The binaries in `gapps-brand/bin` reach this
repository only through the pull request that regexp-checker opens after its tests pass.
Do not edit them by hand.

`testdata/expected` is the specification of the data model of the checker's output with the Gapps vocabulary, which is the fields of each finding, the fixed text and the exit code. Change it only with
`cd testdata && UPDATE_EXPECTED=1 BINARY=../gapps-brand/bin/check-<os>-<cpu> go test -count=1 ./...`, and judge from the pull
request diff of `testdata/expected` whether each new, changed or lost finding is right.

Dependabot opens the pull requests for the actions. A maintainer reviews the
diff and approves it after the required checks pass, like any other change. Merging a reviewed change under `gapps-brand/` authorizes publication. The default bump is a patch. Choose at most one of `release:minor`, `release:major` and `release:skip` before merging. See [the release process](docs/paths/ci.md#publish-flow).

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
