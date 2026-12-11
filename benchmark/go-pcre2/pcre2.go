package main

/*
#cgo pkg-config: libpcre2-8
#define PCRE2_CODE_UNIT_WIDTH 8
#include <pcre2.h>
#include <stdlib.h>

typedef struct {
	pcre2_match_data *md;
	pcre2_match_context *mc;
	pcre2_jit_stack *st;
} worker_t;

static worker_t *worker_new(void) {
	worker_t *w = malloc(sizeof(worker_t));
	w->md = pcre2_match_data_create(128, NULL);
	w->mc = pcre2_match_context_create(NULL);
	w->st = pcre2_jit_stack_create(32 * 1024, 16 << 20, NULL);
	pcre2_jit_stack_assign(w->mc, NULL, w->st);
	return w;
}

// Compiles with JIT. Returns NULL and sets *err on failure (a JIT failure has a positive code).
static pcre2_code *rx_compile(const char *p, size_t n, uint32_t opts, int *err, size_t *off, int *ncap) {
	pcre2_code *c = pcre2_compile((PCRE2_SPTR)p, n, opts, err, off, NULL);
	if (!c) return NULL;
	int r = pcre2_jit_compile(c, PCRE2_JIT_COMPLETE);
	if (r != 0) { *err = r; pcre2_code_free(c); return NULL; }
	uint32_t k = 0;
	pcre2_pattern_info(c, PCRE2_INFO_CAPTURECOUNT, &k);
	*ncap = (int)k + 1;
	return c;
}

static int rx_group(pcre2_code *c, const char *name) {
	return pcre2_substring_number_from_name(c, (PCRE2_SPTR)name);
}

// Writes the ovector pairs (ncap of them) of up to cap matches. Returns the number of matches, or
// -1 on a matching error (code in *err). *next is where to go on, or (size_t)-1 when done.
static int rx_find(pcre2_code *c, worker_t *w, const char *s, size_t n, size_t start,
                   size_t *out, int cap, int ncap, size_t *next, int *err) {
	int count = 0;
	*err = 0;
	while (count < cap) {
		if (start > n) break;
		int rc = pcre2_jit_match(c, (PCRE2_SPTR)s, n, start, 0, w->md, w->mc);
		if (rc == PCRE2_ERROR_NOMATCH) { *next = (size_t)-1; return count; }
		if (rc < 0) { *err = rc; return -1; }
		PCRE2_SIZE *ov = pcre2_get_ovector_pointer(w->md);
		for (int i = 0; i < 2 * ncap; i++) out[count * 2 * ncap + i] = ov[i];
		count++;
		size_t e = ov[1];
		if (e == ov[0]) {
			if (e >= n) { *next = (size_t)-1; return count; }
			e++;
			while (e < n && (((unsigned char)s[e]) & 0xC0) == 0x80) e++;
		}
		start = e;
	}
	*next = (start > n) ? (size_t)-1 : start;
	return count;
}
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"
)

const (
	optUTF       = C.PCRE2_UTF
	optUCP       = C.PCRE2_UCP
	optMultiline = C.PCRE2_MULTILINE
)

type cSize = C.size_t

const unset = ^uint64(0)

type re struct {
	code *C.pcre2_code
	ncap int
	src  string
}

func die(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

// compile builds a UTF and UCP pattern with JIT.
func compile(p string, multi bool) *re {
	opts := C.uint32_t(optUTF | optUCP)
	if multi {
		opts |= optMultiline
	}
	var cerr C.int
	var off C.size_t
	var ncap C.int
	cp := C.CString(p)
	defer C.free(unsafe.Pointer(cp))
	code := C.rx_compile(cp, C.size_t(len(p)), opts, &cerr, &off, &ncap)
	if code == nil {
		var buf [256]C.PCRE2_UCHAR8
		C.pcre2_get_error_message(cerr, &buf[0], 256)
		die(fmt.Errorf("pattern %q: %s at %d", p, C.GoString((*C.char)(unsafe.Pointer(&buf[0]))), int(off)))
	}
	if int(ncap) > 120 {
		die(fmt.Errorf("pattern %q has too many groups", p))
	}
	return &re{code: code, ncap: int(ncap), src: p}
}

func (r *re) group(name string) int {
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	return int(C.rx_group(r.code, cn))
}

// worker holds the match data and JIT stack of one goroutine.
type worker struct {
	w   *C.worker_t
	buf []C.size_t
}

func newWorker() *worker {
	return &worker{w: C.worker_new(), buf: make([]C.size_t, 64*2*128)}
}

var empty = [1]byte{}

// find calls emit with the offsets (start, end pairs for every group, unset for a group that did
// not take part) of every match of r in s.
func (w *worker) find(r *re, s string, emit func(ov []C.size_t)) {
	var p *C.char
	if len(s) == 0 {
		p = (*C.char)(unsafe.Pointer(&empty[0]))
	} else {
		p = (*C.char)(unsafe.Pointer(unsafe.StringData(s)))
	}
	per := 2 * r.ncap
	cap := len(w.buf) / per
	start := C.size_t(0)
	for {
		var next C.size_t
		var cerr C.int
		n := int(C.rx_find(r.code, w.w, p, C.size_t(len(s)), start, &w.buf[0], C.int(cap), C.int(r.ncap), &next, &cerr))
		if n < 0 {
			die(fmt.Errorf("match error %d in pattern %q", int(cerr), r.src))
		}
		for i := 0; i < n; i++ {
			emit(w.buf[i*per : (i+1)*per])
		}
		if next == ^C.size_t(0) {
			return
		}
		start = next
	}
}

func (w *worker) matches(r *re, s string) bool {
	found := false
	var p *C.char
	if len(s) == 0 {
		p = (*C.char)(unsafe.Pointer(&empty[0]))
	} else {
		p = (*C.char)(unsafe.Pointer(unsafe.StringData(s)))
	}
	var next C.size_t
	var cerr C.int
	n := int(C.rx_find(r.code, w.w, p, C.size_t(len(s)), 0, &w.buf[0], 1, C.int(r.ncap), &next, &cerr))
	if n < 0 {
		die(fmt.Errorf("match error %d in pattern %q", int(cerr), r.src))
	}
	found = n > 0
	return found
}
