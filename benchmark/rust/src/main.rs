//! Rust port of gapps-brand/scripts/check_text.py (check and --json only).
use std::io::Write;

/// A compiled pattern. Patterns without lookaround or backreferences run in the
/// regex crate, the others in fancy-regex's backtracking VM.
enum Re {
    R(regex::Regex),
    F(fancy_regex::Regex),
}

impl Re {
    fn new(p: &str) -> Re {
        match regex::Regex::new(p) {
            Ok(r) => Re::R(r),
            Err(_) => Re::F(fancy_regex::RegexBuilder::new(p).backtrack_limit(usize::MAX).build().unwrap_or_else(|e| {
                eprintln!("bad pattern {p}: {e}");
                exit(2)
            })),
        }
    }

    fn has_osuma(&self) -> bool {
        match self {
            Re::R(r) => r.capture_names().any(|n| n == Some("osuma")),
            Re::F(r) => r.capture_names().any(|n| n == Some("osuma")),
        }
    }

    /// Byte spans of all matches, or of the group "osuma" when `osuma` is set.
    fn spans(&self, hay: &str, osuma: bool, out: &mut Vec<(usize, usize)>) {
        match self {
            Re::R(r) => {
                if osuma {
                    for c in r.captures_iter(hay) {
                        let m = c.name("osuma").unwrap();
                        out.push((m.start(), m.end()));
                    }
                } else {
                    for m in r.find_iter(hay) {
                        out.push((m.start(), m.end()));
                    }
                }
            }
            Re::F(r) => {
                if osuma {
                    for c in r.captures_iter(hay) {
                        let c = c.unwrap();
                        let m = c.name("osuma").unwrap();
                        out.push((m.start(), m.end()));
                    }
                } else {
                    for m in r.find_iter(hay) {
                        let m = m.unwrap();
                        out.push((m.start(), m.end()));
                    }
                }
            }
        }
    }
}
use serde::{Deserialize, Serialize};
use std::collections::HashSet;
use std::path::Path;
use std::process::exit;

const IGNORE: &str = "check-text: ignore";
const FINNISH_HEADING: &str = r"(?=#+\s.*[äöåÄÖÅ])";

/// A rule pattern with an optional prefilter. The prefilter is the pattern with its
/// lookarounds removed, which runs in the regex crate and matches wherever the
/// pattern does, so a line without a prefilter match cannot have a match.
struct Pat {
    re: Re,
    relaxed: Option<regex::Regex>,
}

struct Rule {
    id: String,
    pattern: Option<Pat>,
    pattern_fi: Option<Pat>,
    /// Same pattern with (?m), only for rules that cannot cross a newline and run in
    /// the regex crate. Runs once on the joined file.
    joined: Option<Re>,
    /// For a line-safe pattern in fancy-regex, the prefilter with (?m). Run on the
    /// joined file to find the lines worth giving to the pattern.
    cand: Option<regex::Regex>,
    has_osuma: bool,
    vocabulary: bool,
    message: String,
    suggestion: String,
    severity: String,
}

#[derive(Deserialize)]
struct SanastoRow {
    termi: String,
    suositus: String,
    tyyppi: String,
    selitys: String,
}

#[derive(Deserialize)]
struct RegexRow {
    id: String,
    kuvio: String,
    viesti: String,
    vakavuus: String,
}

#[derive(Serialize)]
struct Finding<'a> {
    file: &'a str,
    line: usize,
    column: usize,
    severity: &'a str,
    rule: &'a str,
    #[serde(rename = "match")]
    matched: String,
    message: &'a str,
    suggestion: &'a str,
}

/// Python's \w: letters, numbers and underscore.
fn py_word(c: char) -> bool {
    use std::sync::OnceLock;
    static W: OnceLock<regex::Regex> = OnceLock::new();
    c == '_' || W.get_or_init(|| regex::Regex::new(r"^[\p{L}\p{N}]$").unwrap()).is_match(c.encode_utf8(&mut [0; 4]))
}

