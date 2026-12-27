package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"unicode/utf8"

	"github.com/phamviet86/public-foldgrep/foldmatch"
)

const stdinName = "(standard input)"

// result is the finished output for one file.
type result struct {
	matched bool
	chunks  []chunk
	err     error
	warning bool // err does not change the exit status
}

// chunk is output that --rank moves as a whole.
type chunk struct {
	level foldmatch.Level
	out   []byte
}

var (
	errBinary = errors.New("binary file, not searched; use -a to search it")
	errUTF16  = errors.New("UTF-16 text is not supported, not searched; convert it to UTF-8")
)

type searcher struct {
	*config
	m        *foldmatch.Matcher
	showName bool
	single   bool // the user named exactly one file, or standard input
	colors   bool
}

// file searches one file. named says that the user named it, so that a skipped
// binary file is reported.
func (s *searcher) file(name string, named bool, buf *[]byte) result {
	f, err := os.Open(name)
	if err != nil {
		return result{err: err}
	}
	defer f.Close()
	if err := readAll(f, buf); err != nil {
		return result{err: err}
	}
	r := s.data(name, *buf)
	if r.err == errBinary && !named {
		r.err = nil
	}
	if r.err == errBinary || r.err == errUTF16 {
		r.err = &os.PathError{Op: "read", Path: name, Err: r.err}
	}
	return r
}

