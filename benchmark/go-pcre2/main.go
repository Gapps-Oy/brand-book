// Go port of gapps-brand/scripts/check_text.py (check and --json only) on PCRE2 with JIT, through
// cgo (see pcre2.go).
//
// It follows the Python structure: the vocabulary is one caseless alternation scanned over the
// joined prose, rules that cannot cross a newline run once over the joined prose, the others per
// line. PCRE2 runs with UTF and UCP. Python's \s is an explicit class, and in a file that has marks
// or connector punctuation (which PCRE2's UCP \w counts as word characters and Python's does not)
// \w, \W, \b and \B are rewritten to Python's definition.
package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const ignoreMarker = "check-text: ignore"
const finnishHeading = `(?=#+\s.*[äöåÄÖÅ])`
const maskPattern = "`[^`\\n]+`|\\]\\([^)\\n]*\\)|<?https?://[^\\s>)]+>?|<!--.*?-->"

// pySpace is Python's str.isspace as the inside of a character class.
const pySpaceClass = `\t-\r\x1c-\x1f \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// pyWordClass is Python's \w, the inside of a class.
const pyWordClass = `\p{L}\p{N}_`

var severityMap = map[string]string{"erisnimi": "", "kielletty": "virhe", "oikea_muoto": "virhe", "vältä": "huomio"}

// pythonClasses rewrites \s and \S to Python's whitespace, and with words also \w, \W, \b, \B to
// Python's word.
func pythonClasses(p string, words bool) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			n := p[i+1]
			i++
			switch {
			case n == 's' && inClass:
				b.WriteString(pySpaceClass)
			case n == 's':
				b.WriteString("[" + pySpaceClass + "]")
			case n == 'S' && !inClass:
				b.WriteString("[^" + pySpaceClass + "]")
			case (n == 'S' || n == 'W') && inClass:
				die(fmt.Errorf(`\S or \W inside a character class is not supported`))
			case words && n == 'w' && inClass:
				b.WriteString(pyWordClass)
			case words && n == 'w':
				b.WriteString("[" + pyWordClass + "]")
			case words && n == 'W':
				b.WriteString("[^" + pyWordClass + "]")
			case words && n == 'b' && !inClass:
				w := "[" + pyWordClass + "]"
				b.WriteString("(?:(?<=" + w + ")(?!" + w + ")|(?<!" + w + ")(?=" + w + "))")
			case words && n == 'B' && !inClass:
				w := "[" + pyWordClass + "]"
				b.WriteString("(?:(?<=" + w + ")(?=" + w + ")|(?<!" + w + ")(?!" + w + "))")
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
			}
			continue
		}
		if inClass {
			if c == ']' {
				inClass = false
			}
		} else if c == '[' {
			inClass = true
			b.WriteByte(c)
			i++
			if i < len(p) && p[i] == '^' {
				b.WriteByte('^')
				i++
			}
			if i < len(p) && p[i] == ']' {
				b.WriteString(`\]`)
				i++
			}
			i--
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// crossesLines is the CROSSES_LINES test of the Python script.
func crossesLines(p string) bool {
	return strings.Contains(p, `\s`) || strings.Contains(p, `[^`) || strings.Contains(p, `\W`)
}

func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()[]{}|^$`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// pre is a cheap necessary condition of a rule. textOK tells that it is also valid on the whole
// joined prose, where a failure skips the rule at once; otherwise it is only valid on one line.
type pre struct {
	textOK bool
	f      func(string) bool
}

func hasAny(l string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(l, n) {
			return true
		}
	}
	return false
}

// upperRun6 is the condition of the isot-kirjaimet rule: a run of six capital letters.
func upperRun6(s string) bool {
	n := 0
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || r == 'Ä' || r == 'Ö' {
			n++
			if n >= 6 {
				return true
			}
		} else {
			n = 0
		}
	}
	return false
}

// repeatedCandidate is a necessary condition of toistuva-sana: a trailing run of one space or tab
// separated token starts the next token. The run starts with the first character of the next
// token, so each place where that character occurs in the earlier token is tried.
func repeatedCandidate(l string) bool {
	prev := ""
	for len(l) > 0 {
		for len(l) > 0 && (l[0] == ' ' || l[0] == '\t') {
			l = l[1:]
		}
		if len(l) == 0 {
			break
		}
		end := strings.IndexAny(l, " \t")
		if end < 0 {
			end = len(l)
		}
		tok := l[:end]
		l = l[end:]
		c0, _ := utf8.DecodeRuneInString(tok)
		for i, ch := range prev {
			if ch == c0 && strings.HasPrefix(tok, prev[i:]) {
				return true
			}
		}
		prev = tok
	}
	return false
}