/// The regex crate's \w differs from Python's on marks, connector punctuation and
/// No. Rust's is_word is only used to pick the fast `\b` path.
fn is_word(c: char) -> bool {
    c.is_alphanumeric() || c == '_'
}

const PW: &str = r"[\p{L}\p{N}_]";

/// Rewrite \w, \W, \b and \B into classes and lookarounds with Python's definition of a word.
fn python_words(p: &str) -> String {
    let c: Vec<char> = p.chars().collect();
    let mut out = String::new();
    let mut i = 0;
    let mut in_class = false;
    while i < c.len() {
        let ch = c[i];
        if ch == '\\' && i + 1 < c.len() {
            let d = c[i + 1];
            i += 2;
            match (d, in_class) {
                ('w', false) => out.push_str(PW),
                ('w', true) => out.push_str(r"\p{L}\p{N}_"),
                ('W', false) => out.push_str(r"[^\p{L}\p{N}_]"),
                ('b', false) => out.push_str(&format!("(?:(?<={PW})(?!{PW})|(?<!{PW})(?={PW}))")),
                ('B', false) => out.push_str(&format!("(?:(?<={PW})(?={PW})|(?<!{PW})(?!{PW}))")),
                ('W', true) => panic!("\\W inside a character class is not supported"),
                _ => {
                    out.push('\\');
                    out.push(d);
                }
            }
            continue;
        }
        if in_class {
            if ch == ']' {
                in_class = false;
            }
        } else if ch == '[' {
            in_class = true;
            out.push(ch);
            i += 1;
            if c.get(i) == Some(&'^') {
                out.push('^');
                i += 1;
            }
            if c.get(i) == Some(&']') {
                out.push(']');
                i += 1;
            }
            continue;
        }
        out.push(ch);
        i += 1;
    }
    out
}

/// A pattern that has no way to match a newline can run on the joined file.
fn line_safe(kuvio: &str) -> bool {
    !(kuvio.contains("{suomi}")
        || kuvio.contains("{erisnimet}")
        || ["\\s", "\\S", "\\W", "\\D", "\\B", "[^", "\\n", "\\r", "(?s", "\\p{", "\\P{", "\\h", "\\H", "\\v", "\\V", "\\R"]
            .iter()
            .any(|t| kuvio.contains(t)))
}

/// The pattern without lookaround groups, or None when it has a backreference.
fn strip_lookarounds(p: &str) -> Option<String> {
    let c: Vec<char> = p.chars().collect();
    let mut out = String::new();
    let mut i = 0;
    let mut in_class = false;
    while i < c.len() {
        let ch = c[i];
        if ch == '\\' {
            if !in_class && c.get(i + 1).map_or(false, |d| d.is_ascii_digit()) {
                return None;
            }
            out.push(ch);
            if let Some(&d) = c.get(i + 1) {
                out.push(d);
            }
            i += 2;
            continue;
        }
        if in_class {
            if ch == ']' {
                in_class = false;
            }
            out.push(ch);
            i += 1;
            continue;
        }
        if ch == '[' {
            in_class = true;
            out.push(ch);
            i += 1;
            // A leading ^ or ] belongs to the class.
            if c.get(i) == Some(&'^') {
                out.push('^');
                i += 1;
            }
            if c.get(i) == Some(&']') {
                out.push(']');
                i += 1;
            }
            continue;
        }
        let rest: String = c[i..c.len().min(i + 4)].iter().collect();
        if rest.starts_with("(?<=") || rest.starts_with("(?<!") || rest.starts_with("(?=") || rest.starts_with("(?!") {
            // Skip to the matching close paren.
            let mut depth = 0;
            let mut cls = false;
            while i < c.len() {
                let d = c[i];
                if d == '\\' {
                    i += 2;
                    continue;
                }
                if cls {
                    if d == ']' {
                        cls = false;
                    }
                } else if d == '[' {
                    cls = true;
                } else if d == '(' {
                    depth += 1;
                } else if d == ')' {
                    depth -= 1;
                    if depth == 0 {
                        i += 1;
                        break;
                    }
                }
                i += 1;
            }
            continue;
        }
        out.push(ch);
        i += 1;
    }
    Some(out)
}

