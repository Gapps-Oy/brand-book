# Person checks text in a terminal

**Role.** A Gapps employee who writes or edits text, such as a customer story or a service description.

**Goal.** Know which words and punctuation break the Gapps rules before the text is published.

**Trigger.** The text is ready for review, or a reviewer asks for it to follow the brand book.

## Steps

The person runs the binary for their machine on one or more files, for example `gapps-brand/bin/check-windows-amd64.exe offer.md`. They need nothing installed. Each finding is printed as one line with the file, line, column, severity, matched text, message and suggestion.

They fix the text by hand and run the checker again. The checker fixes spelling forms of the `oikea_muoto` rows itself when run with `--fix`.

## Data models

The input is the person's text files and the two CSV files. The output is the `finding` list as text lines and the exit code. See [data models](data-models.md).

## When it fails

The exit code is 0 when no finding is a `virhe`, 1 when at least one is, and 2 when a file or the rules cannot be read or a rule was too slow on a line. A slow rule is named on stderr and skipped on that line only.

When the skill was downloaded through a browser as an archive, macOS Gatekeeper or Windows SmartScreen may refuse the unsigned binary. A clone made with git is not marked as downloaded. The person then allows the binary in the system settings, or clones the repository with git.