// headingCapital is a capital letter after the first word of a heading, the condition of otsikko-isot.
func headingCapital(l string) bool {
	if !strings.HasPrefix(l, "#") {
		return false
	}
	rest := strings.TrimLeftFunc(strings.TrimLeft(l, "#"), pySpace)
	rest = strings.TrimLeftFunc(rest, func(r rune) bool { return !pySpace(r) })
	for _, r := range rest {
		if (r >= 'A' && r <= 'Z') || r == 'Å' || r == 'Ä' || r == 'Ö' {
			return true
		}
	}
	return false
}

// prefilter gives the condition of a rule by its exact pattern, or nil. A pattern that is not listed
// (for example after a rule edit) runs without one. Every listed pattern is bounded to one line.
func prefilter(raw string) *pre {
	t := func(f func(string) bool) *pre { return &pre{true, f} }
	l := func(f func(string) bool) *pre { return &pre{false, f} }
	has := func(n ...string) *pre { return t(func(x string) bool { return hasAny(x, n...) }) }
	switch raw {
	case `(?<=\w)[ \t]+[-–—][ \t]+(?=\w)`:
		return has("-", "–", "—")
	case `(?<=\S)  +(?=\S)`:
		return has("  ")
	case `!{2,}`:
		return has("!!")
	case `\b[A-ZÄÖ]{6,}\b`:
		return t(upperRun6)
	case `(?<=\w) \([^)]*\)`:
		return has(" (")
	case `[ \t]/[ \t]`:
		return has(" /", "\t/")
	case `(?<![\w./:])(?![A-Z]+/[A-Z]+\b)[A-Za-zÅÄÖåäö]{3,}/[A-Za-zÅÄÖåäö]{3,}(?![\w/])`:
		return has("/")
	case `\b\w+\(s\)`:
		return has("(s)")
	case `\b(?:e\.g\.|i\.e\.)`:
		return has("e.g.", "i.e.")
	case `\w[ \t]+[,.:;](?=\s|$)`:
		return has(" ,", " .", " :", " ;", "\t,", "\t.", "\t:", "\t;")
	case `(?<![\w-])(\w+)[ \t]+\1\b(?!-)`:
		return l(repeatedCandidate)
	case `(?<=[a-zåäö]): (?=[a-zåäö])`:
		return has(": ")
	case `\bRP\b`:
		return has("RP")
	case `—`:
		return has("—")
	case `\bBQ\b`:
		return has("BQ")
	case `\bhtp\b`:
		return has("htp")
	case `\bGapps (?:OY|oy)\b`:
		return has("Gapps ")
	case `\bMonday CRM\b`:
		return has("Monday CRM")
	case `\b(?:Business-ID|Business Id|BusinessID)\b`:
		return has("Business")
	case `^#+\s*\d+(?:\.\d+)*\.?\s`, `^#+\s*(?:Step|Vaihe)\s+\d+\s*[-–—,:]`:
		return l(func(x string) bool { return strings.HasPrefix(x, "#") })
	case `^{suomi}#+\s+\S+(?:\s+\S+)*?\s+-?(?P<osuma>(?!(?:{erisnimet}))(?![A-ZÅÄÖ]{2,}\b)[A-ZÅÄÖ]\w*)`:
		return l(headingCapital)
	}
	return nil
}

// lazy compiles a pattern on first use. Safe for concurrent callers.
type lazy struct {
	once  sync.Once
	src   string
	multi bool
	re    *re
}

func (l *lazy) get() *re {
	l.once.Do(func() { l.re = compile(l.src, l.multi) })
	return l.re
}

type rule struct {
	id, message, suggestion, severity string
	vocabulary, whole, hasOsuma       bool
	pat                               [2]*lazy // normal and Finnish-file variants
	pre                               *pre
	osumaGroup                        [2]int
}

type vocab struct {
	re    *lazy
	rules []int
}

type ruleSet struct {
	rules []rule
	vocab *vocab
}

type sanastoRow struct{ termi, suositus, tyyppi, selitys string }
type regexRow struct{ id, kuvio, viesti, vakavuus string }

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

type rows struct {
	sanasto []sanastoRow
	regex   []regexRow
}

