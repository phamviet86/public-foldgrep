package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// call runs foldgrep in dir with the given standard input ("" means none).
func call(t *testing.T, dir, stdin string, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	t.Chdir(dir)
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	if stdin != "" {
		name := filepath.Join(t.TempDir(), "stdin")
		if err := os.WriteFile(name, []byte(stdin), 0o644); err != nil {
			t.Fatal(err)
		}
		if in, err = os.Open(name); err != nil {
			t.Fatal(err)
		}
	}
	defer in.Close()
	var o, e bytes.Buffer
	status = run(args, in, &o, &e)
	return o.String(), e.String(), status
}

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const (
	nfc = "caf\u00e9"
	nfd = "cafe\u0301"
)

func TestOutput(t *testing.T) {
	root := tree(t, map[string]string{
		"a.txt":     "one\n" + nfc + "\nthree\nfour\n" + nfd + " " + nfc + "\nsix\nseven\neight\nnine\ncafe\n",
		"b.txt":     "\ufeff" + nfd + "\r\nend without newline " + nfc,
		"c.txt":     "nothing\n",
		"bin":       nfc + "\x00",
		"latin1":    "caf\xe9\n" + nfc + " \xff\n",
		"utf16.txt": "\xff\xfec\x00",
		".hidden":   nfc + "\n",
	})
	a := "a.txt:" + nfc + "\na.txt:" + nfd + " " + nfc + "\n"
	b := "b.txt:" + nfd + "\r\nb.txt:end without newline " + nfc + "\n"
	for _, tt := range []struct {
		name, args, stdin, want string
		status                  int
	}{
		{"two files", nfc + " a.txt b.txt", "", a + b, 0},
		{"other form of the pattern", nfd + " a.txt b.txt", "", a + b, 0},
		{"one file has no name", nfc + " b.txt", "", nfd + "\r\nend without newline " + nfc + "\n", 0},
		{"with name", "-H " + nfc + " b.txt", "", b, 0},
		{"line numbers", "-n " + nfc + " a.txt", "", "2:" + nfc + "\n5:" + nfd + " " + nfc + "\n", 0},
		{"joined flags", "-inwC1 CAFE a.txt", "", "9-nine\n10:cafe\n", 0},
		{"flags after the pattern", nfc + " a.txt -c", "", "2\n", 0},
		{"context", "-n -C1 " + nfc + " a.txt", "", "1-one\n2:" + nfc + "\n3-three\n4-four\n5:" + nfd + " " + nfc + "\n6-six\n", 0},
		{"context with a gap", "-n -A1 --no-accent cafe a.txt", "", "2:" + nfc + "\n3-three\n--\n5:" + nfd + " " + nfc + "\n6-six\n--\n10:cafe\n", 0},
		{"context after", "-A 1 four a.txt", "", "four\n" + nfd + " " + nfc + "\n", 0},
		{"context before", "-B 9 three a.txt", "", "one\n" + nfc + "\nthree\n", 0},
		{"context between files", "-B1 " + nfc + " b.txt latin1", "", "b.txt:" + nfd + "\r\nb.txt:end without newline " + nfc + "\n--\nlatin1-caf\xe9\nlatin1:" + nfc + " \xff\n", 0},
		{"count", "-c " + nfc + " a.txt b.txt c.txt", "", "a.txt:2\nb.txt:2\n", 0},
		{"count of zero", "-c " + nfc + " c.txt", "", "0\n", 1},
		{"count of zero with a name", "-c -H " + nfc + " c.txt", "", "c.txt:0\n", 1},
		{"no zeros for several files", "-c --no-filename " + nfc + " c.txt a.txt c.txt", "", "2\n", 0},
		{"count of zero, standard input", "-c x", "y\n", "0\n", 1},
		{"files", "-l " + nfc + " a.txt b.txt c.txt", "", "a.txt\nb.txt\n", 0},
		{"exact", "--exact " + nfd + " a.txt", "", nfd + " " + nfc + "\n", 0},
		{"none", nfc + " c.txt", "", "", 1},
		{"quiet", "-q " + nfc + " a.txt", "", "", 0},
		{"standard input", nfc, "x\n" + nfd + "\n", nfd + "\n", 0},
		{"standard input by name", "-l " + nfc + " -", nfd + "\n", "(standard input)\n", 0},
		{"rank", "--rank --no-accent -n " + nfd + " a.txt", "", "5:" + nfd + " " + nfc + "\n2:" + nfc + "\n10:cafe\n", 0},
		{"rank files", "--rank -l " + nfd + " a.txt latin1 b.txt", "", "a.txt\nb.txt\nlatin1\n", 0},
		{"dash pattern", "-- -x", "a -x\n", "a -x\n", 0},
		{"color", "--color=always " + nfc + " a.txt -H", "", "\x1b[35ma.txt\x1b[0m:\x1b[1;31m" + nfc + "\x1b[0m\n\x1b[35ma.txt\x1b[0m:\x1b[1;31m" + nfd + "\x1b[0m \x1b[1;31m" + nfc + "\x1b[0m\n", 0},
		{"binary on request", "-a -c " + nfc + " bin", "", "1\n", 0},
		{"crlf at line end", "-w end b.txt", "", "end without newline " + nfc + "\n", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, errs, status := call(t, root, tt.stdin, strings.Fields(tt.args)...)
			if out != tt.want || status != tt.status || errs != "" {
				t.Errorf("status %d, stderr %q\ngot  %q\nwant %q (status %d)", status, errs, out, tt.want, tt.status)
			}
		})
	}
}

