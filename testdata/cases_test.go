// Package paths runs the cases that depend on the Gapps vocabulary with a published checker
// binary and compares the data model that docs/paths/language-model.md and terminal.md describe.
// The fields of a finding are file, line, column, severity, rule, match, message and suggestion.
// The other compared outputs are the exit code and, for --fix, the fixed text. Bytes such as key
// order, spacing and the text of stderr are not compared, because the findings are feedback on
// prose and engines and platforms need not print identically. The cases of the engine itself, such
// as a missing rules folder or a rule that is too slow, are tested in regexp-checker.
//
// Usage, from this folder: BINARY=../gapps-brand/bin/check-<os>-<cpu> go test -count=1 ./...
// BINARY is a path relative to the repository root or absolute. With UPDATE_EXPECTED=1 the test
// rewrites the folder expected instead of comparing with it.
package paths

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const draft = "testdata/cases/draft.md"

// result is the output of one run of the binary.
type result struct {
	stdout, stderr []byte
	exit           string // "exit N", the format of the files in expected
}

type finding struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Column     int    `json:"column"`
	Severity   string `json:"severity"`
	Rule       string `json:"rule"`
	Match      string `json:"match"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

// withSuggestion and withoutSuggestion read a finding as a text line, which is
// FILE:LINE:COLUMN, two spaces, SEVERITY, two spaces, "MATCH": MESSAGE with the match quoted as
// Go's strconv.Quote does and, when there is a suggestion, two spaces, an arrow and the
// suggestion. The rule is not on the line and the quoted match is kept as it is printed.
var (
	withSuggestion    = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)  ([a-z]+)  "(.*)": (.*)  → (.*)$`)
	withoutSuggestion = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)  ([a-z]+)  "(.*)": (.*)$`)
)

func stripCR(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r"), nil) }

// row prints the data-model fields of a finding as one tab separated line, in a fixed order.
func row(f ...string) string {
	return strings.ReplaceAll(strings.Join(f, "\t"), "\r", "") + "\n"
}

// jsonFields reads a JSON array of findings and prints one line for each.
func jsonFields(t *testing.T, name string, out []byte) string {
	t.Helper()
	var fs []finding
	if err := json.Unmarshal(out, &fs); err != nil {
		t.Errorf("%s: stdout is not a JSON array of findings: %v", name, err)
		return ""
	}
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(row(f.File, strconv.Itoa(f.Line), strconv.Itoa(f.Column), f.Severity,
			f.Rule, f.Match, f.Message, f.Suggestion))
	}
	return b.String()
}

// textFields reads findings as text lines and prints the same fields. The rule is "-".
func textFields(out []byte) string {
	var b strings.Builder
	for _, line := range strings.Split(string(stripCR(out)), "\n") {
		if m := withSuggestion.FindStringSubmatch(line); m != nil {
			b.WriteString(row(m[1], m[2], m[3], m[4], "-", m[5], m[6], m[7]))
		} else if m := withoutSuggestion.FindStringSubmatch(line); m != nil {
			b.WriteString(row(m[1], m[2], m[3], m[4], "-", m[5], m[6], ""))
		}
	}
	return b.String()
}

// run starts the binary in dir with the given stdin file and extra environment, and records
// its output and exit code. A binary that cannot start fails the test.
func run(t *testing.T, bin, dir, stdin string, env []string, args ...string) result {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if stdin != "" {
		f, err := os.Open(stdin)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		cmd.Stdin = f
	}
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("cannot run %s %v: %v", bin, args, err)
		}
		code = ee.ExitCode()
	}
	return result{stdout.Bytes(), stderr.Bytes(), fmt.Sprintf("exit %d\n", code)}
}

func TestCases(t *testing.T) {
	binary := os.Getenv("BINARY")
	if binary == "" {
		t.Fatal("set BINARY to the checker binary, relative to the repository root or absolute")
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(wd) // the tests run in testdata, the cases run from the repository root
	if !filepath.IsAbs(binary) {
		binary = filepath.Join(wd, binary) // BINARY is given from testdata, as in go test
	}
	binary = filepath.Clean(binary)
	if _, err := os.Stat(binary); err != nil {
		// Also accept a path relative to the repository root, as the brief of the test says.
		alt := filepath.Join(root, os.Getenv("BINARY"))
		if _, err2 := os.Stat(alt); err2 != nil {
			t.Fatalf("BINARY %q not found: %v", os.Getenv("BINARY"), err)
		}
		binary = alt
	}
	draftPath := filepath.Join(root, filepath.FromSlash(draft))

	data := map[string]string{} // file name in expected -> content

	// Language model: findings as JSON.
	llm := run(t, binary, root, "", nil, "--json", draft)
	llmFindings := jsonFields(t, "llm-json", llm.stdout)
	data["llm-json.exit"], data["llm-json.findings"] = llm.exit, llmFindings

	// The PCRE2 interpreter, which also runs when the system refuses JIT memory, gives the same
	// findings as the JIT. Windows ignores NO_JIT.
	nojit := run(t, binary, root, "", []string{"NO_JIT=1"}, "--json", draft)
	nojitFindings := jsonFields(t, "nojit-json", nojit.stdout)

	// Language model: --fix on a file rewrites it and prints the findings of the fixed text.
	work := t.TempDir()
	src, err := os.ReadFile(draftPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "draft.md"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	fixFile := run(t, binary, work, "", nil, "--fix", "--json", "draft.md")
	fixed, err := os.ReadFile(filepath.Join(work, "draft.md"))
	if err != nil {
		t.Fatal(err)
	}
	data["llm-fix-file.exit"] = fixFile.exit
	data["llm-fix-file.fixed"] = string(stripCR(fixed))
	data["llm-fix-file.findings"] = jsonFields(t, "llm-fix-file", fixFile.stdout)

	// Language model: --fix on stdin prints the fixed text and the findings on stderr.
	fixStdin := run(t, binary, root, draftPath, nil, "--fix")
	data["llm-fix-stdin.exit"] = fixStdin.exit
	data["llm-fix-stdin.fixed"] = string(stripCR(fixStdin.stdout))
	data["llm-fix-stdin.findings"] = textFields(fixStdin.stderr)

	// Person in a terminal: findings as text lines.
	term := run(t, binary, root, "", nil, draft)
	data["terminal.exit"], data["terminal.findings"] = term.exit, textFields(term.stdout)
	termStdin := run(t, binary, root, draftPath, nil)
	data["terminal-stdin.exit"], data["terminal-stdin.findings"] = termStdin.exit, textFields(termStdin.stdout)

	// The interpreter and the JIT agree on the exit code and the findings.
	if llm.exit != nojit.exit {
		t.Errorf("NO_JIT=1 gives %q, the JIT gives %q", strings.TrimSpace(nojit.exit), strings.TrimSpace(llm.exit))
	}
	if llmFindings != nojitFindings {
		t.Errorf("NO_JIT=1 findings differ from the JIT findings\nJIT:\n%s\nNO_JIT=1:\n%s", llmFindings, nojitFindings)
	}
	// A case with no parsed finding means the parsing or the binary failed, not that the text is clean.
	for _, n := range []string{"llm-json", "terminal", "terminal-stdin"} {
		if data[n+".findings"] == "" {
			t.Errorf("no findings parsed in %s", n)
		}
	}

	expected := "expected"
	if os.Getenv("UPDATE_EXPECTED") == "1" {
		if err := os.RemoveAll(expected); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(expected, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, content := range data {
			if err := os.WriteFile(filepath.Join(expected, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Log("updated testdata/expected")
		return
	}

	// Compare with testdata/expected, and fail when a file there has no case or a case has no file.
	entries, err := os.ReadDir(expected)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, ok := data[e.Name()]; !ok {
			t.Errorf("expected/%s has no case", e.Name())
		}
	}
	for name, got := range data {
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join(expected, name))
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != got {
				t.Errorf("differs from testdata/expected/%s\n--- expected\n%s--- got\n%s", name, want, got)
			}
		})
	}
}