func readRows(root string) rows {
	var r rows
	for _, m := range readCSV(filepath.Join(root, "vocabulary", "sanasto.csv")) {
		r.sanasto = append(r.sanasto, sanastoRow{m["termi"], m["suositus"], m["tyyppi"], m["selitys"]})
	}
	for _, m := range readCSV(filepath.Join(root, "vocabulary", "regex.csv")) {
		r.regex = append(r.regex, regexRow{m["id"], m["kuvio"], m["viesti"], m["vakavuus"]})
	}
	return r
}

func isPyWord(r rune) bool {
	return r == '_' || unicode.In(r, unicode.L, unicode.Nd, unicode.Nl, unicode.No)
}

func buildSet(rs rows, faithful bool) *ruleSet {
	set := &ruleSet{}
	seen := map[string]bool{}
	var names []string
	for _, row := range rs.sanasto {
		// Tokens of [\w&.]+ whose first character is upper case.
		var cur []rune
		flush := func() {
			if len(cur) > 0 && unicode.IsUpper(cur[0]) && !seen[string(cur)] {
				seen[string(cur)] = true
				names = append(names, string(cur))
			}
			cur = cur[:0]
		}
		for _, c := range row.suositus {
			if isPyWord(c) || c == '&' || c == '.' {
				cur = append(cur, c)
			} else {
				flush()
			}
		}
		flush()
		if row.tyyppi == "erisnimi" {
			continue
		}
		set.rules = append(set.rules, rule{id: row.termi, vocabulary: true, message: row.selitys,
			suggestion: row.suositus, severity: severityMap[row.tyyppi]})
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := utf8.RuneCountInString(names[i]), utf8.RuneCountInString(names[j])
		if a != b {
			return a > b
		}
		return names[i] < names[j]
	})
	esc := make([]string, len(names))
	for i, n := range names {
		esc[i] = escape(n)
	}
	alternation := strings.Join(esc, "|")
	for _, row := range rs.regex {
		kuvio := strings.ReplaceAll(row.kuvio, "{erisnimet}", alternation)
		normal := strings.ReplaceAll(kuvio, "{suomi}", finnishHeading)
		fi := strings.ReplaceAll(kuvio, "{suomi}", "")
		whole := !crossesLines(normal)
		r := rule{id: row.id, message: row.viesti, severity: row.vakavuus, whole: whole,
			hasOsuma: strings.Contains(row.kuvio, "(?P<osuma>")}
		r.pre = prefilter(row.kuvio)
		r.pat[0] = &lazy{src: pythonClasses(normal, faithful), multi: whole}
		r.pat[1] = &lazy{src: pythonClasses(fi, faithful), multi: whole}
		set.rules = append(set.rules, r)
	}
	// Longer terms first; stable, so the rest keep file order.
	key := func(r *rule) int {
		if r.vocabulary {
			return -utf8.RuneCountInString(r.id)
		}
		return 0
	}
	sort.SliceStable(set.rules, func(i, j int) bool { return key(&set.rules[i]) < key(&set.rules[j]) })
	var idx []int
	for i := range set.rules {
		if set.rules[i].vocabulary {
			idx = append(idx, i)
		}
	}
	if len(idx) > 0 {
		// Terms that start with the same letter share one alternative guarded by that letter, so a
		// position is tested once per letter and not once per term. Terms with different first
		// letters cannot match at the same position, so the order between groups does not matter.
		first := func(i int) byte { return set.rules[i].id[0] }
		grouped := true
		for _, i := range idx {
			c := first(i)
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				grouped = false
			}
		}
		lower := func(c byte) byte {
			if c >= 'A' && c <= 'Z' {
				return c + 32
			}
			return c
		}
		var order []int
		var body string
		if grouped {
			var keys []byte
			for _, i := range idx {
				k := lower(first(i))
				if !strings.Contains(string(keys), string(k)) {
					keys = append(keys, k)
				}
			}
			var groups []string
			for _, k := range keys {
				var alts []string
				for _, i := range idx {
					if lower(first(i)) == k {
						alts = append(alts, "("+escape(set.rules[i].id)+")")
						order = append(order, i)
					}
				}
				up := strings.ToUpper(string(k))
				groups = append(groups, "(?=["+string(k)+up+"])(?:"+strings.Join(alts, "|")+")")
			}
			body = strings.Join(groups, "|")
		} else {
			order = idx
			var alts []string
			for _, i := range idx {
				alts = append(alts, "("+escape(set.rules[i].id)+")")
			}
			body = strings.Join(alts, "|")
		}
		lead := `(?<!\w)`
		if faithful {
			lead = `(?<![` + pyWordClass + `])`
		}
		set.vocab = &vocab{re: &lazy{src: "(?i)" + lead + "(?:" + body + ")"}, rules: order}
	}
	return set
}