func TestSkippedFilesAndErrors(t *testing.T) {
	root := tree(t, map[string]string{"bin": nfc + "\x00", "ok.txt": nfc + "\n", "d/utf16.txt": "\xff\xfec\x00"})
	for _, tt := range []struct {
		name, args, out, err string
		status               int
	}{
		{"binary file named by the user", nfc + " bin", "", "binary file", 2},
		{"binary file met while walking is skipped, UTF-16 is reported", nfc, "ok.txt:" + nfc + "\n", "UTF-16", 2},
		{"missing file", nfc + " nope ok.txt", "ok.txt:" + nfc + "\n", "nope", 2},
		{"quiet match wins over errors after it", "-q " + nfc + " ok.txt nope", "", "", 0},
		{"quiet match wins over errors before it", "-q " + nfc + " nope ok.txt", "", "nope", 0},
		{"malformed glob", "-g [a x .", "", "invalid glob", 2},
		{"UTF-16 on request", "-a -c c d/utf16.txt", "1\n", "", 0},
		{"no zeros for a folder", "-c --no-filename nowhere d", "", "UTF-16", 2},
		{"no pattern", "", "", "no pattern", 2},
		{"unknown flag", "--nope x", "", "unknown flag --nope", 2},
		{"unknown short flag", "-inZ x", "", "unknown flag -Z", 2},
		{"two levels", "--exact --compat x", "", "cannot be combined", 2},
		{"bad number", "-A x y", "", "needs a number", 2},
		{"missing value", "x -g", "", "needs a value", 2},
		{"value not wanted", "--rank=1 x", "", "takes no value", 2},
		{"exact with language", "--exact --lang vi x", "", "exact", 2},
		{"unknown language", "--lang xx x", "", "ar, he, vi", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, errs, status := call(t, root, "", strings.Fields(tt.args)...)
			if out != tt.out || status != tt.status || !strings.Contains(errs, tt.err) || tt.err == "" && errs != "" {
				t.Errorf("status %d, want %d\nstdout %q, want %q\nstderr %q, want %q", status, tt.status, out, tt.out, errs, tt.err)
			}
		})
	}
	if out, _, status := call(t, root, "", "--help"); status != 0 || !strings.Contains(out, "vi  Vietnamese") {
		t.Errorf("--help: status %d, %q", status, out)
	}
}

