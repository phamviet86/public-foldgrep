package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/phamviet86/public-foldgrep/foldmatch"
	"github.com/phamviet86/public-foldgrep/walk"
)

const version = "0.1.0"

type config struct {
	match   foldmatch.Options
	pattern string
	paths   []string

	files, count, quiet, lineNumber, json, rank bool
	withName, noName                            bool
	before, after                               int
	globs                                       []string
	hidden, noIgnore, text                      bool
	color                                       string

	help, version bool
}

func usage() string {
	var sb strings.Builder
	sb.WriteString(`foldgrep finds literal text in files, whatever Unicode form it is stored in.

Usage: foldgrep [flags] <pattern> [path...]

Without a path it searches standard input when that is a pipe or a file, and
the current directory otherwise. The pattern is literal text; there are no
regular expressions.

How to compare (each level accepts what the ones before it accept):
      --exact             the same code points
      --equivalent        canonical equivalence: NFC, NFD, mark order (default)
      --compat            also full width, half width, ligatures, superscripts
      --no-accent         also ignore accents on Latin, Greek and Cyrillic
                          letters; đ=d ø=o ł=l ß=ss æ=ae œ=oe þ=th ð=d and so on
  -i, --ignore-case       full Unicode case folding
  -w, --word              no letter, digit or underscore next to the match
      --lang CODE[,CODE]  extra spelling rules, see below
      --ignore-invisible  ignore soft hyphen, zero-width space, word joiner,
                          U+FEFF, variation selectors; no-break space = space
      --ignore-joiners    ignore ZWNJ and ZWJ, which can change the meaning

What to print:
  -n, --line-number       line numbers
  -A, --after NUM         lines of context after a match
  -B, --before NUM        lines of context before a match
  -C, --context NUM       lines of context on both sides
  -l, --files             only the names of files with a match
  -c, --count             the number of matching lines for each file
  -q, --quiet             nothing; stop at the first match
  -H, --with-filename     always print file names
      --no-filename       never print file names
      --json              one JSON object per line
      --rank              strictest matches first (keeps results in memory)
      --color WHEN        auto, always or never

Which files to read:
  -g, --glob GLOB         only files that match; !GLOB excludes; repeatable
      --hidden            also hidden files and directories
      --no-ignore         also files excluded by .gitignore
  -a, --text              also files that hold a NUL byte

  -h, --help              this text
      --version           version numbers

Languages for --lang:
`)
	for _, l := range foldmatch.Languages() {
		fmt.Fprintf(&sb, "  %-4s%s\n", l.Code, l.Summary)
	}
	sb.WriteString("\nExit status: 0 a line matched, 1 none did, 2 an error occurred.\n")
	return sb.String()
}

func parseArgs(args []string) (*config, error) {
	c := &config{color: "auto"}
	c.match.Level = foldmatch.Equivalent
	levelFlag := ""
	var rest []string

	set := func(name string, value func() (string, error)) error {
		level := func(l foldmatch.Level) error {
			if levelFlag != "" && levelFlag != name {
				return fmt.Errorf("%s and %s cannot be combined", levelFlag, name)
			}
			levelFlag, c.match.Level = name, l
			return nil
		}
		number := func(dst ...*int) error {
			v, err := value()
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("%s needs a number, not %q", name, v)
			}
			for _, d := range dst {
				*d = n
			}
			return nil
		}
		switch name {
		case "--exact":
			return level(foldmatch.Exact)
		case "--equivalent":
			return level(foldmatch.Equivalent)
		case "--compat":
			return level(foldmatch.Compat)
		case "--no-accent":
			return level(foldmatch.NoAccent)
		case "-i", "--ignore-case":
			c.match.IgnoreCase = true
		case "-w", "--word":
			c.match.Word = true
		case "--lang":
			v, err := value()
			if err != nil {
				return err
			}
			c.match.Languages = append(c.match.Languages, strings.Split(v, ",")...)
		case "--ignore-invisible":
			c.match.IgnoreInvisible = true
		case "--ignore-joiners":
			c.match.IgnoreJoiners = true
		case "-n", "--line-number":
			c.lineNumber = true
		case "-A", "--after":
			return number(&c.after)
		case "-B", "--before":
			return number(&c.before)
		case "-C", "--context":
			return number(&c.before, &c.after)
		case "-l", "--files":
			c.files = true
		case "-c", "--count":
			c.count = true
		case "-q", "--quiet":
			c.quiet = true
		case "-H", "--with-filename":
			c.withName, c.noName = true, false
		case "--no-filename":
			c.withName, c.noName = false, true
		case "--json":
			c.json = true
		case "--rank":
			c.rank = true
		case "--color":
			v, err := value()
			if err != nil {
				return err
			}
			if v != "auto" && v != "always" && v != "never" {
				return fmt.Errorf("--color needs auto, always or never, not %q", v)
			}
			c.color = v
		case "-g", "--glob":
			v, err := value()
			if err != nil {
				return err
			}
			if !walk.ValidGlob(v) {
				return fmt.Errorf("invalid glob %q", v)
			}
			c.globs = append(c.globs, v)
		case "--hidden":
			c.hidden = true
		case "--no-ignore":
			c.noIgnore = true
		case "-a", "--text":
			c.text = true
		case "-h", "--help":
			c.help = true
		case "--version":
			c.version = true
		default:
			return fmt.Errorf("unknown flag %s", name)
		}
		return nil
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", name)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--":
			rest = append(rest, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(a, "--"):
			name, v, has := strings.Cut(a, "=")
			used := false
			err := set(name, func() (string, error) {
				used = true
				if has {
					return v, nil
				}
				return next(name)
			})
			if err != nil {
				return nil, err
			}
			if has && !used {
				return nil, fmt.Errorf("%s takes no value", name)
			}
		case len(a) > 1 && a[0] == '-':
			// Short flags can be joined: -inw, -A3, -g'*.md'.
			for j := 1; j < len(a); j++ {
				name := "-" + a[j:j+1]
				used := false
				err := set(name, func() (string, error) {
					used = true
					if j+1 < len(a) {
						return a[j+1:], nil
					}
					return next(name)
				})
				if err != nil {
					return nil, err
				}
				if used {
					break
				}
			}
		default:
			rest = append(rest, a)
		}
	}
	if c.help || c.version {
		return c, nil
	}
	if len(rest) == 0 {
		return nil, fmt.Errorf("no pattern given")
	}
	c.pattern, c.paths = rest[0], rest[1:]
	context := c.before > 0 || c.after > 0
	switch {
	case c.files && c.count:
		return nil, fmt.Errorf("-l and -c cannot be combined")
	case c.rank && (context || c.count):
		return nil, fmt.Errorf("--rank cannot be combined with -A, -B, -C or -c")
	}
	return c, nil
}
