//! Rust port of gapps-brand/scripts/check_text.py (check and --json only).
use fancy_regex::Regex;
use serde::{Deserialize, Serialize};
use std::collections::HashSet;
use std::path::Path;
use std::process::exit;

const IGNORE: &str = "check-text: ignore";
const FINNISH_HEADING: &str = r"(?=#+\s.*[äöåÄÖÅ])";

struct Rule {
    id: String,
    pattern: Option<Regex>,
    pattern_fi: Option<Regex>,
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
struct Finding {
    file: String,
    line: usize,
    column: usize,
    severity: String,
    rule: String,
    #[serde(rename = "match")]
    matched: String,
    message: String,
    suggestion: String,
}

fn compile(p: &str) -> Regex {
    Regex::new(p).unwrap_or_else(|e| {
        eprintln!("bad pattern {p}: {e}");
        exit(2)
    })
}

fn is_word(c: char) -> bool {
    c.is_alphanumeric() || c == '_'
}

fn load_rules(root: &Path) -> Vec<Rule> {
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
            if is_word(c) || c == '&' || c == '.' {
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
        let kuvio = row.kuvio.replace("{erisnimet}", &alternation);
        let p = compile(&kuvio.replace("{suomi}", FINNISH_HEADING));
        let pfi = compile(&kuvio.replace("{suomi}", ""));
        let has_osuma = p.capture_names().any(|n| n == Some("osuma"));
        rules.push(Rule {
            id: row.id,
            pattern: Some(p),
            pattern_fi: Some(pfi),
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

fn vocabulary_pattern(rules: &[Rule]) -> Option<(Regex, Vec<&Rule>)> {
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
    Some((compile(&format!(r"(?i)(?<!\w)(?:{})", body)), vocab))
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
    let mut iter = text.char_indices().peekable();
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

fn mask(re: &Regex, line: &str) -> String {
    let mut out = String::with_capacity(line.len());
    let mut last = 0;
    for m in re.find_iter(line) {
        let m = m.unwrap();
        out.push_str(&line[last..m.start()]);
        for _ in 0..line[m.start()..m.end()].chars().count() {
            out.push('\0');
        }
        last = m.end();
    }
    out.push_str(&line[last..]);
    out
}

fn prose_lines(text: &str, mask_re: &Regex) -> Vec<(usize, String)> {
    let lines = splitlines(text);
    let mut out = Vec::new();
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
        out.push((lineno, mask(mask_re, line)));
    }
    out
}

fn is_finnish(text: &str, lang_fi: &Regex) -> bool {
    if !text.starts_with("---") {
        return false;
    }
    match text[3..].find("\n---") {
        Some(p) if p + 3 > 0 => lang_fi.is_match(&text[..p + 3]).unwrap(),
        _ => false,
    }
}

fn col(line: &str, byte: usize) -> usize {
    line[..byte].chars().count() + 1
}

fn check(name: &str, text: &str, rules: &[Rule], mask_re: &Regex, lang_fi: &Regex) -> Vec<Finding> {
    let mut findings = Vec::new();
    let fi = is_finnish(text, lang_fi);
    let vocab = vocabulary_pattern(rules);
    let patterns: Vec<&Rule> = rules.iter().filter(|r| !r.vocabulary).collect();
    for (lineno, line) in prose_lines(text, mask_re) {
        if let Some((vre, vocab)) = &vocab {
            for caps in vre.captures_iter(&line) {
                let caps = caps.unwrap();
                let m = caps.get(0).unwrap();
                let idx = (1..caps.len()).find(|&i| caps.get(i).is_some()).unwrap() - 1;
                let rule = vocab[idx];
                if m.as_str() != rule.suggestion {
                    findings.push(Finding {
                        file: name.to_string(),
                        line: lineno,
                        column: col(&line, m.start()),
                        severity: rule.severity.clone(),
                        rule: rule.id.clone(),
                        matched: m.as_str().to_string(),
                        message: rule.message.clone(),
                        suggestion: rule.suggestion.clone(),
                    });
                }
            }
        }
        for rule in &patterns {
            let re = if fi { rule.pattern_fi.as_ref() } else { rule.pattern.as_ref() }.unwrap();
            for caps in re.captures_iter(&line) {
                let caps = caps.unwrap();
                let m = if rule.has_osuma { caps.name("osuma").unwrap() } else { caps.get(0).unwrap() };
                findings.push(Finding {
                    file: name.to_string(),
                    line: lineno,
                    column: col(&line, m.start()),
                    severity: rule.severity.clone(),
                    rule: rule.id.clone(),
                    matched: m.as_str().to_string(),
                    message: rule.message.clone(),
                    suggestion: rule.suggestion.clone(),
                });
            }
        }
    }
    findings.sort_by_key(|f| (f.line, f.column));
    findings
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
    let rules = load_rules(Path::new(&rules_dir));
    let mask_re = compile(r"`[^`\n]+`|\]\([^)\n]*\)|<?https?://[^\s>)]+>?|<!--.*?-->");
    let lang_fi = compile(r"(?m)^lang:\s*fi\s*$");
    let mut findings = Vec::new();
    for name in &files {
        let raw = std::fs::read_to_string(name).unwrap_or_else(|e| {
            eprintln!("{name}: {e}");
            exit(2)
        });
        // Python text mode uses universal newlines.
        let text = raw.replace("\r\n", "\n").replace('\r', "\n");
        findings.extend(check(name, &text, &rules, &mask_re, &lang_fi));
    }
    if json {
        let out = std::io::stdout();
        serde_json::to_writer_pretty(out.lock(), &findings).unwrap();
        println!();
    } else {
        for f in &findings {
            let arrow = if f.suggestion.is_empty() { String::new() } else { format!("  → {}", f.suggestion) };
            println!("{}:{}:{}  {}  {:?}: {}{}", f.file, f.line, f.column, f.severity, f.matched, f.message, arrow);
        }
    }
    exit(if findings.iter().any(|f| f.severity == "virhe") { 1 } else { 0 });
}