func TestJSON(t *testing.T) {
	files := map[string]string{
		"a.txt":  "\ufeffx\r\n  " + nfd + " and " + nfc + "\r\nlast",
		"b.txt":  "\xff " + nfc + "\n",
		"<&>.md": nfc,
	}
	root := tree(t, files)
	out, errs, status := call(t, root, "", "--json", "-A1", nfc)
	if status != 0 || errs != "" {
		t.Fatalf("status %d, %s", status, errs)
	}
	lines, matches := 0, 0
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		var r jsonRecord
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("%v in %s", err, l)
		}
		lines++
		body := files[r.Path]
		if got := strings.Count(body[:*r.Offset], "\n") + 1; got != r.Line {
			t.Errorf("line %d, want %d: %s", r.Line, got, l)
		}
		if utf8.ValidString(*r.Text) && r.TextBase64 == nil && !strings.HasPrefix(body[*r.Offset:], *r.Text) {
			t.Errorf("offset does not point at the text: %s", l)
		}
		if r.TextBase64 != nil && !strings.HasPrefix(body[*r.Offset:], string(r.TextBase64)) {
			t.Errorf("offset does not point at the bytes: %s", l)
		}
		for _, m := range r.Matches {
			matches++
			if body[m.Start:m.End] != m.Text || m.Start != *r.Offset+m.Column-1 {
				t.Errorf("match offsets are wrong: %s", l)
			}
			if want := map[string]string{nfc: "exact", nfd: "equivalent"}[m.Text]; m.Level != want {
				t.Errorf("level %s, want %s", m.Level, want)
			}
		}
	}
	if lines != 4 || matches != 4 {
		t.Errorf("%d lines, %d matches in\n%s", lines, matches, out)
	}
	if !strings.Contains(out, `"path":"<&>.md"`) || !strings.Contains(out, `"text_base64":"/yBjYWbDqQ=="`) {
		t.Errorf("unexpected encoding:\n%s", out)
	}
	out, _, _ = call(t, root, "", "--json", "-c", nfc, "a.txt")
	if out != `{"type":"count","path":"a.txt","count":1}`+"\n" {
		t.Errorf("count: %s", out)
	}
	out, _, _ = call(t, root, "", "--json", "-l", nfc, "a.txt")
	if out != `{"type":"file","path":"a.txt"}`+"\n" {
		t.Errorf("files: %s", out)
	}
}

// TestFilesUntouched makes sure a search leaves files as they were.
func TestFilesUntouched(t *testing.T) {
	root := tree(t, map[string]string{"a.txt": nfd + "\n"})
	name := filepath.Join(root, "a.txt")
	if err := os.Chmod(name, 0o444); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(name)
	call(t, root, "", "--no-accent", "-i", "cafe")
	after, _ := os.Stat(name)
	b, _ := os.ReadFile(name)
	if string(b) != nfd+"\n" || !before.ModTime().Equal(after.ModTime()) {
		t.Error("the file changed")
	}
}