fn make_pat(p: &str) -> Pat {
    let re = Re::new(p);
    let relaxed = match re {
        Re::F(_) => strip_lookarounds(p).and_then(|q| regex::Regex::new(&q).ok()),
        Re::R(_) => None,
    };
    Pat { re, relaxed }
}

fn load_rules(root: &Path, faithful: bool) -> Vec<Rule> {
    let mut rules = Vec::new();
    let mut names: HashSet<String> = HashSet::new();
    let mut rdr = csv::Reader::from_path(root.join("vocabulary").join("sanasto.csv")).expect("sanasto.csv");
    for row in rdr.deserialize::<SanastoRow>() {
        let row = row.expect("sanasto row");
        // Tokens of [\w&.]+ whose first character is upper case.
        let mut cur = String::new();
        let flush = |cur: &mut String, names: &mut HashSet<String>| {
            if cur.chars().next().map_or(false, |c| c.is_uppercase()) {
                names.insert(cur.clone());
            }
            cur.clear();
        };
        for c in row.suositus.chars() {
            if py_word(c) || c == '&' || c == '.' {
                cur.push(c);
            } else if !cur.is_empty() {
                flush(&mut cur, &mut names);
            }
        }
        if !cur.is_empty() {
            flush(&mut cur, &mut names);
        }
        if row.tyyppi == "erisnimi" {
            continue;
        }
        let severity = match row.tyyppi.as_str() {
            "kielletty" | "oikea_muoto" => "virhe",
            "vältä" => "huomio",
            other => panic!("unknown tyyppi {other}"),
        };
        rules.push(Rule {
            id: row.termi,
            pattern: None,
            pattern_fi: None,
            joined: None,
            cand: None,
            has_osuma: false,
            vocabulary: true,
            message: row.selitys,
            suggestion: row.suositus,
            severity: severity.to_string(),
        });
    }
    let mut sorted: Vec<&String> = names.iter().collect();
    sorted.sort_by(|a, b| b.chars().count().cmp(&a.chars().count()).then(a.cmp(b)));
    let alternation = sorted.iter().map(|n| fancy_regex::escape(n).into_owned()).collect::<Vec<_>>().join("|");
    let mut rdr = csv::Reader::from_path(root.join("vocabulary").join("regex.csv")).expect("regex.csv");
    for row in rdr.deserialize::<RegexRow>() {
        let row = row.expect("regex row");
        let base = if faithful { python_words(&row.kuvio) } else { row.kuvio.clone() };
        let kuvio = base.replace("{erisnimet}", &alternation);
        let p = make_pat(&kuvio.replace("{suomi}", FINNISH_HEADING));
        // Only a {suomi} rule differs for Finnish files; the others share one pattern.
        let pfi = if base.contains("{suomi}") { Some(make_pat(&kuvio.replace("{suomi}", ""))) } else { None };
        let safe = line_safe(&row.kuvio);
        let mut joined = None;
        let mut cand = None;
        if safe {
            match (&p.re, &p.relaxed) {
                (Re::R(_), _) => joined = Some(Re::new(&format!("(?m){}", kuvio))),
                (Re::F(_), Some(_)) => {
                    cand = strip_lookarounds(&kuvio).and_then(|q| regex::Regex::new(&format!("(?m){}", q)).ok())
                }
                _ => {}
            }
        }
        let has_osuma = p.re.has_osuma();
        rules.push(Rule {
            id: row.id,
            pattern: Some(p),
            pattern_fi: pfi,
            joined,
            cand,
            has_osuma,
            vocabulary: false,
            message: row.viesti,
            suggestion: String::new(),
            severity: row.vakavuus,
        });
    }
    // Longer terms first; stable, so the rest keep file order.
    rules.sort_by_key(|r| if r.vocabulary { -(r.id.chars().count() as i64) } else { 0 });
    rules
}

