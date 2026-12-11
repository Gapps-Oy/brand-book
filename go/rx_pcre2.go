//go:build !windows && !regexp2

package main

// Engine for Linux and macOS: PCRE2 with its JIT, linked through cgo. It is not used on
// Windows, where Arbitrary Code Guard and EDR products can block the executable memory a JIT
// needs, so regexp2 serves there (rx_regexp2.go). Both engines give byte-identical output,
// which testdata/run.sh holds by comparing each against testdata/expected.
//
// A pattern whose JIT compile fails, because the system refuses executable memory, runs on
// the PCRE2 interpreter with the same limits. The checker therefore works where JIT memory
// is blocked, and NO_JIT=1 forces that path so the tests can run it anywhere.
//
// A rule that reaches the match or depth limit is skipped on that line and the run ends with
// exit code 2, so that one slow rule cannot stall a run.

/*
#cgo CFLAGS: -I${SRCDIR}/pcre2/src -DHAVE_CONFIG_H -DPCRE2_CODE_UNIT_WIDTH=8 -DSUPPORT_JIT -DSUPPORT_UNICODE -DPCRE2_STATIC -O2 -Wall -Wextra -Werror
#include <pcre2.h>
#include <stdlib.h>

// Every search stops after this many backtracking steps; a crafted pattern then reports a
// timeout instead of running for minutes. Real rules stay far below it.
#define RX_MATCH_LIMIT 20000000
#define RX_PAIRS 4096

typedef struct {
	pcre2_match_data *md;
	pcre2_match_context *mc;
	pcre2_jit_stack *st;
} rx_worker;

static rx_worker *rx_worker_new(void) {
	rx_worker *w = malloc(sizeof(rx_worker));
	w->md = pcre2_match_data_create(RX_PAIRS, NULL);
	w->mc = pcre2_match_context_create(NULL);
	pcre2_set_match_limit(w->mc, RX_MATCH_LIMIT);
	pcre2_set_depth_limit(w->mc, RX_MATCH_LIMIT);
	w->st = pcre2_jit_stack_create(32 * 1024, 16 << 20, NULL);
	pcre2_jit_stack_assign(w->mc, NULL, w->st);
	return w;
}

static pcre2_code *rx_compile(const char *p, size_t n, uint32_t opts, int nojit, int *err, size_t *off, int *ncap) {
	pcre2_code *c = pcre2_compile((PCRE2_SPTR)p, n, opts, err, off, NULL);
	if (!c) return NULL;
	// Where the system refuses executable memory, as SELinux deny_execmem or a hardened
	// runtime without the allow-jit entitlement can, the JIT fails; the pattern then stays
	// interpreter-only and pcre2_match interprets it with the same limits.
	if (!nojit) pcre2_jit_compile(c, PCRE2_JIT_COMPLETE);
	uint32_t k = 0;
	pcre2_pattern_info(c, PCRE2_INFO_CAPTURECOUNT, &k);
	*ncap = (int)k + 1;
	return c;
}

static int rx_group(pcre2_code *c, const char *name) {
	return pcre2_substring_number_from_name(c, (PCRE2_SPTR)name);
}

// One search from start. pcre2_match runs the JIT code when there is one and interprets
// the pattern otherwise. Returns its code; the ovector is in the worker.
static int rx_match(pcre2_code *c, rx_worker *w, const char *s, size_t n, size_t start) {
	return pcre2_match(c, (PCRE2_SPTR)s, n, start, 0, w->md, w->mc);
}

static PCRE2_SIZE *rx_ovector(rx_worker *w) { return pcre2_get_ovector_pointer(w->md); }
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// noJIT, set by NO_JIT=1, skips the JIT so that every pattern is interpreter-only, as when
// the system refuses JIT memory. Without it the interpreter path would go untested on hosts
// that allow the JIT. It sits next to NO_PREFILTER as a test switch.
var noJIT = func() C.int {
	if os.Getenv("NO_JIT") == "1" {
		return 1
	}
	return 0
}()

// Python's \w is alphanumeric (L, Nd, Nl, No) plus underscore; PCRE2's UCP \w adds Mn and Pc.
// Rewrite \w, \W, \b and \B so they follow Python.
const pyWord = `\p{L}\p{Nd}\p{Nl}\p{No}_`

// pySpace is Python's \s as the Go checker defines it: unicode.IsSpace plus the separators
// \x1c to \x1f. PCRE2's UCP \s would add U+180E, so the class is spelled out.
const pySpaceSet = `\t\n\v\f\r\x1c-\x20\x85\xa0\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// rewrite applies fn to every escape outside and inside classes; fn returns the replacement or
// "" to keep the escape.
func rewrite(p string, fn func(n byte, inClass bool) string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			n := p[i+1]
			i++
			if s := fn(n, inClass); s != "" {
				b.WriteString(s)
			} else {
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

func pyWordClasses(p string) string {
	return rewrite(p, func(n byte, inClass bool) string {
		switch {
		case n == 'w' && inClass:
			return pyWord
		case n == 'w':
			return "[" + pyWord + "]"
		case n == 'W' && !inClass:
			return "[^" + pyWord + "]"
		case n == 'b' && !inClass:
			return "(?:(?<=[" + pyWord + "])(?![" + pyWord + "])|(?<![" + pyWord + "])(?=[" + pyWord + "]))"
		case n == 'B' && !inClass:
			return "(?:(?<=[" + pyWord + "])(?=[" + pyWord + "])|(?<![" + pyWord + "])(?![" + pyWord + "]))"
		}
		return ""
	})
}

func pySpaceClasses(p string) string {
	return rewrite(p, func(n byte, inClass bool) string {
		switch {
		case n == 's' && inClass:
			return pySpaceSet
		case n == 's':
			return "[" + pySpaceSet + "]"
		case n == 'S' && !inClass:
			return "[^" + pySpaceSet + "]"
		}
		return ""
	})
}

// lowerPattern lowers the literal runes of a pattern and leaves escapes alone, as regexp2 does
// for a case-insensitive pattern.
func lowerPattern(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); {
		if p[i] == '\\' && i+1 < len(p) {
			b.WriteString(p[i : i+2])
			i += 2
			continue
		}
		r, sz := utf8.DecodeRuneInString(p[i:])
		b.WriteRune(unicode.ToLower(r))
		i += sz
	}
	return b.String()
}

// escape quotes a literal for PCRE2: ASCII punctuation and space get a backslash.
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_') {
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\x{%x}`, r)
				continue
			}
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

type rxOpts uint8

const (
	optNone      rxOpts = 0
	optMultiline rxOpts = 1
	optIgnore    rxOpts = 2
)

// rx is a compiled PCRE2 pattern. A case-insensitive pattern is compiled lowered and matched
// against the lowered subject, which is how regexp2 compares: unicode.ToLower of both sides.
type rx struct {
	code *C.pcre2_code
	ncap int
	ci   bool
	src  string
}

// compile compiles with Python-faithful space and word classes.
func compile(p string, opts rxOpts) *rx {
	ci := opts&optIgnore != 0
	if strings.HasPrefix(p, "(?i)") {
		ci, p = true, p[4:]
	}
	if ci {
		p = lowerPattern(p)
	}
	p = strings.ReplaceAll(p, "(?P<", "(?<")
	p = pyWordClasses(pySpaceClasses(p))
	copts := C.uint32_t(C.PCRE2_UTF | C.PCRE2_UCP)
	if opts&optMultiline != 0 {
		copts |= C.PCRE2_MULTILINE
	}
	var cerr C.int
	var off C.size_t
	var ncap C.int
	cp := C.CString(p)
	defer C.free(unsafe.Pointer(cp))
	code := C.rx_compile(cp, C.size_t(len(p)), copts, noJIT, &cerr, &off, &ncap)
	if code == nil {
		var buf [256]C.PCRE2_UCHAR8
		C.pcre2_get_error_message(cerr, &buf[0], 256)
		die(fmt.Errorf("pattern %q: %s at %d", p, C.GoString((*C.char)(unsafe.Pointer(&buf[0]))), int(off)))
	}
	if int(ncap) > C.RX_PAIRS {
		die(fmt.Errorf("pattern %q has too many groups", p))
	}
	return &rx{code: code, ncap: int(ncap), ci: ci, src: p}
}

func (r *rx) group(name string) int {
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	n := int(C.rx_group(r.code, cn))
	if n < 0 {
		return -1
	}
	return n
}

// errLimit is a search stopped by the match, depth or JIT stack limit.
var errLimit = errors.New("match limit")

type worker struct{ w *C.rx_worker }

var rxWorkers = sync.Pool{New: func() any { return &worker{C.rx_worker_new()} }}

func getWorker() *worker  { return rxWorkers.Get().(*worker) }
func putWorker(w *worker) { rxWorkers.Put(w) }

// subj is one subject: its original runes, the string the pattern runs on and a byte to rune
// offset cache.
type subj struct {
	rs       []rune
	s, lower string
	bo, ro   int
}

func newSubj(rs []rune, s, lower string) *subj { return &subj{rs: rs, s: s, lower: lower} }

func subjOf(s string) *subj {
	v := valid(s)
	return &subj{rs: []rune(v), s: v}
}

func (s *subj) text(ci bool) string {
	if !ci {
		return s.s
	}
	if s.lower == "" && s.s != "" {
		s.lower = strings.ToLower(s.s)
	}
	return s.lower
}

// rune converts a byte offset of t to a rune index.
func (s *subj) rune(t string, b int) int {
	if b < s.bo {
		s.bo, s.ro = 0, 0
	}
	s.ro += utf8.RuneCountInString(t[s.bo:b])
	s.bo = b
	return s.ro
}

// match is one match in rune indexes; g holds start, end pairs, -1 for a group not taking part.
type match struct {
	sub *subj
	g   []int
}

func (m *match) start() int { return m.g[0] }
func (m *match) str() string {
	return string(m.sub.rs[m.g[0]:m.g[1]])
}
func (m *match) groupStr(i int) (int, string, bool) {
	if i < 0 || 2*i >= len(m.g) || m.g[2*i] < 0 {
		return 0, "", false
	}
	return m.g[2*i], string(m.sub.rs[m.g[2*i]:m.g[2*i+1]]), true
}

var empty = [1]byte{}

// each calls emit for every match of r in s, moving on one rune after an empty match.
// It stops with errLimit when a search hits a limit.
func (w *worker) each(r *rx, s *subj, emit func(m *match) bool) error {
	t := s.text(r.ci)
	s.bo, s.ro = 0, 0
	p := (*C.char)(unsafe.Pointer(&empty[0]))
	if len(t) > 0 {
		p = (*C.char)(unsafe.Pointer(unsafe.StringData(t)))
	}
	n := len(t)
	start := 0
	g := make([]int, 2*r.ncap)
	for start <= n {
		rc := int(C.rx_match(r.code, w.w, p, C.size_t(n), C.size_t(start)))
		if rc == C.PCRE2_ERROR_NOMATCH {
			return nil
		}
		if rc == C.PCRE2_ERROR_MATCHLIMIT || rc == C.PCRE2_ERROR_DEPTHLIMIT || rc == C.PCRE2_ERROR_JIT_STACKLIMIT {
			return errLimit
		}
		if rc < 0 {
			die(fmt.Errorf("match error %d in pattern %q", rc, r.src))
		}
		ov := unsafe.Slice((*C.size_t)(unsafe.Pointer(C.rx_ovector(w.w))), 2*r.ncap)
		s0, e0 := int(ov[0]), int(ov[1])
		g[0] = s.rune(t, s0)
		g[1] = s.rune(t, e0)
		for i := 1; i < r.ncap; i++ {
			if ov[2*i] == ^C.size_t(0) {
				g[2*i], g[2*i+1] = -1, -1
				continue
			}
			g[2*i] = s.rune(t, int(ov[2*i]))
			g[2*i+1] = s.rune(t, int(ov[2*i+1]))
		}
		if !emit(&match{sub: s, g: g}) {
			return nil
		}
		if e0 == s0 {
			if e0 >= n {
				return nil
			}
			_, sz := utf8.DecodeRuneInString(t[e0:])
			e0 += sz
		}
		start = e0
	}
	return nil
}

// matchString reports whether r matches s; a search stopped by a limit counts as no match.
func (r *rx) matchString(s string) bool {
	w := getWorker()
	defer putWorker(w)
	found := false
	w.each(r, subjOf(s), func(*match) bool { found = true; return false })
	return found
}

// words returns every match of r in s.
func (r *rx) all(s string) []string {
	w := getWorker()
	defer putWorker(w)
	var out []string
	w.each(r, subjOf(s), func(m *match) bool { out = append(out, m.str()); return true })
	return out
}
