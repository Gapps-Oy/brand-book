# Language model checks its own text

**Role.** A language model, such as Claude, that writes text in the Gapps voice with the gapps-brand skill.

**Goal.** Hand over text that follows the Gapps vocabulary and writing rules without a person having to proofread them.

**Trigger.** The model has finished a draft, such as a web page, a LinkedIn post or an offer, and SKILL.md tells it to run the checker.

## Steps

The model saves the draft as a file and runs the binary for its platform from the skill folder with `--json`, for example `~/.claude/skills/gapps-brand/bin/check-darwin-arm64 --json draft.md`. The binary finds the rules one folder up from itself.

It reads the JSON array of findings. For each `virhe` it rewrites the text at the given line and column, using `suggestion` when there is one. A `huomio` is weighed and either fixed or left with a reason. It runs the checker again until the exit code is 0.

To have the `oikea_muoto` replacements applied for it, the model adds `--fix`, which rewrites the file in place, or pipes the text in on stdin and gets the fixed text on stdout and the findings on stderr.

```mermaid
flowchart TD
    D[Draft saved as a file] --> R[Run the binary with --json]
    R --> Q{Exit code}
    Q -- 0 --> H[Hand over the text]
    Q -- 1 --> F[Rewrite each virhe at its line and column, weigh each huomio]
    F --> R
    Q -- 2 --> G{Cause}
    G -- Files or rules unreadable --> S[Report the error]
    G -- Rule too slow, PCRE2 step limit or one second on Windows --> K[Report the skipped rule, the other findings are in the JSON]
```

## Data models

The input is the draft file and the two CSV files of the skill. The output the model acts on is the `finding` array, mainly `line`, `column`, `match`, `message` and `suggestion`. See [data models](data-models.md).

## When it fails

Exit code 2 means a file or the rules could not be read, for example when the skill folder was copied without `vocabulary`, or that a rule was too slow on a line. A slow rule hits the PCRE2 match or depth limit of 20 million steps on Linux and macOS or the one-second clock on Windows. It is skipped on that line so that one rule cannot stall a run, stderr names the file, line and rule, and the other findings are still in the JSON. The model then reports the error or the skipped rule instead of handing over text it calls checked.