struct Vocab<'a> {
    re: Re,
    rules: Vec<&'a Rule>,
    /// Case-insensitive first four characters of each term, to skip lines early.
    prefilter: regex::Regex,
}

/// One case-insensitive regex for all vocabulary terms, longest first. Every term
/// starts with a word character, so (?<!\w) is the same as \b, which the regex
/// crate runs without backtracking. A term starting otherwise keeps the lookbehind.
fn vocabulary_pattern(rules: &[Rule], faithful: bool) -> Option<Vocab<'_>> {
    let vocab: Vec<&Rule> = rules.iter().filter(|r| r.vocabulary).collect();
    if vocab.is_empty() {
        return None;
    }
    let body = vocab
        .iter()
        .enumerate()
        .map(|(i, r)| format!("(?P<v{}>{})", i, fancy_regex::escape(&r.id)))
        .collect::<Vec<_>>()
        .join("|");
    let all_word = vocab.iter().all(|r| r.id.chars().next().map_or(false, is_word));
    let faithful_lead = format!("(?<!{PW})");
    let lead = if all_word && !faithful { r"\b" } else { faithful_lead.as_str() };
    let mut pre: Vec<String> = vocab
        .iter()
        .map(|r| fancy_regex::escape(&r.id.chars().take(4).collect::<String>()).into_owned())
        .collect();
    pre.sort();
    pre.dedup();
    Some(Vocab {
        re: Re::new(&format!(r"(?i){}(?:{})", lead, body)),
        prefilter: regex::Regex::new(&format!("(?i){}", pre.join("|"))).unwrap(),
        rules: vocab,
    })
}

impl Vocab<'_> {
    /// (start, end, rule index) of every match.
    fn matches(&self, hay: &str, out: &mut Vec<(usize, usize, usize)>) {
        match &self.re {
            Re::R(r) => {
                for m in r.find_iter(hay) {
                    let c = r.captures_at(hay, m.start()).unwrap();
                    let idx = (1..c.len()).find(|&i| c.get(i).is_some()).unwrap() - 1;
                    out.push((m.start(), m.end(), idx));
                }
            }
            Re::F(r) => {
                for c in r.captures_iter(hay) {
                    let c = c.unwrap();
                    let m = c.get(0).unwrap();
                    let idx = (1..c.len()).find(|&i| c.get(i).is_some()).unwrap() - 1;
                    out.push((m.start(), m.end(), idx));
                }
            }
        }
    }
}

/// Python str.isspace.
fn py_space(c: char) -> bool {
    matches!(c, '\t' | '\n' | '\x0b' | '\x0c' | '\r' | '\x1c'..='\x1f' | ' ' | '\u{85}' | '\u{a0}' | '\u{1680}'
        | '\u{2000}'..='\u{200a}' | '\u{2028}' | '\u{2029}' | '\u{202f}' | '\u{205f}' | '\u{3000}')
}

fn splitlines(text: &str) -> Vec<&str> {
    let mut out = Vec::new();
    let b = text.as_bytes();
    let mut start = 0;
    let mut iter = text.char_indices();
    while let Some((i, c)) = iter.next() {
        if matches!(c, '\n' | '\r' | '\x0b' | '\x0c' | '\x1c' | '\x1d' | '\x1e' | '\u{85}' | '\u{2028}' | '\u{2029}') {
            out.push(&text[start..i]);
            let mut end = i + c.len_utf8();
            if c == '\r' && b.get(end) == Some(&b'\n') {
                iter.next();
                end += 1;
            }
            start = end;
        }
    }
    if start < text.len() {
        out.push(&text[start..]);
    }
    out
}