// readAll reads f into *buf, growing and keeping the buffer for the next file.
func readAll(f *os.File, buf *[]byte) error {
	b := (*buf)[:0]
	if st, err := f.Stat(); err == nil && int64(cap(b)) <= st.Size() {
		b = make([]byte, 0, st.Size()+512)
	}
	for {
		if len(b) == cap(b) {
			b = append(b, 0)[:len(b)]
		}
		n, err := f.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if err != nil {
			*buf = b
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (s *searcher) data(name string, data []byte) result {
	var r result
	skip := 0
	switch {
	case bytes.HasPrefix(data, []byte("\xef\xbb\xbf")):
		skip = 3 // offsets still count these bytes
	case bytes.HasPrefix(data, []byte("\xff\xfe")), bytes.HasPrefix(data, []byte("\xfe\xff")):
		if !s.text {
			r.err = errUTF16
			return r
		}
	}
	if !s.text && bytes.IndexByte(data, 0) >= 0 {
		r.err = errBinary
		return r
	}
	text := data[skip:]
	p := &printer{searcher: s, name: name, text: text, skip: skip}
	sc := s.m.Scan(text)
	x, ok := sc.Next(0)
	r.matched = ok
	if s.quiet || !ok && !s.count {
		return r
	}
	if s.files {
		best := x.Level
		for s.rank && best > foldmatch.Exact {
			if x, ok = sc.Next(x.End); !ok {
				break
			}
			best = min(best, x.Level)
		}
		p.fileName(best)
		r.chunks = p.chunks
		return r
	}
	lines, lineNo, counted, printed := 0, 1, 0, 0
	afterLeft := 0
	first := true
	needNo := s.lineNumber || s.json
	number := func(at int) int {
		if needNo {
			lineNo += bytes.Count(text[counted:at], []byte{'\n'})
			counted = at
		}
		return lineNo
	}
	// contextAfter prints the lines still owed after the last match, up to stop.
	contextAfter := func(stop int) {
		for ; afterLeft > 0 && printed < stop; afterLeft-- {
			e := lineEnd(text, printed)
			p.line(number(printed), printed, e, nil)
			printed = e
		}
	}
	var ms []foldmatch.Match
	for ok {
		start := bytes.LastIndexByte(text[:x.Start], '\n') + 1
		end := lineEnd(text, x.End)
		lines++
		if s.count {
			x, ok = sc.Next(end)
			continue
		}
		ms = ms[:0]
		for ok && x.Start < end {
			ms = append(ms, x)
			x, ok = sc.Next(x.End)
		}
		contextAfter(start)
		from := start
		for i := 0; i < s.before && from > printed; i++ {
			from = bytes.LastIndexByte(text[:from-1], '\n') + 1
		}
		if !first && from > printed && (s.before > 0 || s.after > 0) {
			p.separator()
		}
		for from < start {
			e := lineEnd(text, from)
			p.line(number(from), from, e, nil)
			from = e
		}
		p.line(number(start), start, end, ms)
		first, printed, afterLeft = false, end, s.after
	}
	contextAfter(len(text))
	if s.count {
		p.count(lines)
	}
	r.chunks = p.chunks
	if !s.rank && p.buf != nil {
		r.chunks = []chunk{{out: p.buf}}
	}
	return r
}

// lineEnd returns the offset after the line feed that ends the line at p.
func lineEnd(text []byte, p int) int {
	if p > 0 && p == len(text) {
		return p
	}
	if i := bytes.IndexByte(text[p:], '\n'); i >= 0 {
		return p + i + 1
	}
	return len(text)
}

// printer formats the output for one file.
type printer struct {
	*searcher
	name   string
	text   []byte
	skip   int // bytes of the byte order mark before text
	buf    []byte
	chunks []chunk
}

const (
	colorName  = "\x1b[35m"
	colorLine  = "\x1b[32m"
	colorMatch = "\x1b[1;31m"
	colorOff   = "\x1b[0m"
)

func (p *printer) paint(color string, s string) {
	if p.colors {
		p.buf = append(p.buf, color...)
		p.buf = append(p.buf, s...)
		p.buf = append(p.buf, colorOff...)
		return
	}
	p.buf = append(p.buf, s...)
}

func (p *printer) flush(level foldmatch.Level) {
	p.chunks = append(p.chunks, chunk{level, p.buf})
	p.buf = nil
}

func (p *printer) separator() {
	if !p.json {
		p.buf = append(p.buf, "--\n"...)
	}
}

type jsonRecord struct {
	Type       string      `json:"type"`
	Path       string      `json:"path"`
	PathBase64 []byte      `json:"path_base64,omitempty"`
	Line       int         `json:"line,omitempty"`
	Offset     *int        `json:"offset,omitempty"`
	Text       *string     `json:"text,omitempty"`
	TextBase64 []byte      `json:"text_base64,omitempty"`
	Matches    []jsonMatch `json:"matches,omitempty"`
	Count      *int        `json:"count,omitempty"`
	Level      string      `json:"level,omitempty"`
}

type jsonMatch struct {
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Column     int    `json:"column"`
	ColumnChar int    `json:"column_char"`
	Text       string `json:"text"`
	TextBase64 []byte `json:"text_base64,omitempty"`
	Level      string `json:"level"`
}

func (p *printer) record(r jsonRecord) {
	r.Path = p.name
	if !utf8.ValidString(p.name) {
		r.PathBase64 = []byte(p.name)
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(r); err != nil {
		panic(err) // no field can fail to encode
	}
	p.buf = append(p.buf, b.Bytes()...)
}

// line prints the line text[s:e]; without matches it is a line of context.
func (p *printer) line(no, s, e int, ms []foldmatch.Match) {
	level := foldmatch.NoAccent
	for _, x := range ms {
		level = min(level, x.Level)
	}
	line := p.text[s:e]
	if p.json {
		// A carriage return stays: a search can match it, and offsets count it.
		line = bytes.TrimSuffix(line, []byte{'\n'})
		str, off := string(line), p.skip+s
		r := jsonRecord{Type: "context", Line: no, Offset: &off, Text: &str}
		if !utf8.Valid(line) {
			r.TextBase64 = line
		}
		chars, at := 1, s
		for _, x := range ms {
			chars += utf8.RuneCount(p.text[at:x.Start])
			at = x.Start
			r.Type = "match"
			jm := jsonMatch{
				Start: p.skip + x.Start, End: p.skip + x.End,
				Column:     x.Start - s + 1,
				ColumnChar: chars,
				Text:       string(p.text[x.Start:x.End]), Level: x.Level.String(),
			}
			if !utf8.ValidString(jm.Text) {
				jm.TextBase64 = p.text[x.Start:x.End]
			}
			r.Matches = append(r.Matches, jm)
		}
		p.record(r)
	} else {
		sep := ":"
		if ms == nil {
			sep = "-"
		}
		if p.showName {
			p.paint(colorName, p.name)
			p.buf = append(p.buf, sep...)
		}
		if p.lineNumber {
			p.paint(colorLine, strconv.Itoa(no))
			p.buf = append(p.buf, sep...)
		}
		if p.colors {
			at := s
			for _, x := range ms {
				p.buf = append(p.buf, p.text[at:x.Start]...)
				p.paint(colorMatch, string(p.text[x.Start:x.End]))
				at = x.End
			}
			line = p.text[at:e]
		}
		p.buf = append(p.buf, line...)
		if e == s || p.text[e-1] != '\n' {
			p.buf = append(p.buf, '\n')
		}
	}
	if p.rank {
		p.flush(level)
	}
}

func (p *printer) fileName(level foldmatch.Level) {
	if p.json {
		r := jsonRecord{Type: "file"}
		if p.rank {
			r.Level = level.String()
		}
		p.record(r)
	} else {
		p.paint(colorName, p.name)
		p.buf = append(p.buf, '\n')
	}
	p.flush(level)
}

// count prints the number of matching lines; a zero only when the user named a
// single file.
func (p *printer) count(n int) {
	if n == 0 && !p.single {
		return
	}
	if p.json {
		p.record(jsonRecord{Type: "count", Count: &n})
	} else {
		if p.showName {
			p.paint(colorName, p.name)
			p.buf = append(p.buf, ':')
		}
		p.buf = strconv.AppendInt(p.buf, int64(n), 10)
		p.buf = append(p.buf, '\n')
	}
}
