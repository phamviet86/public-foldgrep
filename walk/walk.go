// Package walk lists the files a recursive search should read.
package walk

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/phamviet86/public-foldgrep/foldmatch"
)

// Options selects files. The zero value skips hidden files and files that Git
// would ignore.
type Options struct {
	Hidden   bool     // include names that start with a dot, except .git
	NoIgnore bool     // do not read ignore files
	Globs    []string // gitignore-style; "!" excludes; others include

	// Warn is told about ignore files that exist and cannot be used. It may
	// be nil.
	Warn func(error)
}

// Walk calls file for every regular file under root, in name order, and fail
// for every path it cannot read. Paths are root joined with the relative path;
// when root is "" the current directory is searched and paths are relative.
// Symbolic links below root are not followed.
func Walk(root string, opt Options, file func(name string), fail func(error)) {
	if opt.Warn == nil {
		opt.Warn = func(error) {}
	}
	w := &walker{opt: opt, file: file, fail: fail, root: root}
	for _, g := range opt.Globs {
		// Globs and names are compared in NFC, so that a glob typed in one
		// Unicode form selects names stored in another.
		if r, ok := parseRule(foldmatch.Compose(g), "", style{}); ok {
			w.globs = append(w.globs, r)
			w.include = w.include || !r.negate
		}
	}
	if !opt.NoIgnore {
		w.repo = findRepo(w.disk(""), opt.Warn)
	}
	w.dir("", w.repo.rules)
}

// ValidGlob reports whether g can be used in Options.Globs.
func ValidGlob(g string) bool {
	_, ok := parseRule(g, "", style{})
	return ok
}

type walker struct {
	opt     Options
	file    func(string)
	fail    func(error)
	root    string
	repo    repo
	globs   []rule
	include bool
}

func (w *walker) disk(rel string) string {
	if w.root == "" {
		if rel == "" {
			return "."
		}
		return filepath.FromSlash(rel)
	}
	if rel == "" {
		return w.root
	}
	return strings.TrimRight(w.root, `/`+string(filepath.Separator)) + string(filepath.Separator) + filepath.FromSlash(rel)
}

func (w *walker) dir(rel string, rules []rule) {
	entries, err := os.ReadDir(w.disk(rel))
	if err != nil {
		w.fail(err)
	}
	if !w.opt.NoIgnore {
		for _, e := range entries {
			if e.Name() == ".gitignore" {
				// The full slice expression keeps siblings from sharing rules.
				rules = append(rules[:len(rules):len(rules)], readRules(w.disk(path.Join(rel, ".gitignore")), path.Join(w.repo.prefix, rel), true, w.repo.style, w.opt.Warn)...)
				break
			}
		}
	}
	for _, e := range entries {
		name := e.Name()
		if name == ".git" || !w.opt.Hidden && strings.HasPrefix(name, ".") {
			continue
		}
		isDir := e.IsDir()
		if !isDir && e.Type()&fs.ModeType != 0 {
			continue // symbolic links, sockets, devices
		}
		p := path.Join(rel, name)
		if !w.opt.NoIgnore {
			name := path.Join(w.repo.prefix, p)
			if w.repo.compose {
				name = foldmatch.Compose(name)
			}
			if ignored(rules, name, isDir) {
				continue
			}
		}
		if len(w.globs) > 0 && !w.selected(foldmatch.Compose(p), isDir) {
			continue
		}
		if isDir {
			w.dir(p, rules)
		} else {
			w.file(w.disk(p))
		}
	}
}

func (w *walker) selected(rel string, dir bool) bool {
	for i := len(w.globs) - 1; i >= 0; i-- {
		if w.globs[i].match(rel, dir) {
			return !w.globs[i].negate
		}
	}
	// A directory that no glob names may still hold files that one selects.
	return dir || !w.include || w.underSelected(rel)
}

// underSelected reports whether a directory above rel is selected by a glob,
// so that -g docs/ includes everything in docs.
func (w *walker) underSelected(rel string) bool {
	for d := path.Dir(rel); d != "."; d = path.Dir(d) {
		for i := len(w.globs) - 1; i >= 0; i-- {
			if w.globs[i].match(d, true) {
				return !w.globs[i].negate
			}
		}
	}
	return false
}
