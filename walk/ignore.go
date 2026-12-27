package walk

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// rule is one line of a .gitignore file, or one -g glob.
type rule struct {
	base    string // directory the rule belongs to, "/"-separated, "" for the root
	negate  bool
	dirOnly bool
	name    bool           // no slash in the pattern: compare with the last path element
	literal string         // the start of the pattern, before any wildcard
	re      *regexp.Regexp // the rest; nil when there is no wildcard
	style
}

// style is how a pattern is compared.
type style struct {
	bytewise bool // match bytes, as Git does, and not characters
	fold     bool // core.ignorecase: ignore the case of ASCII letters
}

func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}, s)
}

// widen turns every byte into a code point of its own. Git matches bytes: "?"
// is one byte of "é", not the letter.
func widen(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		ascii = ascii && s[i] < 0x80
	}
	if ascii {
		return s
	}
	rs := make([]rune, len(s))
	for i := range rs {
		rs[i] = rune(s[i])
	}
	return string(rs)
}

// parseRule reads one gitignore line. ok is false for blanks, comments and patterns that can
// match nothing.
func parseRule(line, base string, how style) (r rule, ok bool) {
	line = trimSpaces(strings.TrimSuffix(line, "\r"))
	if line == "" || line[0] == '#' {
		return r, false
	}
	r.base = base
	r.style = how
	if line[0] == '!' {
		r.negate = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if line == "" {
		return r, false
	}
	r.name = !strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	i := strings.IndexAny(line, `*?[\`)
	if i < 0 {
		r.literal = line
		return r, true
	}
	if !r.name {
		// Git compares the part before the first wildcard on its own and then
		// starts anew. So "**" is at the start of an element in "a**/b", which
		// matches "ab" and "a/c/b".
		r.literal, line = line[:i], line[i:]
	}
	if how.bytewise {
		line = widen(line)
	}
	expr, ok := globRegexp(line, how.fold)
	if !ok {
		return r, false
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return r, false
	}
	r.re = re
	return r, true
}

// trimSpaces removes trailing spaces that no backslash protects.
func trimSpaces(s string) string {
	end := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			continue
		}
		if s[i] == '\\' {
			i++
		}
		end = min(i+1, len(s))
	}
	return s[:end]
}

// globRegexp translates a gitignore glob. "*", "?" and "[...]" never match "/";
// "**", or more stars, as a whole path element does. ok is false when the glob is malformed; it
// then matches nothing, as in Git. With fold, the expression is for names in
// lower case.
func globRegexp(glob string, fold bool) (expr string, ok bool) {
	var sb strings.Builder
	sb.WriteString(`(?s)\A`)
	rs := []rune(glob)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		atStart := i == 0 || rs[i-1] == '/'
		stars := 0
		for i+stars < len(rs) && rs[i+stars] == '*' {
			stars++
		}
		switch {
		case atStart && stars >= 2 && i+stars < len(rs) && rs[i+stars] == '/':
			sb.WriteString(`(?:.*/)?`)
			i += stars
		case atStart && stars >= 2 && i+stars+1 < len(rs) && rs[i+stars] == '\\' && rs[i+stars+1] == '/':
			sb.WriteString(`.*`)
			i += stars - 1
		case atStart && stars >= 2 && i+stars == len(rs):
			sb.WriteString(`.*`)
			i += stars - 1
		case stars > 0:
			sb.WriteString(`[^/]*`)
			i += stars - 1
		case c == '?':
			sb.WriteString(`[^/]`)
		case c == '\\':
			i++
			if i == len(rs) {
				return "", false
			}
			sb.WriteString(regexp.QuoteMeta(string(rs[i])))
		case c == '[':
			class, end, ok := globClass(rs, i, fold)
			if !ok {
				return "", false
			}
			sb.WriteString(class)
			i = end
		default:
			if fold {
				sb.WriteString(regexp.QuoteMeta(lowerASCII(string(c))))
			} else {
				sb.WriteString(regexp.QuoteMeta(string(c)))
			}
		}
	}
	sb.WriteString(`\z`)
	return sb.String(), true
}

// globClass translates the bracket expression at rs[i] and returns the index of
// its closing bracket. With fold, ranges and [:upper:] also cover the lower case
// of their capitals; a single capital or one behind a backslash does not, which
// is what Git does.
func globClass(rs []rune, i int, fold bool) (expr string, end int, ok bool) {
	i++
	negate := i < len(rs) && (rs[i] == '!' || rs[i] == '^')
	if negate {
		i++
	}
	var sb strings.Builder
	add := func(lo, hi rune) {
		// Leave out "/", which a class never matches.
		if lo <= '/' && '/' <= hi && !negate {
			if lo < '/' {
				fmt.Fprintf(&sb, `\x{%x}-\x{%x}`, lo, '/'-1)
			}
			lo = '/' + 1
		}
		if lo <= hi {
			fmt.Fprintf(&sb, `\x{%x}-\x{%x}`, lo, hi)
		}
	}
	addRange := func(lo, hi rune) {
		add(lo, hi)
		if a, z := max(lo, 'A'), min(hi, 'Z'); fold && a <= z {
			add(a+'a'-'A', z+'a'-'A')
		}
	}
	prev := rune(-1)
	for first := true; ; first = false {
		if i >= len(rs) {
			return "", 0, false
		}
		c := rs[i]
		if c == ']' && !first {
			break
		}
		switch {
		case c == '-' && prev >= 0 && i+1 < len(rs) && rs[i+1] != ']':
			i++
			if rs[i] == '\\' {
				i++
				if i >= len(rs) {
					return "", 0, false
				}
			}
			addRange(prev, rs[i])
			prev = -1
			i++
			continue
		case c == '[' && i+1 < len(rs) && rs[i+1] == ':':
			j := i + 2
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			if j >= len(rs) {
				return "", 0, false
			}
			if j-1 >= i+2 && rs[j-1] == ':' {
				in, known := posixClasses[string(rs[i+2:j-1])]
				if !known {
					return "", 0, false
				}
				for x := rune(0); x < 128; x++ {
					if in(x) {
						addRange(x, x)
					}
				}
				prev = -1
				i = j + 1
				continue
			}
		case c == '\\':
			i++
			if i >= len(rs) {
				return "", 0, false
			}
			c = rs[i]
		}
		add(c, c)
		prev = c
		i++
	}
	switch {
	case negate:
		return "[^/" + sb.String() + "]", i, true
	case sb.Len() == 0:
		return "", 0, false
	}
	return "[" + sb.String() + "]", i, true
}

func between(lo, hi rune) func(rune) bool {
	return func(r rune) bool { return r >= lo && r <= hi }
}

func either(fs ...func(rune) bool) func(rune) bool {
	return func(r rune) bool {
		for _, f := range fs {
			if f(r) {
				return true
			}
		}
		return false
	}
}

var (
	isUpper = between('A', 'Z')
	isLower = between('a', 'z')
	isDigit = between('0', '9')
	isAlnum = either(isUpper, isLower, isDigit)
	isGraph = between(33, 126)

	posixClasses = map[string]func(rune) bool{
		"alnum":  isAlnum,
		"alpha":  either(isUpper, isLower),
		"blank":  func(r rune) bool { return r == ' ' || r == '\t' },
		"cntrl":  func(r rune) bool { return r < 32 || r == 127 },
		"digit":  isDigit,
		"graph":  isGraph,
		"lower":  isLower,
		"print":  between(32, 126),
		"punct":  func(r rune) bool { return isGraph(r) && !isAlnum(r) },
		"space":  either(between(9, 13), between(' ', ' ')),
		"upper":  isUpper,
		"xdigit": either(isDigit, between('a', 'f'), between('A', 'F')),
	}
)

// match reports whether the rule covers rel, a path relative to the root.
func (r *rule) match(rel string, dir bool) bool {
	if r.dirOnly && !dir {
		return false
	}
	if r.base != "" {
		if !strings.HasPrefix(rel, r.base+"/") {
			return false
		}
		rel = rel[len(r.base)+1:]
	}
	if r.name {
		rel = path.Base(rel)
	}
	if r.fold {
		rel = lowerASCII(rel)
		if len(rel) < len(r.literal) || rel[:len(r.literal)] != lowerASCII(r.literal) {
			return false
		}
	} else if !strings.HasPrefix(rel, r.literal) {
		return false
	}
	rel = rel[len(r.literal):]
	if r.re == nil {
		return rel == ""
	}
	if r.bytewise {
		rel = widen(rel)
	}
	return r.re.MatchString(rel)
}

// ignored applies the rules in order: the last one that matches decides.
func ignored(rules []rule, rel string, dir bool) bool {
	for i := len(rules) - 1; i >= 0; i-- {
		if rules[i].match(rel, dir) {
			return !rules[i].negate
		}
	}
	return false
}

// readRules reads an ignore file. A missing file is no error. A file that
// exists and cannot be used is passed to warn, because then the search reads
// files that the user expects to be ignored. Git does not follow a symbolic link
// named .gitignore; inTree applies the same rule. Only regular files are opened,
// because reading a named pipe could wait for ever.
func readRules(file, base string, inTree bool, how style, warn func(error)) []rule {
	stat := os.Stat
	if inTree {
		stat = os.Lstat
	}
	st, err := stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		warn(fmt.Errorf("ignore rules not used: %w", err))
		return nil
	case st.IsDir():
		return nil
	case !st.Mode().IsRegular():
		warn(fmt.Errorf("ignore rules not used: %s is not a regular file", file))
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		warn(fmt.Errorf("ignore rules not used: %w", err))
		return nil
	}
	var out []rule
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		if r, ok := parseRule(line, base, how); ok {
			out = append(out, r)
		}
	}
	return out
}

// repo is what a walk needs to know about the Git work tree it is in.
type repo struct {
	rules   []rule // from info/exclude and every .gitignore above the folder
	prefix  string // path of the folder in the work tree, "" at the top
	compose bool   // Git composes file names before it compares them
	style   style  // how Git compares names here
}

// findRepo looks for the work tree that holds dir. Outside one, the result is
// empty.
func findRepo(dir string, warn func(error)) repo {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return repo{style: style{bytewise: true}}
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	top := abs
	for {
		if _, err := os.Stat(filepath.Join(top, ".git")); err == nil {
			break
		}
		up := filepath.Dir(top)
		if up == top {
			return repo{style: style{bytewise: true}}
		}
		top = up
	}
	rel, err := filepath.Rel(top, abs)
	if err != nil {
		return repo{style: style{bytewise: true}}
	}
	r := repo{style: style{bytewise: true}}
	if git := gitDir(top); git != "" {
		config := filepath.Join(git, "config")
		r.style.fold = coreSetting(config, "ignorecase")
		r.compose = runtime.GOOS == "darwin" && coreSetting(config, "precomposeunicode")
		r.rules = readRules(filepath.Join(git, "info", "exclude"), "", false, r.style, warn)
	}
	r.prefix = filepath.ToSlash(rel)
	if r.prefix == "." {
		r.prefix = ""
		return r
	}
	base := ""
	for _, part := range strings.Split(r.prefix, "/") {
		r.rules = append(r.rules, readRules(filepath.Join(top, filepath.FromSlash(base), ".gitignore"), base, true, r.style, warn)...)
		base = path.Join(base, part)
	}
	return r
}

// gitDir returns the directory with the shared files of the repository. In a
// linked work tree or a submodule .git is a file that names another directory.
func gitDir(top string) string {
	dir := filepath.Join(top, ".git")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		if err != nil || !st.Mode().IsRegular() {
			return ""
		}
		b, err := readRegular(dir)
		to, ok := strings.CutPrefix(string(b), "gitdir: ")
		if err != nil || !ok {
			return ""
		}
		dir = within(top, to)
	}
	if b, err := readRegular(filepath.Join(dir, "commondir")); err == nil {
		return within(dir, string(b))
	}
	return dir
}

func within(dir, to string) string {
	to = filepath.FromSlash(strings.TrimRight(to, "\r\n"))
	if filepath.IsAbs(to) {
		return to
	}
	return filepath.Join(dir, to)
}

// readRegular is os.ReadFile for regular files only. Opening a named pipe could
// wait for ever.
func readRegular(file string) ([]byte, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", file)
	}
	return os.ReadFile(file)
}

// coreSetting reads a boolean from the [core] section of a Git configuration
// file. "git init" stores there what the file system does: ignorecase when it
// ignores case, and precomposeunicode on macOS, where Git then reads decomposed
// file names as composed ones.
func coreSetting(config, name string) bool {
	b, err := readRegular(config)
	if err != nil {
		return false
	}
	core, on := false, false
	for _, line := range strings.Split(strings.ToLower(string(b)), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section, rest, _ := strings.Cut(line[1:], "]")
			core = strings.TrimSpace(section) == "core"
			line = rest
		}
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		key, value, has := strings.Cut(line, "=")
		if !core || strings.TrimSpace(key) != name {
			continue
		}
		switch value = strings.ReplaceAll(strings.TrimSpace(value), `"`, ""); value {
		case "true", "yes", "on":
			on = true
		default:
			n, err := strconv.Atoi(value)
			on = !has || err == nil && n != 0
		}
	}
	return on
}
