package walk

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func list(t *testing.T, root string, opt Options) []string {
	t.Helper()
	var out []string
	Walk(root, opt, func(p string) {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(rel))
	}, func(err error) { t.Error(err) })
	return out
}

func check(t *testing.T, got []string, want string) {
	t.Helper()
	if g := strings.Join(got, " "); g != want {
		t.Errorf("got  %s\nwant %s", g, want)
	}
}

func TestHiddenAndIgnored(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"b.txt": "", "a.txt": "", ".env": "", ".config/x": "", ".git/HEAD": "",
		"build/out.txt": "", "sub/c.log": "", "sub/keep.log": "", "sub/d.txt": "",
		".gitignore": "/build/\n*.log\n", "sub/.gitignore": "!keep.log\n",
	})
	check(t, list(t, root, Options{}), "a.txt b.txt sub/d.txt sub/keep.log")
	check(t, list(t, root, Options{NoIgnore: true}), "a.txt b.txt build/out.txt sub/c.log sub/d.txt sub/keep.log")
	check(t, list(t, root, Options{Hidden: true}), ".config/x .env .gitignore a.txt b.txt sub/.gitignore sub/d.txt sub/keep.log")
	// Rules above the searched directory apply inside a work tree.
	check(t, list(t, filepath.Join(root, "sub"), Options{}), "d.txt keep.log")
}

func TestGlobs(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"a.md": "", "a.txt": "", "docs/b.md": "", "docs/c.txt": "", "docs/old/d.md": "",
		"cafe\u0301.md": "", "caf\u00e9.txt": "",
	})
	for _, tt := range []struct {
		globs []string
		want  string
	}{
		{[]string{"*.md"}, "a.md cafe\u0301.md docs/b.md docs/old/d.md"},
		{[]string{"!*.md"}, "a.txt caf\u00e9.txt docs/c.txt"},
		{[]string{"docs/"}, "docs/b.md docs/c.txt docs/old/d.md"},
		{[]string{"docs/**/*.md"}, "docs/b.md docs/old/d.md"},
		{[]string{"*.md", "!old/"}, "a.md cafe\u0301.md docs/b.md"},
		{[]string{"caf\u00e9.*"}, "cafe\u0301.md caf\u00e9.txt"},
		{[]string{"cafe\u0301.*"}, "cafe\u0301.md caf\u00e9.txt"},
		{[]string{"caf?.md"}, "cafe\u0301.md"},
	} {
		t.Run(strings.Join(tt.globs, " "), func(t *testing.T) {
			check(t, list(t, root, Options{Globs: tt.globs}), tt.want)
		})
	}

	// Equal names stay equal with more than 30 marks.
	root = t.TempDir()
	grave := strings.Repeat("\u0300", 40)
	name := "a" + grave + "\u0323"
	write(t, root, map[string]string{name: "", "b": ""})
	check(t, list(t, root, Options{Globs: []string{"a\u0323" + grave}}), name)
}

func TestSymlinksAndErrors(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"a/x": ""})
	if err := os.Symlink(root, filepath.Join(root, "a", "loop")); err != nil {
		t.Skip(err)
	}
	check(t, list(t, root, Options{}), "a/x")
	failed := 0
	Walk(filepath.Join(root, "missing"), Options{}, func(string) {}, func(error) { failed++ })
	if failed != 1 {
		t.Errorf("%d errors for a missing directory", failed)
	}
}