type finding struct {
	file       string
	line       int
	column     int
	severity   string
	rule       string
	match      *string
	message    string
	suggestion string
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

type ctx struct {
	rows     rows
	normal   *ruleSet
	faithful *ruleSet
	fOnce    sync.Once
	mask     *re
	langFi   *re
	exotic   *re
}

// prose is the masked prose lines of a file joined with \n.
type prose struct {
	text  string
	lines [][3]int // line number, byte start and end in text
}

func (c *ctx) newProse(w *worker, text string) prose {
	lines := splitLines(text)
	var sb strings.Builder
	sb.Grow(len(text))
	var out prose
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
		if len(out.lines) > 0 {
			sb.WriteByte('\n')
		}
		start := sb.Len()
		if !strings.ContainsAny(line, "`") && !strings.Contains(line, "](") && !strings.Contains(line, "http") && !strings.Contains(line, "<!--") {
			sb.WriteString(line)
		} else {
			last := 0
			w.find(c.mask, line, func(ov []cSize) {
				s, e := int(ov[0]), int(ov[1])
				sb.WriteString(line[last:s])
				sb.WriteString(strings.Repeat("\x00", utf8.RuneCountInString(line[s:e])))
				last = e
			})
			sb.WriteString(line[last:])
		}
		out.lines = append(out.lines, [3]int{no, start, sb.Len()})
	}
	out.text = sb.String()
	return out
}

func (p *prose) locate(byteOff int) (int, int) {
	i := sort.Search(len(p.lines), func(i int) bool { return p.lines[i][1] > byteOff }) - 1
	l := p.lines[i]
	return l[0], utf8.RuneCountInString(p.text[l[1]:byteOff]) + 1
}

func (c *ctx) isFinnish(w *worker, text string) bool {
	if !strings.HasPrefix(text, "---") {
		return false
	}
	i := strings.Index(text[3:], "\n---")
	if i < 0 {
		return false
	}
	return w.matches(c.langFi, text[:i+3])
}

type raw struct {
	f     finding
	order int
}