/// Append the line to `out` with code, link targets, URLs and comments blanked.
fn push_masked(re: &regex::Regex, line: &str, out: &mut String) {
    let mut last = 0;
    for m in re.find_iter(line) {
        out.push_str(&line[last..m.start()]);
        for _ in 0..line[m.start()..m.end()].chars().count() {
            out.push('\0');
        }
        last = m.end();
    }
    out.push_str(&line[last..]);
}

/// The masked prose lines of a file joined with \n.
struct Prose {
    text: String,
    /// Per prose line: original line number and byte range in `text`.
    lines: Vec<(usize, usize, usize)>,
}

impl Prose {
    fn new(text: &str, mask_re: &regex::Regex) -> Prose {
        let lines = splitlines(text);
        let mut out = Prose { text: String::with_capacity(text.len()), lines: Vec::new() };
        let mut in_code = false;
        let mut in_front = lines.first().map_or(false, |l| l.trim_matches(py_space) == "---");
        for (i, line) in lines.iter().enumerate() {
            let lineno = i + 1;
            if in_front {
                if lineno > 1 && line.trim_matches(py_space) == "---" {
                    in_front = false;
                }
                continue;
            }
            let ls = line.trim_start_matches(py_space);
            if ls.starts_with("```") || ls.starts_with("~~~") {
                in_code = !in_code;
                continue;
            }
            if in_code || line.contains(IGNORE) || ls.starts_with('|') {
                continue;
            }
            if !out.lines.is_empty() {
                out.text.push('\n');
            }
            let start = out.text.len();
            push_masked(mask_re, line, &mut out.text);
            out.lines.push((lineno, start, out.text.len()));
        }
        out
    }

    /// Prose line index, line number and 1-based code point column of a byte offset.
    fn locate(&self, byte: usize) -> (usize, usize, usize) {
        let i = self.lines.partition_point(|&(_, s, _)| s <= byte) - 1;
        let (lineno, s, _) = self.lines[i];
        (i, lineno, self.text[s..byte].chars().count() + 1)
    }
}

fn is_finnish(text: &str, lang_fi: &regex::Regex) -> bool {
    if !text.starts_with("---") {
        return false;
    }
    match text[3..].find("\n---") {
        Some(p) => lang_fi.is_match(&text[..p + 3]),
        _ => false,
    }
}

