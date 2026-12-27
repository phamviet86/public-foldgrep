package walk

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// rule is one line of a .gitignore file, or one -g glob.
type rule struct {
	base    string // directory the rule belongs to, "/"-separated, "" for the root
	negate  bool
	dirOnly bool
	name    bool   // no slash in the pattern: compare with the last path element
	literal string // set when the pattern has no wildcard
	re      *regexp.Regexp
}

// parseRule reads one gitignore line. ok is false for blanks and comments.
func parseRule(line, base string) (r rule, ok bool) {
	line = strings.TrimSuffix(line, "\r")
	// Trailing spaces do not count unless a backslash protects them.
	for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, `\ `) {
		line = line[:len(line)-1]
	}
	if line == "" || line[0] == '#' {
		return r, false
	}
	r.base = base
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
	if !strings.ContainsAny(line, `*?[\`) {
		r.literal = line
		return r, true
	}
	re, err := regexp.Compile(globRegexp(line))
	if err != nil {
		return r, false // git ignores a pattern it cannot parse
	}
	r.re = re
	return r, true
}

// globRegexp translates a gitignore glob. "*" and "?" stop at "/", "**" as a
// whole path element does not.
func globRegexp(glob string) string {
	var sb strings.Builder
	sb.WriteString(`(?s)\A`)
	rs := []rune(glob)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		rest := string(rs[i:])
		atStart := i == 0 || rs[i-1] == '/'
		switch {
		case atStart && strings.HasPrefix(rest, "**/"):
			sb.WriteString(`(?:[^/]+/)*`)
			i += 2
		case atStart && rest == "**":
			sb.WriteString(`.+`)
			i++
		case c == '*':
			for i+1 < len(rs) && rs[i+1] == '*' {
				i++
			}
			sb.WriteString(`[^/]*`)
		case c == '?':
			sb.WriteString(`[^/]`)
		case c == '\\' && i+1 < len(rs):
			i++
			sb.WriteString(regexp.QuoteMeta(string(rs[i])))
		case c == '[':
			j := i + 1
			if j < len(rs) && (rs[j] == '!' || rs[j] == '^') {
				j++
			}
			if j < len(rs) && rs[j] == ']' {
				j++
			}
			for j < len(rs) && rs[j] != ']' {
				if rs[j] == '\\' || rs[j] == '[' && j+1 < len(rs) && rs[j+1] == ':' {
					j++
				}
				j++
			}
			if j >= len(rs) {
				sb.WriteString(`\[`)
				continue
			}
			class := string(rs[i+1 : j])
			sb.WriteByte('[')
			if class[0] == '!' || class[0] == '^' {
				sb.WriteString(`^/`)
				class = class[1:]
			}
			if strings.HasPrefix(class, "]") {
				sb.WriteString(`\]`)
				class = class[1:]
			}
			sb.WriteString(class)
			sb.WriteByte(']')
			i = j
		default:
			sb.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	sb.WriteString(`\z`)
	return sb.String()
}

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
	if r.re == nil {
		return rel == r.literal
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

func readRules(file, base string) []rule {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []rule
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		if r, ok := parseRule(line, base); ok {
			out = append(out, r)
		}
	}
	return out
}

// repoRules finds the Git work tree that holds dir. It returns the rules of
// .git/info/exclude and of every .gitignore above dir, and the path of dir
// relative to the top of the work tree. Outside a work tree both are empty.
func repoRules(dir string) (rules []rule, prefix string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, ""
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
			return nil, ""
		}
		top = up
	}
	rel, err := filepath.Rel(top, abs)
	if err != nil {
		return nil, ""
	}
	prefix = filepath.ToSlash(rel)
	rules = readRules(filepath.Join(top, ".git", "info", "exclude"), "")
	if prefix == "." {
		return rules, ""
	}
	base := ""
	for _, part := range strings.Split(prefix, "/") {
		rules = append(rules, readRules(filepath.Join(top, filepath.FromSlash(base), ".gitignore"), base)...)
		base = path.Join(base, part)
	}
	return rules, prefix
}
