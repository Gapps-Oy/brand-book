#!/usr/bin/env python3
"""Check a text against the Gapps vocabulary and regex rules.

Usage: check_text.py [--json] [--fix] [FILE ...]
Reads stdin when no file is given. Exits 1 when any `virhe` is found.
Lines containing `check-text: ignore` are skipped, and so are YAML frontmatter,
code blocks, table rows, inline code, link targets, URLs and HTML comments. With --fix on stdin the
fixed text goes to stdout and the findings to stderr.
"""
import argparse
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
        return None, []
    body = "|".join(f"(?P<v{i}>{re.escape(r['id'])})" for i, r in enumerate(vocab))
    return re.compile(r"(?<!\w)(?:" + body + ")", re.IGNORECASE), vocab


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


def finding(name, lineno, rule, m):
    # A rule may name the offending part as the group "osuma".
    part = "osuma" if "osuma" in m.re.groupindex else 0
    return {
        "file": name, "line": lineno, "column": m.start(part) + 1,
        "severity": rule["severity"], "rule": rule["id"],
        "match": m.group(part), "message": rule["message"],
        "suggestion": rule["suggestion"],
    }


def check(name, text, rules):
    findings = []
    key = "pattern_fi" if is_finnish(text) else "pattern"
    vocab_re, vocab = vocabulary_pattern(rules)
    patterns = [r for r in rules if not r["vocabulary"]]
    for lineno, line in prose_lines(text):
        if vocab_re:
            for m in vocab_re.finditer(line):
                rule = vocab[int(m.lastgroup[1:])]
                if m.group(0) != rule["suggestion"]:
                    findings.append(finding(name, lineno, rule, m))
        for rule in patterns:
            for m in rule[key].finditer(line):
                findings.append(finding(name, lineno, rule, m))
    return sorted(findings, key=lambda f: (f["line"], f["column"]))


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
