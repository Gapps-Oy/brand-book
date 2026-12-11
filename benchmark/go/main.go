package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
)

const ignoreMarker = "check-text: ignore"
const finnishHeading = `(?=#+\s.*[äöåÄÖÅ])`

var severityMap = map[string]string{"erisnimi": "", "kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio"}

var maskRe = regexp2.MustCompile("`[^`\\n]+`|\\]\\([^)\\n]*\\)|<?https?://[^\\s>)]+>?|<!--.*?-->", regexp2.None)
var langFi = regexp2.MustCompile(`^lang:\s*fi\s*$`, regexp2.Multiline)
var wordsRe = compile(`[\w&.]+`, regexp2.None)

type rule struct {
	id, message, suggestion, severity string
	vocabulary                        bool
	pattern, patternFi                *regexp2.Regexp
	hasOsuma                          bool
}

type finding struct {
	File       string  `json:"file"`
	Line       int     `json:"line"`
	Column     int     `json:"column"`
	Severity   string  `json:"severity"`
	Rule       string  `json:"rule"`
	Match      *string `json:"match"`
	Message    string  `json:"message"`
	Suggestion string  `json:"suggestion"`
}

func die(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

func readCSV(path string) []map[string]string {
	f, err := os.Open(path)
	if err != nil {
		die(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		die(err)
	}
	var rows []map[string]string
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, h := range recs[0] {
			if i < len(rec) {
				row[h] = rec[i]
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Python's \w is alphanumeric (L, Nd, Nl, No) plus underscore, unlike .NET's \w, which adds
// Mn and Pc and drops No. Rewrite \w, \W, \b and \B so they follow Python.
const pyWord = `\p{L}\p{Nd}\p{Nl}\p{No}_`

func pyWordClasses(p string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			n := p[i+1]
			i++
			switch {
			case n == 'w' && inClass:
				b.WriteString(pyWord)
			case n == 'w':
				b.WriteString("[" + pyWord + "]")
			case n == 'W' && !inClass:
				b.WriteString("[^" + pyWord + "]")
			case n == 'b' && !inClass:
				b.WriteString("(?:(?<=[" + pyWord + "])(?![" + pyWord + "])|(?<![" + pyWord + "])(?=[" + pyWord + "]))")
			case n == 'B' && !inClass:
				b.WriteString("(?:(?<=[" + pyWord + "])(?=[" + pyWord + "])|(?<![" + pyWord + "])(?![" + pyWord + "]))")
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
			}
			continue
		}
		if c == '[' && !inClass {
			inClass = true
		} else if c == ']' && inClass {
			inClass = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

func compile(p string, opts regexp2.RegexOptions) *regexp2.Regexp {
	p = pyWordClasses(strings.ReplaceAll(p, "(?P<", "(?<"))
	re, err := regexp2.Compile(p, opts)
	if err != nil {
		die(fmt.Errorf("pattern %q: %v", p, err))
	}
	return re
}

func loadRules(root string) []rule {
	var rules []rule
	names := map[string]bool{}
	for _, row := range readCSV(filepath.Join(root, "vocabulary", "sanasto.csv")) {
		m, _ := wordsRe.FindStringMatch(row["suositus"])
		for m != nil {
			w := m.String()
			r, _ := utf8.DecodeRuneInString(w)
			if unicode.IsUpper(r) {
				names[w] = true
			}
			m, _ = wordsRe.FindNextMatch(m)
		}
		if row["tyyppi"] == "erisnimi" {
			continue
		}
		p := compile(`(?<!\w)`+regexp2.Escape(row["termi"]), regexp2.IgnoreCase)
		rules = append(rules, rule{id: row["termi"], pattern: p, patternFi: p, vocabulary: true,
			message: row["selitys"], suggestion: row["suositus"], severity: severityMap[row["tyyppi"]]})
	}
	var nl []string
	for n := range names {
		nl = append(nl, n)
	}
	sort.Slice(nl, func(i, j int) bool {
		a, b := utf8.RuneCountInString(nl[i]), utf8.RuneCountInString(nl[j])
		if a != b {
			return a > b
		}
		return nl[i] < nl[j]
	})
	for i, n := range nl {
		nl[i] = regexp2.Escape(n)
	}
	alternation := strings.Join(nl, "|")
	for _, row := range readCSV(filepath.Join(root, "vocabulary", "regex.csv")) {
		kuvio := strings.ReplaceAll(row["kuvio"], "{erisnimet}", alternation)
		rules = append(rules, rule{id: row["id"],
			pattern:   compile(strings.ReplaceAll(kuvio, "{suomi}", finnishHeading), regexp2.None),
			patternFi: compile(strings.ReplaceAll(kuvio, "{suomi}", ""), regexp2.None),
			message:   row["viesti"], severity: row["vakavuus"],
			hasOsuma: strings.Contains(kuvio, "(?P<osuma>")})
	}
	key := func(r rule) int {
		if r.vocabulary {
			return -utf8.RuneCountInString(r.id)
		}
		return 0
	}
	sort.SliceStable(rules, func(i, j int) bool { return key(rules[i]) < key(rules[j]) })
	return rules
}

func pySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

func splitLines(s string) []string {
	var out []string
	start := 0
	for i, r := range s {
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			start = i + utf8.RuneLen(r)
			if r == '\r' && start < len(s) && s[start] == '\n' {
				start++
			}
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func mask(line string) string {
	if !strings.ContainsAny(line, "`](<h") {
		return line
	}
	out, err := maskRe.ReplaceFunc(line, func(m regexp2.Match) string {
		return strings.Repeat("\x00", m.Length)
	}, -1, -1)
	if err != nil {
		die(err)
	}
	return out
}

type pline struct {
	no   int
	text string
}

func proseLines(text string) []pline {
	lines := splitLines(text)
	var out []pline
	inCode := false
	inFront := len(lines) > 0 && strings.TrimFunc(lines[0], pySpace) == "---"
	for i, line := range lines {
		no := i + 1
		if inFront {
			if no > 1 && strings.TrimFunc(line, pySpace) == "---" {
				inFront = false
			}
			continue
		}
		ls := strings.TrimLeftFunc(line, pySpace)
		if strings.HasPrefix(ls, "```") || strings.HasPrefix(ls, "~~~") {
			inCode = !inCode
			continue
		}
		if inCode || strings.Contains(line, ignoreMarker) || strings.HasPrefix(ls, "|") {
			continue
		}
		out = append(out, pline{no, mask(line)})
	}
	return out
}

func isFinnish(text string) bool {
	if !strings.HasPrefix(text, "---") {
		return false
	}
	i := strings.Index(text[3:], "\n---")
	if i < 0 {
		return false
	}
	end := i + 3
	ok, _ := langFi.MatchString(text[:end])
	return end > 0 && ok
}

func makeFinding(name string, lineno int, r *rule, m *regexp2.Match) finding {
	f := finding{File: name, Line: lineno, Severity: r.severity, Rule: r.id, Message: r.message, Suggestion: r.suggestion}
	if r.hasOsuma {
		g := m.GroupByName("osuma")
		if g == nil || len(g.Captures) == 0 {
			f.Column = 0
			return f
		}
		f.Column = g.Captures[len(g.Captures)-1].Index + 1
		s := g.Captures[len(g.Captures)-1].String()
		f.Match = &s
		return f
	}
	f.Column = m.Index + 1
	s := m.String()
	f.Match = &s
	return f
}

func check(name, text string, rules []rule) []finding {
	findings := []finding{}
	fi := isFinnish(text)
	var vocab []*rule
	var patterns []*rule
	for i := range rules {
		if rules[i].vocabulary {
			vocab = append(vocab, &rules[i])
		} else {
			patterns = append(patterns, &rules[i])
		}
	}
	var vocabRe *regexp2.Regexp
	if len(vocab) > 0 {
		parts := make([]string, len(vocab))
		for i, r := range vocab {
			parts[i] = fmt.Sprintf("(?<v%d>%s)", i, regexp2.Escape(r.id))
		}
		vocabRe = compile(`(?<!\w)(?:`+strings.Join(parts, "|")+")", regexp2.IgnoreCase)
	}
	for _, pl := range proseLines(text) {
		if vocabRe != nil {
			m, err := vocabRe.FindStringMatch(pl.text)
			for err == nil && m != nil {
				gs := m.Groups()
				for gi := 1; gi < len(gs); gi++ {
					if len(gs[gi].Captures) > 0 {
						r := vocab[gi-1]
						if m.String() != r.suggestion {
							findings = append(findings, makeFinding(name, pl.no, r, m))
						}
						break
					}
				}
				m, err = vocabRe.FindNextMatch(m)
			}
			if err != nil {
				die(err)
			}
		}
		for _, r := range patterns {
			re := r.pattern
			if fi {
				re = r.patternFi
			}
			m, err := re.FindStringMatch(pl.text)
			for err == nil && m != nil {
				findings = append(findings, makeFinding(name, pl.no, r, m))
				m, err = re.FindNextMatch(m)
			}
			if err != nil {
				die(err)
			}
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Column < findings[j].Column
	})
	return findings
}

func main() {
	args := os.Args[1:]
	root := ""
	asJSON := false
	var files []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--rules":
			i++
			if i >= len(args) {
				die(fmt.Errorf("--rules needs a directory"))
			}
			root = args[i]
		case "--json":
			asJSON = true
		default:
			files = append(files, args[i])
		}
	}
	if root == "" {
		die(fmt.Errorf("usage: check_go --rules DIR [--json] FILE..."))
	}
	rules := loadRules(root)
	all := []finding{}
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			die(err)
		}
		text := strings.ReplaceAll(string(b), "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
		all = append(all, check(name, text, rules)...)
	}
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	exit := 0
	for _, f := range all {
		if f.Severity == "virhe" {
			exit = 1
		}
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		enc.Encode(all)
	} else {
		for _, f := range all {
			m := ""
			if f.Match != nil {
				m = *f.Match
			}
			arrow := ""
			if f.Suggestion != "" {
				arrow = "  → " + f.Suggestion
			}
			fmt.Fprintf(w, "%s:%d:%d  %s  %q: %s%s\n", f.File, f.Line, f.Column, f.Severity, m, f.Message, arrow)
		}
	}
	w.Flush()
	os.Exit(exit)
}
