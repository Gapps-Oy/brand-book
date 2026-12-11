#!/usr/bin/env python3
"""Check a text against the Gapps vocabulary and regex rules.

Usage: check_text.py [--json] [--fix] [FILE ...]
Reads stdin when no file is given. Exits 1 when any `virhe` is found.
Lines containing `check-text: ignore` are skipped, and so are YAML frontmatter,
code blocks, table rows, inline code, link targets, URLs and HTML comments. With --fix on stdin the
fixed text goes to stdout and the findings to stderr.
"""
import argparse
import bisect
import csv
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
IGNORE = "check-text: ignore"
MASK = re.compile(r"`[^`\n]+`|\]\([^)\n]*\)|<?https?://[^\s>)]+>?|<!--.*?-->")
SEVERITY = {"erisnimi": "", "kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio"}


FINNISH_HEADING = r"(?=#+\s.*[äöåÄÖÅ])"
LANG_FI = re.compile(r"^lang:\s*fi\s*$", re.MULTILINE)


def load_rules():
    rules = []
    names = set()
    with open(ROOT / "vocabulary" / "sanasto.csv", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            # Every capitalised word of a suggestion or a proper name may start a heading word.
            names.update(w for w in re.findall(r"[\w&.]+", row["suositus"]) if w[:1].isupper())
            if row["tyyppi"] == "erisnimi":
                continue
            pattern = re.compile(r"(?<!\w)" + re.escape(row["termi"]), re.IGNORECASE)
            rules.append({
                "id": row["termi"], "pattern": pattern, "pattern_fi": pattern, "vocabulary": True,
                "message": row["selitys"], "suggestion": row["suositus"],
                "severity": SEVERITY[row["tyyppi"]], "fixable": row["tyyppi"] == "oikea_muoto",
            })
    with open(ROOT / "vocabulary" / "regex.csv", encoding="utf-8") as f:
        alternation = "|".join(re.escape(n) for n in sorted(names, key=len, reverse=True))
        for row in csv.DictReader(f):
            # {erisnimet} becomes the proper names, {suomi} limits a rule to Finnish headings
            # unless the file declares lang: fi.
            kuvio = row["kuvio"].replace("{erisnimet}", alternation)
            rules.append({
                "id": row["id"], "pattern": re.compile(kuvio.replace("{suomi}", FINNISH_HEADING)),
                "pattern_fi": re.compile(kuvio.replace("{suomi}", "")), "vocabulary": False,
                "message": row["viesti"], "suggestion": "",
                "severity": row["vakavuus"], "fixable": False,
            })
    # Longer terms first, so "Functional Support Agent" wins over "Functional Support".
    rules.sort(key=lambda r: -len(r["id"]) if r["vocabulary"] else 0)
    return rules


def vocabulary_pattern(rules):
    """One case-insensitive regex for all vocabulary terms, longest first.

    Each term is a named group v<index>, so match.lastgroup tells which rule hit.
    Scanning one alternation per line is far cheaper than one regex per term, and the
    longest-first order keeps "Functional Support Agent" ahead of "Functional Support".
    """
    vocab = [r for r in rules if r["vocabulary"]]
    if not vocab:
        return None, [], ()
    body = "|".join(f"(?P<v{i}>{re.escape(r['id'])})" for i, r in enumerate(vocab))
    # Every term starts with a word character, so \b equals the lookbehind (?<!\w).
    start = r"\b" if all(re.match(r"\w", r["id"]) for r in vocab) else r"(?<!\w)"
    # A term can start only where the first four letters of one appear.
    keys = tuple(sorted({r["id"][:4].casefold() for r in vocab}))
    return re.compile(start + "(?:" + body + ")", re.IGNORECASE), vocab, keys


# A pattern without \s, [^ or \W cannot match across a newline, so it can run once
# over a whole file instead of once per line.
CROSSES_LINES = re.compile(r"\\s|\[\^|\\W")


def compiled(rules):
    """Rule groups for check(), built once per rule list."""
    cache = compiled.__dict__.setdefault("cache", {})
    if id(rules) not in cache:
        vocab_re, vocab, keys = vocabulary_pattern(rules)
        whole, per_line = [], []
        for index, rule in enumerate(rules):
            if rule["vocabulary"]:
                continue
            if CROSSES_LINES.search(rule["pattern"].pattern):
                per_line.append((index, rule))
            else:
                whole.append((index, rule, {key: re.compile(rule[key].pattern, rule[key].flags | re.MULTILINE)
                                            for key in ("pattern", "pattern_fi")}))
        cache[id(rules)] = (vocab_re, vocab, keys, whole, per_line)
    return cache[id(rules)]


def mask(line):
    """Blank out code, link targets, URLs and comments, keeping columns."""
    return MASK.sub(lambda m: "\x00" * len(m.group(0)), line)


def prose_lines(text):
    """Yield (line number, masked line) for prose, skipping frontmatter and code blocks."""
    lines = text.splitlines()
    in_code = False
    in_front = bool(lines) and lines[0].strip() == "---"
    for lineno, line in enumerate(lines, 1):
        if in_front:
            if lineno > 1 and line.strip() == "---":
                in_front = False
            continue
        if line.lstrip().startswith(("```", "~~~")):
            in_code = not in_code
            continue
        if in_code or IGNORE in line or line.lstrip().startswith("|"):
            continue
        yield lineno, mask(line)


def is_finnish(text):
    """True when the YAML frontmatter declares lang: fi."""
    if not text.startswith("---"):
        return False
    end = text.find("\n---", 3)
    return end > 0 and bool(LANG_FI.search(text[:end]))


def vocabulary_matches(line, vocab_re, keys):
    """Vocabulary matches in a line, the same as vocab_re.finditer(line).

    The regex is tried only where the first four letters of a term occur, which is far
    cheaper than letting a case-insensitive alternation test every position.
    """
    folded = line.casefold()
    if len(folded) != len(line):
        # Folding changed the length, so positions do not map; scan the line instead.
        if any(k in folded for k in keys):
            yield from vocab_re.finditer(line)
        return
    starts = set()
    for k in keys:
        at = folded.find(k)
        while at >= 0:
            starts.add(at)
            at = folded.find(k, at + 1)
    end = 0
    for at in sorted(starts):
        if at < end:
            continue
        m = vocab_re.match(line, at)
        if m:
            end = m.end()
            yield m


def finding(name, lineno, rule, m, offset=0):
    # A rule may name the offending part as the group "osuma".
    part = "osuma" if "osuma" in m.re.groupindex else 0
    return {
        "file": name, "line": lineno, "column": m.start(part) - offset + 1,
        "severity": rule["severity"], "rule": rule["id"],
        "match": m.group(part), "message": rule["message"],
        "suggestion": rule["suggestion"],
    }


def check(name, text, rules):
    # Each finding is kept with the index of its rule, so ties on the same column sort
    # in rule order, vocabulary first, as a plain line-by-line scan would give.
    found = []
    key = "pattern_fi" if is_finnish(text) else "pattern"
    vocab_re, vocab, keys, whole, per_line = compiled(rules)
    lines = list(prose_lines(text))
    for lineno, line in lines:
        if vocab_re:
            for m in vocabulary_matches(line, vocab_re, keys):
                rule = vocab[int(m.lastgroup[1:])]
                if m.group(0) != rule["suggestion"]:
                    found.append((-1, finding(name, lineno, rule, m)))
        for index, rule in per_line:
            for m in rule[key].finditer(line):
                found.append((index, finding(name, lineno, rule, m)))
    if whole and lines:
        joined = "\n".join(line for _, line in lines)
        starts, position = [], 0
        for _, line in lines:
            starts.append(position)
            position += len(line) + 1
        for index, rule, patterns in whole:
            for m in patterns[key].finditer(joined):
                n = bisect.bisect_right(starts, m.start()) - 1
                found.append((index, finding(name, lines[n][0], rule, m, starts[n])))
    found.sort(key=lambda item: (item[1]["line"], item[1]["column"], item[0]))
    return [f for _, f in found]


def fix(text, rules):
    """Apply oikea_muoto replacements in prose only, never in code, links or URLs."""
    lines = text.split("\n")
    for lineno, masked in prose_lines(text):
        line = lines[lineno - 1]
        for rule in rules:
            if not rule["fixable"]:
                continue
            for m in reversed(list(rule["pattern"].finditer(masked))):
                if m.group(0) != rule["suggestion"]:
                    line = line[:m.start()] + rule["suggestion"] + line[m.end():]
            masked = mask(line)
        lines[lineno - 1] = line
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("files", nargs="*")
    parser.add_argument("--json", action="store_true", help="print findings as JSON")
    parser.add_argument("--fix", action="store_true", help="apply oikea_muoto replacements in place")
    args = parser.parse_args()

    rules = load_rules()
    sources = [(p, Path(p).read_text(encoding="utf-8")) for p in args.files] or [("<stdin>", sys.stdin.read())]

    findings = []
    for name, text in sources:
        if args.fix:
            text = fix(text, rules)
            if name == "<stdin>":
                sys.stdout.write(text)
            else:
                Path(name).write_text(text, encoding="utf-8")
        findings += check(name, text, rules)

    out = sys.stderr if args.fix and not args.files else sys.stdout
    if args.json:
        print(json.dumps(findings, ensure_ascii=False, indent=2), file=out)
    else:
        for f in findings:
            arrow = f"  → {f['suggestion']}" if f["suggestion"] else ""
            print(f"{f['file']}:{f['line']}:{f['column']}  {f['severity']}  {f['match']!r}: {f['message']}{arrow}", file=out)
    return 1 if any(f["severity"] == "virhe" for f in findings) else 0


if __name__ == "__main__":
    sys.exit(main())
