// Command foldgrep finds literal text in files, whatever Unicode form the text
// is stored in.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"time"

	"github.com/phamviet86/public-foldgrep/foldmatch"
	"github.com/phamviet86/public-foldgrep/walk"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

const (
	exitMatch   = 0
	exitNoMatch = 1
	exitError   = 2
)

func run(args []string, stdin *os.File, stdout, stderr io.Writer) int {
	c, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "foldgrep: %v\nTry 'foldgrep --help'.\n", err)
		return exitError
	}
	if c.help || c.version {
		text := usage()
		if !c.help {
			text = fmt.Sprintf("foldgrep %s (Unicode %s)\n", version, foldmatch.UnicodeVersion)
		}
		if _, err := io.WriteString(stdout, text); err != nil {
			fmt.Fprintf(stderr, "foldgrep: %v\n", err)
			return exitError
		}
		return exitMatch
	}
	m, err := foldmatch.Compile(c.pattern, c.match)
	if err != nil {
		fmt.Fprintf(stderr, "foldgrep: %v\n", err)
		return exitError
	}
	roots := c.paths
	if len(roots) == 0 {
		if piped(stdin) {
			roots = []string{"-"}
		} else {
			roots = []string{""}
		}
	}
	s := &searcher{config: c, m: m, showName: len(roots) > 1, single: len(roots) == 1}
	for _, r := range roots {
		if st, err := os.Stat(orDot(r)); r != "-" && err == nil && st.IsDir() {
			s.showName, s.single = true, false
		}
	}
	s.showName = (s.showName || c.withName) && !c.noName
	s.colors = c.color == "always" || c.color == "auto" && os.Getenv("NO_COLOR") == "" && terminal(stdout)
	if c.json {
		s.colors = false
	}
	return s.search(roots, stdin, stdout, stderr)
}

type job struct {
	name  string
	named bool
	done  chan result

	// late, when set, produces the result instead of a worker. It runs only
	// when the results before it are printed.
	late func() result
}

func (s *searcher) standardInput(stdin *os.File, stderr io.Writer) result {
	var hint *time.Timer
	if len(s.paths) == 0 {
		// A caller that leaves a pipe open without writing to it would
		// otherwise wait for ever without knowing why.
		hint = time.AfterFunc(2*time.Second, func() {
			fmt.Fprintln(stderr, "foldgrep: waiting for standard input; give a path, such as '.', to search files")
		})
	}
	var buf []byte
	err := readAll(stdin, &buf)
	if hint != nil {
		hint.Stop()
	}
	r := s.data(stdinName, buf)
	if err != nil {
		r = result{err: err}
	}
	if r.err != nil {
		r.err = fmt.Errorf("%s: %w", stdinName, r.err)
	}
	return r
}

// search reads the files in parallel and prints the results in walk order.
func (s *searcher) search(roots []string, stdin *os.File, stdout, stderr io.Writer) int {
	workers := runtime.GOMAXPROCS(0)
	work := make(chan *job)
	order := make(chan *job, 64*workers)
	stop := make(chan struct{})
	send := func(j *job, needsWork bool) {
		select {
		case order <- j:
		case <-stop:
			return
		}
		if needsWork {
			select {
			case work <- j:
			case <-stop:
			}
		}
	}
	finished := func(r result) *job {
		j := &job{done: make(chan result, 1)}
		j.done <- r
		return j
	}
	go func() {
		defer close(order)
		defer close(work)
		for _, root := range roots {
			if root == "-" {
				send(&job{late: func() result { return s.standardInput(stdin, stderr) }}, false)
				continue
			}
			st, err := os.Stat(orDot(root))
			switch {
			case err != nil:
				send(finished(result{err: err}), false)
			case !st.IsDir() && !st.Mode().IsRegular():
				// Opening a named pipe can wait for ever, and reading it takes
				// the data away from others. Do that only if the search gets
				// this far.
				send(&job{late: func() result {
					var buf []byte
					return s.file(root, true, &buf)
				}}, false)
			case !st.IsDir():
				send(&job{name: root, named: true, done: make(chan result, 1)}, true)
			default:
				walk.Walk(root, walk.Options{Hidden: s.hidden, NoIgnore: s.noIgnore, Globs: s.globs,
					Warn: func(err error) { send(finished(result{err: err, warning: true}), false) }},
					func(name string) { send(&job{name: name, done: make(chan result, 1)}, true) },
					func(err error) { send(finished(result{err: err}), false) })
			}
		}
	}()
	for range workers {
		go func() {
			var buf []byte
			for j := range work {
				j.done <- s.file(j.name, j.named, &buf)
			}
		}()
	}
	// An early return does not wait for the goroutines: the result is known.
	defer close(stop)

	out := bufio.NewWriterSize(stdout, 64<<10)
	status := exitNoMatch
	failed, printed := false, false
	var ranked []chunk
	for j := range order {
		var r result
		if j.late != nil {
			out.Flush() // it may take long, so show what there is
			r = j.late()
		} else {
			r = <-j.done
		}
		if r.err != nil {
			out.Flush()
			if r.warning {
				fmt.Fprintf(stderr, "foldgrep: warning: %v\n", r.err)
			} else {
				fmt.Fprintf(stderr, "foldgrep: %v\n", r.err)
				failed = true
			}
		}
		if r.matched {
			status = exitMatch
			if s.quiet {
				// As in grep, a match decides, whatever went wrong before.
				return exitMatch
			}
		}
		if s.rank {
			ranked = append(ranked, r.chunks...)
			continue
		}
		if len(r.chunks) > 0 {
			if printed && (s.before > 0 || s.after > 0) && !s.json && !s.files && !s.count {
				out.WriteString("--\n")
			}
			printed = true
		}
		for _, c := range r.chunks {
			if _, err := out.Write(c.out); err != nil {
				fmt.Fprintf(stderr, "foldgrep: %v\n", err)
				return exitError
			}
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].level < ranked[j].level })
	for _, c := range ranked {
		out.Write(c.out) // Flush below reports a failure
	}
	if err := out.Flush(); err != nil {
		fmt.Fprintf(stderr, "foldgrep: %v\n", err)
		return exitError
	}
	if failed {
		return exitError
	}
	return status
}

func orDot(root string) string {
	if root == "" {
		return "."
	}
	return root
}

// piped reports whether f is a pipe or a regular file, not a terminal or
// /dev/null.
func piped(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && (st.Mode()&os.ModeNamedPipe != 0 || st.Mode().IsRegular())
}

func terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb"
}