func (c *ctx) check(w *worker, name, text string) []finding {
	p := c.newProse(w, text)
	if len(p.lines) == 0 {
		return nil
	}
	set := c.normal
	if !isASCII(p.text) && w.matches(c.exotic, p.text) {
		c.fOnce.Do(func() { c.faithful = buildSet(c.rows, true) })
		set = c.faithful
	}
	fi := 0
	if c.isFinnish(w, text) {
		fi = 1
	}
	var found []raw
	add := func(order int, r *rule, line, col int, m *string) {
		found = append(found, raw{finding{name, line, col, r.severity, r.id, m, r.message, r.suggestion}, order})
	}
	if v := set.vocab; v != nil {
		w.find(v.re.get(), p.text, func(ov []cSize) {
			idx := -1
			for g := 1; g < len(ov)/2; g++ {
				if uint64(ov[2*g]) != unset {
					idx = g - 1
					break
				}
			}
			r := &set.rules[v.rules[idx]]
			m := p.text[ov[0]:ov[1]]
			if m != r.suggestion {
				line, col := p.locate(int(ov[0]))
				add(0, r, line, col, &m)
			}
		})
	}
	order := 0
	for i := range set.rules {
		r := &set.rules[i]
		if r.vocabulary {
			continue
		}
		order++
		re := r.pat[fi].get()
		g := 0
		if r.hasOsuma {
			g = re.group("osuma")
		}
		emit := func(hay string, lineno int, base int) func(ov []cSize) {
			return func(ov []cSize) {
				s, e := ov[2*g], ov[2*g+1]
				if uint64(s) == unset {
					add(order, r, lineno, 0, nil)
					return
				}
				m := hay[s:e]
				if lineno == 0 {
					line, col := p.locate(int(s))
					add(order, r, line, col, &m)
				} else {
					add(order, r, lineno, utf8.RuneCountInString(hay[:s])+1, &m)
				}
			}
		}
		if r.pre != nil && r.pre.textOK && !r.pre.f(p.text) {
			continue
		}
		if r.whole && r.pre == nil {
			w.find(re, p.text, emit(p.text, 0, 0))
			continue
		}
		for _, l := range p.lines {
			hay := p.text[l[1]:l[2]]
			if r.pre != nil && !r.pre.f(hay) {
				continue
			}
			w.find(re, hay, emit(hay, l[0], 0))
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		a, b := &found[i], &found[j]
		if a.f.line != b.f.line {
			return a.f.line < b.f.line
		}
		if a.f.column != b.f.column {
			return a.f.column < b.f.column
		}
		return a.order < b.order
	})
	out := make([]finding, len(found))
	for i := range found {
		out[i] = found[i].f
	}
	return out
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// jsonString writes s the way Python's json.dumps(ensure_ascii=False) does.
func jsonString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

func writeJSON(w *bufio.Writer, all []finding) {
	if len(all) == 0 {
		w.WriteString("[]\n")
		return
	}
	var b strings.Builder
	b.WriteString("[\n")
	for i, f := range all {
		b.WriteString("  {\n    \"file\": ")
		jsonString(&b, f.file)
		b.WriteString(",\n    \"line\": " + strconv.Itoa(f.line))
		b.WriteString(",\n    \"column\": " + strconv.Itoa(f.column))
		b.WriteString(",\n    \"severity\": ")
		jsonString(&b, f.severity)
		b.WriteString(",\n    \"rule\": ")
		jsonString(&b, f.rule)
		b.WriteString(",\n    \"match\": ")
		if f.match == nil {
			b.WriteString("null")
		} else {
			jsonString(&b, *f.match)
		}
		b.WriteString(",\n    \"message\": ")
		jsonString(&b, f.message)
		b.WriteString(",\n    \"suggestion\": ")
		jsonString(&b, f.suggestion)
		b.WriteString("\n  }")
		if i < len(all)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		if b.Len() > 1<<16 {
			w.WriteString(b.String())
			b.Reset()
		}
	}
	b.WriteString("]\n")
	w.WriteString(b.String())
}

func main() {
	debug.SetGCPercent(-1)
	debug.SetMemoryLimit(2 << 30)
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
		die(fmt.Errorf("usage: check_go_pcre2 --rules DIR [--json] FILE..."))
	}
	rs := readRows(root)
	c := &ctx{rows: rs, normal: buildSet(rs, false)}
	c.mask = compile(pythonClasses(maskPattern, false), false)
	c.langFi = compile(pythonClasses(`(?m)^lang:\s*fi\s*$`, false), false)
	c.exotic = compile(`(?!_)[\p{Mn}\p{Pc}]`, false)
	// Compile every pattern up front, so the cost is not inside a worker.
	for i := range c.normal.rules {
		r := &c.normal.rules[i]
		if r.vocabulary {
			continue
		}
		r.pat[0].get()
		if !r.whole {
			r.pat[1].get()
		}
	}
	if c.normal.vocab != nil {
		c.normal.vocab.re.get()
	}

	// Files are checked on all cores (CHECK_THREADS=1 forces one); results keep file order.
	threads := runtime.NumCPU()
	if v, err := strconv.Atoi(os.Getenv("CHECK_THREADS")); err == nil && v > 0 {
		threads = v
	}
	if threads > len(files) {
		threads = len(files)
	}
	if threads < 1 {
		threads = 1
	}
	results := make([][]finding, len(files))
	var wg sync.WaitGroup
	var mu sync.Mutex
	next := 0
	for t := 0; t < threads; t++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := newWorker()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= len(files) {
					return
				}
				b, err := os.ReadFile(files[i])
				if err != nil {
					die(err)
				}
				if !utf8.Valid(b) {
					die(fmt.Errorf("%s: not valid UTF-8", files[i]))
				}
				text := string(b)
				// Python text mode uses universal newlines.
				if strings.Contains(text, "\r") {
					text = strings.ReplaceAll(text, "\r\n", "\n")
					text = strings.ReplaceAll(text, "\r", "\n")
				}
				results[i] = c.check(w, files[i], text)
			}
		}()
	}
	wg.Wait()
	var all []finding
	exit := 0
	for _, r := range results {
		all = append(all, r...)
	}
	for _, f := range all {
		if f.severity == "virhe" {
			exit = 1
		}
	}
	out := bufio.NewWriterSize(os.Stdout, 1<<16)
	if asJSON {
		writeJSON(out, all)
	} else {
		for _, f := range all {
			m := "None"
			if f.match != nil {
				m = strconv.Quote(*f.match)
			}
			arrow := ""
			if f.suggestion != "" {
				arrow = "  → " + f.suggestion
			}
			fmt.Fprintf(out, "%s:%d:%d  %s  %s: %s%s\n", f.file, f.line, f.column, f.severity, m, f.message, arrow)
		}
	}
	out.Flush()
	os.Exit(exit)
}
