# Language model checks its own text

**Role.** A language model, such as Claude, that writes text in the Gapps voice with the gapps-brand skill.

**Goal.** Hand over text that follows the Gapps vocabulary and writing rules without a person having to proofread them.

**Trigger.** The model has finished a draft, such as a web page, a LinkedIn post or an offer, and SKILL.md tells it to run the checker.

## Steps

The model saves the draft as a file and runs the binary for its platform from the skill folder with `--json`, for example `~/.claude/skills/gapps-brand/bin/check-darwin-arm64 --json draft.md`. The binary finds the rules one folder up from itself.

It reads the JSON array of findings. For each `virhe` it rewrites the text at the given line and column, using `suggestion` when there is one. A `huomio` is weighed and either fixed or left with a reason. It runs the checker again until the exit code is 0.

To have the `oikea_muoto` replacements applied for it, the model adds `--fix`, which rewrites the file in place, or pipes the text in on stdin and gets the fixed text on stdout and the findings on stderr. When the platform has no binary, it runs `scripts/check_text.py` with the same options instead.

## Data models

The input is the draft file and the two CSV files of the skill. The output the model acts on is the `finding` array, mainly `line`, `column`, `match`, `message` and `suggestion`. See [data models](data-models.md).

## When it fails

Exit code 2 means a file or the rules could not be read, for example when the skill folder was copied without `vocabulary`. The model then reports the error instead of handing over unchecked text.