fn check<'a>(
    name: &'a str,
    text: &str,
    rules: &'a [Rule],
    vocab: &Option<Vocab<'a>>,
    mask_re: &regex::Regex,
    lang_fi: &regex::Regex,
    per_line_vocab: bool,
    orig: Option<&str>,
) -> Vec<Finding<'a>> {
    let fi = is_finnish(text, lang_fi);
    let prose = Prose::new(text, mask_re);
    // With remapped characters, matched text is read back from the original file.
    let orig_prose = orig.map(|o| Prose::new(o, mask_re));
    if prose.lines.is_empty() {
        return Vec::new();
    }
    // (line, column, sequence of the rule in Python's discovery order, finding)
    let mut found: Vec<(usize, usize, usize, Finding<'a>)> = Vec::new();
    let mut spans: Vec<(usize, usize)> = Vec::new();
    let push = |found: &mut Vec<_>, seq: usize, rule: &'a Rule, line: usize, column: usize, m: &str| {
        found.push((
            line,
            column,
            seq,
            Finding {
                file: name,
                line,
                column,
                severity: &rule.severity,
                rule: &rule.id,
                matched: match &orig_prose {
                    None => m.to_string(),
                    Some(o) => {
                        let off = m.as_ptr() as usize - prose.text.as_ptr() as usize;
                        let from = prose.text[..off].chars().count();
                        o.text.chars().skip(from).take(m.chars().count()).collect()
                    }
                },
                message: &rule.message,
                suggestion: &rule.suggestion,
            },
        ));
    };

    if let Some(v) = vocab {
        let mut vm: Vec<(usize, usize, usize)> = Vec::new();
        if per_line_vocab {
            for &(_, s, e) in &prose.lines {
                let l = &prose.text[s..e];
                if v.prefilter.is_match(l) {
                    let n = vm.len();
                    v.matches(l, &mut vm);
                    for h in &mut vm[n..] {
                        h.0 += s;
                        h.1 += s;
                    }
                }
            }
        } else {
            v.matches(&prose.text, &mut vm);
        }
        for (s, e, idx) in vm {
            let rule = v.rules[idx];
            let m = &prose.text[s..e];
            if m != rule.suggestion {
                let (_, line, col) = prose.locate(s);
                push(&mut found, 0, rule, line, col, m);
            }
        }
    }

    let mut seq = 0;
    for rule in rules.iter().filter(|r| !r.vocabulary) {
        seq += 1;
        spans.clear();
        if let Some(j) = &rule.joined {
            j.spans(&prose.text, rule.has_osuma, &mut spans);
            for &(s, e) in &spans {
                let (_, line, col) = prose.locate(s);
                push(&mut found, seq, rule, line, col, &prose.text[s..e]);
            }
        } else {
            let pat = if fi { rule.pattern_fi.as_ref().or(rule.pattern.as_ref()) } else { rule.pattern.as_ref() }.unwrap();
            let run_line = |found: &mut Vec<_>, spans: &mut Vec<(usize, usize)>, lineno: usize, s: usize, e: usize| {
                let l = &prose.text[s..e];
                if let Some(rx) = &pat.relaxed {
                    if !rx.is_match(l) {
                        return;
                    }
                }
                spans.clear();
                pat.re.spans(l, rule.has_osuma, spans);
                for &(ms, me) in spans.iter() {
                    push(found, seq, rule, lineno, l[..ms].chars().count() + 1, &l[ms..me]);
                }
            };
            if let Some(c) = &rule.cand {
                let mut last = usize::MAX;
                for m in c.find_iter(&prose.text) {
                    let (i, _, _) = prose.locate(m.start());
                    if i != last {
                        last = i;
                        let (lineno, s, e) = prose.lines[i];
                        run_line(&mut found, &mut spans, lineno, s, e);
                    }
                }
            } else {
                for &(lineno, s, e) in &prose.lines {
                    run_line(&mut found, &mut spans, lineno, s, e);
                }
            }
        }
    }
    found.sort_by_key(|f| (f.0, f.1, f.2));
    found.into_iter().map(|f| f.3).collect()
}