// TestAgainstGit compares with Git itself, on fixed and on random rules.
func TestAgainstGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not found")
	}
	files := map[string]string{}
	for _, d := range []string{"", "a/", "b/", "a/b/", "a/b/c/", "build/", "x y/"} {
		for _, f := range []string{"a", "b", "foo.txt", "foo.log", "bar.log", "a1", "[x]", "#h", "!n", "sp ", "caf\u00e9", "\u00e9.txt", "\u65e5", "-", "]", "a^b", "b\\c", "A", "{x}", "afoo.txt", "abfoo.txt"} {
			if d+f == "a" || d+f == "b" || d+f == "a/b" {
				continue
			}
			files[d+f] = ""
		}
	}
	// Older versions of Git treat "**" behind a literal start as if it began a
	// path element. Leave such rules out there.
	restarts := false
	starsInside := regexp.MustCompile(`(?m)[^/*!\n]\*\*`)
	compare := func(name string, ignore map[string]string, ignoreCase bool) {
		if restarts {
			for _, rules := range ignore {
				if starsInside.MatchString(rules) {
					return
				}
			}
		}
		root := t.TempDir()
		write(t, root, files)
		write(t, root, ignore)
		run := func(args ...string) string {
			cmd := exec.Command(git, args...)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
			return string(out)
		}
		run("init", "-q")
		run("config", "core.ignorecase", fmt.Sprint(ignoreCase))
		if err := os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte("a1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var want []string
		if out := run("ls-files", "-z", "--others", "--exclude-standard"); out != "" {
			want = strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
		}
		got := list(t, root, Options{Hidden: true})
		sort.Strings(want)
		sort.Strings(got)
		if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
			t.Errorf("%s, ignorecase %v: rules %q\ngot  %q\nwant %q", name, ignoreCase, ignore, got, want)
		}
	}
	{
		root := t.TempDir()
		write(t, root, map[string]string{"afoo.txt": "", "rules": "a**/foo.txt\n"})
		cmd := exec.Command(git, "ls-files", "--others", "--ignored", "--exclude-from=rules")
		cmd.Dir = root
		if out, err := exec.Command(git, "init", "-q", root).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		restarts = len(out) > 0
	}
	for i, rules := range []string{
		"*.log\n!bar.log\n", "/foo.txt\n", "a/\n", "a/b\n", "/a/*\n!/a/b\n", "**/c\n", "a/**\n", "a/**/foo.log\n",
		"\\#h\n\\!n\n", "sp\\ \n", "sp   \n", "[ab]\n", "[!a]\n", "\\[x\\]\n", "a?\n", "# comment\n\n*.txt\r\n",
		"build\n!build/foo.txt\n", "build/*\n!build/foo.txt\n", "caf\u00e9\n", "x y/\n", "[\n", "f*o.*\n", "*\n!*/\n!foo.txt\n", "/*\n!/a\n", "a//b\n", "!\n", "/\n",
		"?.txt\n", "??.txt\n", "[\u00e9].txt\n", "[\u00e9][\u00e9].txt\n", "???\n", "*\u00e9*\n", "caf[^a]*\n", "[!a][!a].txt\n", "\\\u00e9.txt\n",
		"[[:alpha:]]\n", "[[:alnum:]_]*\n", "[[:nope:]]\n", "[[:punct:]]\n", "[[:upper:]]\n", "[z-a]\n", "[a-]\n", "[]-a]\n", "[^]]\n", "[!-~]\n", "[a\n",
		"b\\\\c\n", "foo\\\n", "[\\]]\n", "[b-\\c]\n", "a[/]b\n", "a[!x]b\n", "a***b\n", "***\n", "a/***\n", "[[:alpha:]\n", "[[:]\n", "{x}\n", "a^b\n", "b[\\\\]c\n",
		"[a-c]\n", "[]x]\n", "**\n", "**foo.txt\n", "a**/b\n",
		"*.txt\n!FOO.txt\n", "\u00c9.txt\n", "[A-B]\n", "[A]\n", "[^A]\n", "\\A\n", "BUILD/\n", "Build/F*\n", "[[:lower:]]\n", "[^A-Z]\n", "[\\A-Z]1\n",
		"*.txt\n!a**/foo.txt\n", "*\n!*/\n!a**/foo.txt\n", "*\n!*/\n!/a**\n", "*\n!*/\n!a**foo.txt\n", "*\n!*/\n!**a/foo.txt\n", "*\n!*/\n!a/b**/foo.txt\n",
		"*\n!*/\n!a**\\/foo.txt\n", "*\n!*/\n!**\\/foo.txt\n", "a\\\\ \n", "foo.txt\\ \n",
	} {
		compare(fmt.Sprint("fixed ", i), map[string]string{".gitignore": rules}, false)
		compare(fmt.Sprint("fixed ", i), map[string]string{".gitignore": rules}, true)
	}
	rnd := rand.New(rand.NewSource(1))
	parts := []string{"a", "b", "c", "*", "**", "foo.*", "*.log", "?", "build", "[ab]", "foo.txt", "??", "[!a]*", "caf??", "[\u00c0-\u00ff]*", "***", "a**", "b**", "**b", "A", "[A-B]", "FOO.*", "Build", "[[:upper:]]*", "x**y"}
	line := func() string {
		s := ""
		if rnd.Intn(3) == 0 {
			s = "!"
		}
		if rnd.Intn(4) == 0 {
			s += "/"
		}
		n := 1 + rnd.Intn(3)
		for i := range n {
			if i > 0 {
				s += "/"
			}
			s += parts[rnd.Intn(len(parts))]
		}
		if rnd.Intn(4) == 0 {
			s += "/"
		}
		return s + "\n"
	}
	// Most rules come behind "ignore every file", so that negations show.
	for i := range 240 {
		ignore := map[string]string{".gitignore": line() + line() + line()}
		if i%4 > 0 {
			ignore[".gitignore"] = []string{"*\n!*/\n", "*.txt\n*.log\n", "[!b]*\n!*/\n"}[i%4-1] + "!" + strings.TrimPrefix(line(), "!") + line()
		}
		if i%2 == 0 {
			ignore["a/.gitignore"] = line() + line()
		}
		compare(fmt.Sprint("random ", i), ignore, i%3 == 0)
	}
}