// TestAgainstOtherTools compares searches for ASCII text on this repository
// with grep and, when it is installed, ripgrep.
func TestAgainstOtherTools(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string {
		l := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		sort.Strings(l)
		return strings.Join(l, "\n")
	}
	tools := map[string][]string{
		"grep": {"-rnFI", "--exclude-dir=.*", "--exclude=.*"},
		"rg":   {"-nF", "--no-heading", "--no-ignore", "--no-messages"},
	}
	for tool, base := range tools {
		bin, err := exec.LookPath(tool)
		if err != nil {
			t.Logf("%s not found", tool)
			continue
		}
		t.Run(tool, func(t *testing.T) {
			for _, extra := range [][]string{nil, {"-w"}, {"-i"}, {"-i", "-w"}, {"-c"}, {"-l"}, {"-C2"}} {
				for _, p := range []string{"func", "return", "err", "Unicode", "the", "a", "//", "{", ":=", "zq" + "zq"} {
					args := append(append(append([]string{}, base...), extra...), "-e", p, "foldmatch", "walk", "cmd")
					cmd := exec.Command(bin, args...)
					cmd.Dir = root
					cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
					want, _ := cmd.Output()
					if len(extra) == 1 && extra[0] == "-c" && tool == "grep" {
						var keep []string // grep also prints files with a count of 0
						for _, l := range strings.Split(string(want), "\n") {
							if !strings.HasSuffix(l, ":0") {
								keep = append(keep, l)
							}
						}
						want = []byte(strings.Join(keep, "\n"))
					}
					mine := append(append([]string{"-n", "--no-ignore", "--equivalent"}, extra...), "--", p, "foldmatch", "walk", "cmd")
					got, errs, status := call(t, root, "", mine...)
					if norm(got) != norm(string(want)) || errs != "" {
						t.Errorf("%v %q differs: %d and %d bytes, stderr %q", extra, p, len(got), len(want), errs)
					}
					if status != cmd.ProcessState.ExitCode() {
						t.Errorf("%v %q: status %d, %s gives %d", extra, p, status, tool, cmd.ProcessState.ExitCode())
					}
				}
			}
		})
	}
}

func TestCarriageReturn(t *testing.T) {
	out, _, status := call(t, t.TempDir(), "x\r\ny\r\n", "--json", "\r")
	want := `{"type":"match","path":"(standard input)","line":1,"offset":0,"text":"x\r","matches":[{"start":1,"end":2,"column":2,"column_char":2,"text":"\r","level":"exact"}]}`
	if first, _, _ := strings.Cut(out, "\n"); first != want || status != 0 {
		t.Errorf("status %d\ngot  %s\nwant %s", status, first, want)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestWriteErrors(t *testing.T) {
	root := tree(t, map[string]string{"a.txt": strings.Repeat(nfc+"\n", 50000), "b.txt": nfc})
	t.Chdir(root)
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	for _, args := range [][]string{{nfc}, {nfc, "b.txt"}, {"--rank", nfc}, {"--help"}, {"--version"}} {
		var e bytes.Buffer
		if status := run(args, in, brokenWriter{}, &e); status != 2 || !strings.Contains(e.String(), "no space left") {
			t.Errorf("%q: status %d, stderr %q", args, status, e.String())
		}
	}
}

func TestUnusableIgnoreFile(t *testing.T) {
	root := tree(t, map[string]string{"a.txt": nfc + "\n"})
	if err := os.Symlink("rules", filepath.Join(root, ".gitignore")); err != nil {
		t.Skip(err)
	}
	out, errs, status := call(t, root, "", nfc)
	if out != "a.txt:"+nfc+"\n" || status != 0 || !strings.Contains(errs, "warning: ignore rules not used") {
		t.Errorf("status %d, stdout %q, stderr %q", status, out, errs)
	}
}

// TestLongLine guards against work that grows with the square of the number of
// matches on a line. It compares two sizes, so that a busy machine does not
// matter: 8 times the text must not take anything like 64 times as long.
func TestLongLine(t *testing.T) {
	for _, args := range [][]string{{"--exact", "--json", "ab"}, {"--json", "ab"}, {"--json", "--no-accent", "ab"}, {"-w", "ab"}, {"--color=always", "-i", "ab"}} {
		var took [2]time.Duration
		for i, n := range []int{20000, 160000} {
			text := strings.Repeat("ab ", n)
			start := time.Now()
			out, _, status := call(t, t.TempDir(), text, args...)
			took[i] = time.Since(start)
			if status != 0 || len(out) < len(text) {
				t.Errorf("%q: status %d, %d bytes", args, status, len(out))
			}
		}
		if took[1] > 2*time.Second && took[1] > 30*took[0] {
			t.Errorf("%q: %v for 20,000 matches, %v for 160,000", args, took[0], took[1])
		}
	}
}