fn main() {
    let mut rules_dir: Option<String> = None;
    let mut json = false;
    let mut files = Vec::new();
    let mut args = std::env::args().skip(1);
    while let Some(a) = args.next() {
        match a.as_str() {
            "--rules" => rules_dir = args.next(),
            "--json" => json = true,
            _ => files.push(a),
        }
    }
    let Some(rules_dir) = rules_dir else {
        eprintln!("usage: check_rust --rules DIR [--json] FILE...");
        exit(2)
    };
    let root = Path::new(&rules_dir);
    let rules = load_rules(root, false);
    let vocab = vocabulary_pattern(&rules, false);
    // Rules with Python's own definition of a word, built when a file needs them.
    let faith_rules: std::sync::OnceLock<Vec<Rule>> = std::sync::OnceLock::new();
    let faith_vocab: std::sync::OnceLock<Option<Vocab>> = std::sync::OnceLock::new();
    let differ = regex::Regex::new(r"[\w--[\p{L}\p{N}_]]|[\p{L}\p{N}_--\w]").unwrap();
    // Remapping is only sound when no rule text contains such a character itself.
    let rules_differ = ["sanasto.csv", "regex.csv"]
        .iter()
        .any(|f| differ.is_match(&std::fs::read_to_string(root.join("vocabulary").join(f)).unwrap()));
    let per_line_vocab = std::env::var("CHECK_VOCAB").map_or(true, |v| v != "joined");
    let mask_re = regex::Regex::new(r"`[^`\n]+`|\]\([^)\n]*\)|<?https?://[^\s>)]+>?|<!--.*?-->").unwrap();
    let lang_fi = regex::Regex::new(r"(?m)^lang:\s*fi\s*$").unwrap();

    let process = |i: usize| -> Vec<Finding> {
        let name = &files[i];
        let raw = std::fs::read_to_string(name).unwrap_or_else(|e| {
            eprintln!("{name}: {e}");
            exit(2)
        });
        // Python text mode uses universal newlines.
        let text = if raw.contains('\r') { raw.replace("\r\n", "\n").replace('\r', "\n") } else { raw };
        // Only a file with a character that the two definitions of a word treat
        // differently needs the faithful rules.
        if text.is_ascii() || !differ.is_match(&text) {
            check(name, &text, &rules, &vocab, &mask_re, &lang_fi, per_line_vocab, None)
        } else if !rules_differ {
            // Swap each differing character for one of the same class in Python's
            // sense, a letter or a symbol, so the fast rules give Python's answer.
            let mapped = differ.replace_all(&text, |c: &regex::Captures| {
                if py_word(c[0].chars().next().unwrap()) { "ж" } else { "§" }.to_string()
            });
            check(name, &mapped, &rules, &vocab, &mask_re, &lang_fi, per_line_vocab, Some(&text))
        } else {
            let fr = faith_rules.get_or_init(|| load_rules(root, true));
            let fv = faith_vocab.get_or_init(|| vocabulary_pattern(fr, true));
            check(name, &text, fr, fv, &mask_re, &lang_fi, per_line_vocab, None)
        }
    };

    // Files are checked on all cores (CHECK_THREADS=1 forces one); results keep file order.
    let threads = std::env::var("CHECK_THREADS")
        .ok()
        .and_then(|v| v.parse::<usize>().ok())
        .unwrap_or_else(|| std::thread::available_parallelism().map_or(1, |n| n.get()))
        .min(files.len().max(1));
    let mut per_file: Vec<Vec<Finding>> = Vec::new();
    if threads <= 1 {
        per_file.extend((0..files.len()).map(&process));
    } else {
        let next = std::sync::atomic::AtomicUsize::new(0);
        let mut parts: Vec<Vec<(usize, Vec<Finding>)>> = Vec::new();
        std::thread::scope(|sc| {
            let hs: Vec<_> = (0..threads)
                .map(|_| {
                    sc.spawn(|| {
                        let mut mine = Vec::new();
                        loop {
                            let i = next.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                            if i >= files.len() {
                                break;
                            }
                            mine.push((i, process(i)));
                        }
                        mine
                    })
                })
                .collect();
            for h in hs {
                parts.push(h.join().unwrap());
            }
        });
        let mut all: Vec<(usize, Vec<Finding>)> = parts.into_iter().flatten().collect();
        all.sort_by_key(|x| x.0);
        per_file.extend(all.into_iter().map(|x| x.1));
    }
    let findings: Vec<Finding> = per_file.into_iter().flatten().collect();
    let mut out = std::io::BufWriter::new(std::io::stdout().lock());
    if json {
        serde_json::to_writer_pretty(&mut out, &findings).unwrap();
        writeln!(out).unwrap();
    } else {
        for f in &findings {
            let arrow = if f.suggestion.is_empty() { String::new() } else { format!("  → {}", f.suggestion) };
            writeln!(out, "{}:{}:{}  {}  {:?}: {}{}", f.file, f.line, f.column, f.severity, f.matched, f.message, arrow).unwrap();
        }
    }
    out.flush().unwrap();
    exit(if findings.iter().any(|f| f.severity == "virhe") { 1 } else { 0 });
}