func TestUnusableIgnoreFiles(t *testing.T) {
	warnings := func(root string) (names, warned []string) {
		names = list(t, root, Options{Warn: func(err error) { warned = append(warned, err.Error()) }})
		return names, warned
	}
	t.Run("symbolic link", func(t *testing.T) {
		// Git does not follow it either.
		root := t.TempDir()
		write(t, root, map[string]string{"a.txt": "", "rules": "*.txt\n"})
		if err := os.Symlink("rules", filepath.Join(root, ".gitignore")); err != nil {
			t.Skip(err)
		}
		names, warned := warnings(root)
		check(t, names, "a.txt rules")
		if len(warned) != 1 || !strings.Contains(warned[0], "not a regular file") {
			t.Errorf("warnings: %q", warned)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, map[string]string{"a.txt": "", ".gitignore": "*.txt\n"})
		if err := os.Chmod(filepath.Join(root, ".gitignore"), 0); err != nil {
			t.Fatal(err)
		}
		if f, err := os.Open(filepath.Join(root, ".gitignore")); err == nil {
			f.Close()
			t.Skip("this user can read every file")
		}
		names, warned := warnings(root)
		check(t, names, "a.txt")
		if len(warned) != 1 {
			t.Errorf("warnings: %q", warned)
		}
	})
	t.Run("above the folder", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, map[string]string{"sub/a.txt": "", ".git/HEAD": "", "rules": "*.txt\n"})
		if err := os.Symlink("rules", filepath.Join(root, ".gitignore")); err != nil {
			t.Skip(err)
		}
		names, warned := warnings(filepath.Join(root, "sub"))
		check(t, names, "a.txt")
		if len(warned) != 1 {
			t.Errorf("warnings: %q", warned)
		}
	})
}

func TestLinkedWorkTree(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"main/.git/info/exclude": "*.log\n", "main/.git/worktrees/w/commondir": "../..\n",
		"w/.git": "gitdir: ../main/.git/worktrees/w\n", "w/a.log": "", "w/b.txt": "",
	})
	check(t, list(t, filepath.Join(root, "w"), Options{}), "b.txt")
}

func TestCoreSettings(t *testing.T) {
	name := filepath.Join(t.TempDir(), "config")
	for body, want := range map[string]bool{
		"[core]\n\tprecomposeUnicode = true\n":              true,
		"[core]\n\tprecomposeunicode = false\n":             false,
		"[core]\n\tprecomposeunicode\n":                     true,
		"[user]\n\tprecomposeunicode = true\n[core]\nx=1\n": false,
		"[core] precomposeunicode = \"yes\" ; note\n":       true,
		"[core \"x\"]\nprecomposeunicode = true\n":          false,
		"[core]\nprecomposeunicode = 0\n":                   false,
		"":                                                  false,
	} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := coreSetting(name, "precomposeunicode"); got != want {
			t.Errorf("%q: %v", body, got)
		}
	}
	// With the setting on, a decomposed name matches a composed rule.
	root := t.TempDir()
	write(t, root, map[string]string{"cafe\u0301": "", "x": ""})
	var got []string
	r, _ := parseRule("caf\u00e9", "", style{bytewise: true})
	w := &walker{root: root, repo: repo{compose: true}, file: func(p string) { got = append(got, filepath.Base(p)) }, fail: func(err error) { t.Error(err) }}
	w.dir("", []rule{r})
	check(t, got, "x")
}

// TestStarsInside covers the rules that TestAgainstGit leaves out with an older
// Git. The expected names are what Git 2.56.1 lists.
func TestStarsInside(t *testing.T) {
	for rules, want := range map[string]string{
		"*\n!*/\n!a**/foo.txt\n":   "a/foo.txt",
		"*\n!*/\n!a/b**/foo.txt\n": "a/b/foo.txt",
		"*\n!*/\n!/a**\n":          "afoo.txt",
		"*\n!*/\n!a/**/foo.txt\n":  "a/b/c/foo.txt a/b/foo.txt a/foo.txt",
	} {
		root := t.TempDir()
		write(t, root, map[string]string{"afoo.txt": "", "a/foo.txt": "", "a/b/foo.txt": "", "a/b/c/foo.txt": "", ".gitignore": rules})
		t.Run(strings.ReplaceAll(rules, "\n", " "), func(t *testing.T) { check(t, list(t, root, Options{}), want) })
	}
}
