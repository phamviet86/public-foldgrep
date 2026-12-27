// Package foldmatch finds literal text whatever Unicode form it was stored in.
//
// The same text can be stored as different code points: "é" is one code point
// in NFC and two in NFD. A Matcher compares pattern and text at one of four
// levels and always reports byte offsets in the text it was given; the text is
// never rewritten.
package foldmatch

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// UnicodeVersion is the version of the Unicode data used for normalization.
const UnicodeVersion = norm.Version

// Level says how loosely text is compared. Each level accepts everything the
// levels before it accept.
type Level int

const (
	// Exact compares code points.
	Exact Level = iota
	// Equivalent adds canonical equivalence: composed and decomposed
	// characters, reordered marks, Hangul syllables and jamo, singletons.
	Equivalent
	// Compat adds compatibility equivalence: full-width and half-width forms,
	// ligatures, superscripts, circled numbers and so on.
	Compat
	// NoAccent also ignores marks on Latin, Greek and Cyrillic letters and
	// applies letter rules such as đ to d and ß to ss.
	NoAccent
)

func (l Level) String() string {
	if l >= Exact && l <= NoAccent {
		return [...]string{"exact", "equivalent", "compat", "no-accent"}[l]
	}
	return fmt.Sprintf("Level(%d)", int(l))
}

// Options configures Compile. The zero value is an exact, case-sensitive search.
type Options struct {
	Level      Level
	IgnoreCase bool // full case folding: "straße" equals "STRASSE"
	Word       bool // no letter, number or underscore may touch a match

	// The fields below need a Level above Exact.

	// Languages holds codes of extra spelling rules; see Languages.
	Languages []string
	// IgnoreInvisible ignores soft hyphen, zero-width space, word joiner,
	// U+FEFF and variation selectors 15 and 16, and treats no-break spaces
	// as a space.
	IgnoreInvisible bool
	// IgnoreJoiners ignores ZWNJ and ZWJ. They can distinguish words.
	IgnoreJoiners bool
}

// Match is one occurrence. Start and End are byte offsets in the searched text.
// Level is the strictest level at which this occurrence matches the pattern,
// with the other options unchanged.
type Match struct {
	Start, End int
	Level      Level
}

// These are the patterns and options Compile refuses.
var (
	ErrEmpty   = errors.New("empty pattern")
	ErrNewline = errors.New("pattern contains a line break")
	ErrMark    = errors.New("pattern starts with a combining mark; only an exact search can find that")
	ErrNothing = errors.New("nothing is left of the pattern after the characters to ignore are removed")
	ErrExact   = errors.New("language rules, ignore-invisible and ignore-joiners do not work with an exact search")
)

// Matcher is a compiled pattern. It is safe for concurrent use.
type Matcher struct {
	opt     Options
	pattern []byte
	folded  []byte    // case-folded pattern; only for Exact with IgnoreCase
	pieces  []piece   // key of the pattern; only above Exact
	k       *keyer    // only above Exact
	first   [256]bool // bytes that can start a match
	anchor  []byte    // bytes every match contains, or nil

	stricter func() []*Matcher // matchers for the levels between Exact and this one
}

// piece is a part of the pattern with one or more accepted keys.
type piece []string

// Compile prepares a pattern. The pattern is literal text, not a regular
// expression.
func Compile(pattern string, opt Options) (*Matcher, error) {
	if pattern == "" {
		return nil, ErrEmpty
	}
	if strings.Contains(pattern, "\n") {
		return nil, ErrNewline
	}
	m := &Matcher{opt: opt, pattern: []byte(pattern)}
	if opt.Level <= Exact {
		if len(opt.Languages) > 0 || opt.IgnoreInvisible || opt.IgnoreJoiners {
			return nil, ErrExact
		}
		if !opt.IgnoreCase {
			m.anchor = m.pattern
			return m, nil
		}
		m.folded = exactFold(m.pattern)
		m.setFirst(rune0(m.folded), func(f func(rune, []byte)) {
			for r, s := range fullFolds() {
				f(r, []byte(s))
			}
		}, true, m.folded)
		if isExtend(rune0(m.pattern)) {
			// The marks can stand in another order.
			for b := 0xCC; b < 256; b++ {
				m.first[b] = true
			}
		}
		return m, nil
	}
	lang, err := compileLangs(opt.Languages)
	if err != nil {
		return nil, err
	}
	m.k = keyerFor(opt, lang)
	for _, r := range pattern {
		if !m.k.skip[r] {
			if isExtend(r) {
				return nil, ErrMark
			}
			break
		}
	}
	m.setPieces(lang)
	if len(m.pieces) == 0 {
		return nil, ErrNothing
	}
	m.setFirstBytes()
	m.setAnchor()
	m.stricter = sync.OnceValue(func() []*Matcher {
		var out []*Matcher
		for l := Equivalent; l < opt.Level; l++ {
			o := opt
			o.Level = l
			if s, err := Compile(pattern, o); err == nil {
				out = append(out, s)
			}
		}
		return out
	})
	return m, nil
}

// setPieces computes the key of the pattern. Words that a language rule can
// spell another way become pieces with several keys.
func (m *Matcher) setPieces(lang *compiledLang) {
	key := func(s []byte) string {
		var out []byte
		for i := 0; i < len(s); {
			e := clusterEnd(s, i, m.k.skip)
			out = m.k.append(out, s[i:e])
			i = e
		}
		return string(out)
	}
	plain := func(s []byte) {
		k := key(s)
		if k == "" {
			return
		}
		if n := len(m.pieces); n > 0 && len(m.pieces[n-1]) == 1 {
			m.pieces[n-1][0] += k
			return
		}
		m.pieces = append(m.pieces, piece{k})
	}
	p := m.pattern
	if lang == nil || len(lang.variants) == 0 {
		plain(p)
		return
	}
	p = m.k.spelling(p)
	start := 0
	for i := 0; i < len(p); {
		j := i
		for j < len(p) && letterAt(p, j) {
			j = clusterEnd(p, j, m.k.skip)
		}
		if j == i {
			i = clusterEnd(p, i, m.k.skip)
			continue
		}
		opts := piece{key(p[i:j])}
		word := string(p[i:j])
		for _, f := range lang.variants {
			for _, v := range f(word) {
				if k := key([]byte(v)); k != "" && !contains(opts, k) {
					opts = append(opts, k)
				}
			}
		}
		if len(opts) > 1 {
			plain(p[start:i])
			m.pieces = append(m.pieces, opts)
			start = j
		}
		i = j
	}
	plain(p[start:])
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func rune0(b []byte) rune {
	r, n := utf8.DecodeRune(b)
	if r == utf8.RuneError && n == 1 {
		return -1
	}
	return r
}

// setFirst marks the first bytes of every code point whose key can begin a
// match for key. It may mark too many bytes but never too few.
func (m *Matcher) setFirst(base rune, each func(func(rune, []byte)), loose bool, key []byte) {
	m.first[key[0]] = true
	if m.opt.IgnoreCase && key[0] >= 'a' && key[0] <= 'z' {
		m.first[key[0]-('a'-'A')] = true
	}
	var enc [utf8.UTFMax]byte
	each(func(r rune, k []byte) {
		if len(k) == 0 {
			return
		}
		if bytes.HasPrefix(key, k) || loose && rune0(k) == base {
			utf8.EncodeRune(enc[:], r)
			m.first[enc[0]] = true
		}
	})
}

func (m *Matcher) setFirstBytes() {
	for _, o := range m.pieces[0] {
		key := []byte(o)
		if key[0] == 0xFF { // an invalid byte, see appendKey
			m.first[key[1]] = true
			continue
		}
		base := rune0(key)
		each := func(f func(rune, []byte)) {
			for _, r := range m.k.starts[base] {
				f(r, m.k.changed[r])
			}
		}
		// When a mark follows the first letter, the text may hold it in
		// another order, so any character with the same base can start.
		_, n := utf8.DecodeRune(key)
		loose := n < len(key) && isExtend(rune0(key[n:]))
		m.setFirst(base, each, loose, key)
		if base >= 0x1100 && base <= 0x1112 {
			for b := 0xEA; b <= 0xED; b++ {
				m.first[b] = true
			}
		}
	}
}

// setAnchor picks the longest run of ASCII in the pattern that has only one
// possible byte form. K, ; and ` are left out because Unicode has a second code
// point that is canonically equal to each of them.
func (m *Matcher) setAnchor() {
	if m.opt.Level != Equivalent || m.opt.IgnoreInvisible || m.opt.IgnoreJoiners || len(m.opt.Languages) > 0 {
		return
	}
	key := m.pieces[0][0]
	for i := 0; i < len(key); {
		j := i
		for j < len(key) {
			c := key[j]
			if c >= utf8.RuneSelf || c == 'K' || c == ';' || c == '`' || m.opt.IgnoreCase && c >= 'a' && c <= 'z' {
				break
			}
			j++
		}
		e := j
		if e > i && j < len(key) && key[j] >= utf8.RuneSelf && isExtend(rune0([]byte(key[j:]))) {
			e-- // the last letter carries a mark and may be composed
		}
		if e-i >= 2 && e-i > len(m.anchor) {
			m.anchor = []byte(key[i:e])
		}
		i = j + 1
	}
}

// Next returns the first match that starts at or after from. from must be 0, the
// end of an earlier match or the start of a line. Text may hold many lines; no
// match crosses a line feed. To visit many matches use a Scanner or FindAll,
// which do not look for the same line end again and again.
func (m *Matcher) Next(text []byte, from int) (Match, bool) {
	return m.Scan(text).Next(from)
}

// FindAll returns every match, left to right, without overlaps.
func (m *Matcher) FindAll(text []byte) []Match {
	var out []Match
	s := m.Scan(text)
	for p := 0; ; {
		x, ok := s.Next(p)
		if !ok {
			return out
		}
		out = append(out, x)
		p = x.End
	}
}

// Scanner finds the matches in one text. Use it from one goroutine.
type Scanner struct {
	m      *Matcher
	text   []byte
	anchor int // position of the next anchor, valid while not behind
	stop   int // end of the line the anchor is on
}

// Scan returns a Scanner for text.
func (m *Matcher) Scan(text []byte) *Scanner {
	return &Scanner{m: m, text: text, anchor: -1, stop: -1}
}

// Next is like Matcher.Next. from must not be smaller than in the call before.
func (s *Scanner) Next(from int) (Match, bool) {
	m, text := s.m, s.text
	p := from
	for p < len(text) {
		stop := len(text)
		if m.anchor != nil {
			if s.anchor < p {
				i := bytes.Index(text[p:], m.anchor)
				if i < 0 {
					return Match{}, false
				}
				s.anchor = p + i
			}
			if m.opt.Level <= Exact {
				p = s.anchor
				if e := p + len(m.pattern); m.boundary(text, p, e) {
					return Match{p, e, Exact}, true
				}
				p++
				continue
			}
			// The match, if any, is on the anchor's line.
			if s.stop < s.anchor {
				if j := bytes.LastIndexByte(text[p:s.anchor], '\n'); j >= 0 {
					p += j + 1
				}
				s.stop = len(text)
				if j := bytes.IndexByte(text[s.anchor:], '\n'); j >= 0 {
					s.stop = s.anchor + j
				}
			}
			stop = s.stop
		}
		for ; p < stop; p++ {
			if !m.first[text[p]] {
				continue
			}
			if e, ok := m.matchAt(text, p); ok && m.boundary(text, p, e) {
				return Match{p, e, m.classify(text, p, e)}, true
			}
		}
	}
	return Match{}, false
}

func (m *Matcher) matchAt(text []byte, p int) (int, bool) {
	if m.opt.Level <= Exact {
		return m.matchFolded(text, p)
	}
	// Marks belong to the character in front of them. Finding that out here
	// keeps long runs of marks cheap.
	if text[p] >= 0xCC && attached(text, p, m.k.skip) {
		return 0, false
	}
	return m.matchPieces(text, p, 0, true)
}

func (m *Matcher) matchPieces(text []byte, p, i int, start bool) (int, bool) {
	if i == len(m.pieces) {
		return p, true
	}
	for _, key := range m.pieces[i] {
		if e, ok := m.matchKey(text, p, key, start); ok {
			if e, ok = m.matchPieces(text, e, i+1, false); ok {
				return e, true
			}
		}
	}
	return 0, false
}

// matchKey consumes whole characters of text while their keys spell key.
// Characters with an empty key are skipped, but not at the start of a match.
func (m *Matcher) matchKey(text []byte, p int, key string, start bool) (int, bool) {
	var buf [64]byte
	for len(key) > 0 {
		if p >= len(text) {
			return 0, false
		}
		c := text[p]
		if m.k.skip != nil && c >= 0xC2 {
			if r, n := utf8.DecodeRune(text[p:]); m.k.skip[r] {
				if start {
					return 0, false
				}
				p += n
				continue
			}
		}
		e := clusterEnd(text, p, m.k.skip)
		if e == p+1 && c < utf8.RuneSelf {
			if m.opt.IgnoreCase {
				c = lowerASCII(c)
			}
			if key[0] != c || c == '\n' {
				return 0, false
			}
			key = key[1:]
			p, start = e, false
			continue
		}
		r, n := utf8.DecodeRune(text[p:])
		var k []byte
		if p+n == e {
			// Compare the leading consonant first: decomposing is slow.
			// U+1100 to U+1112 are the bytes E1 84 80 to E1 84 92.
			if isHangulSyllable(r) && (len(key) < 3 || key[2] != 0x80+byte((r-0xAC00)/588)) {
				return 0, false
			}
			k = m.k.one(r, text[p:e])
		} else {
			if r < utf8.RuneSelf && lowerASCII(c) != lowerASCII(key[0]) {
				return 0, false
			}
			k = m.k.append(buf[:0], text[p:e])
		}
		if len(k) > len(key) || key[:len(k)] != string(k) || len(k) == 0 && start {
			return 0, false
		}
		key = key[len(k):]
		p, start = e, false
	}
	return p, true
}

// matchFolded matches at Exact with IgnoreCase. It folds as exactFold does.
func (m *Matcher) matchFolded(text []byte, p int) (int, bool) {
	rest := m.folded
	folds := fullFolds()
	iotas := 0
	take := func(s string) bool {
		if len(s) > len(rest) || string(rest[:len(s)]) != s {
			return false
		}
		rest = rest[len(s):]
		return true
	}
	flush := func() bool {
		for ; iotas > 0; iotas-- {
			if !take("ι") {
				return false
			}
		}
		return true
	}
	for len(rest) > 0 {
		if p >= len(text) {
			break
		}
		if c := text[p]; c < utf8.RuneSelf {
			if iotas > 0 {
				if !flush() {
					return 0, false
				}
				continue
			}
			if rest[0] != lowerASCII(c) {
				return 0, false
			}
			rest = rest[1:]
			p++
			continue
		}
		r, n := utf8.DecodeRune(text[p:])
		if iotas > 0 && (combiningClass(r) == 0 || r == utf8.RuneError) {
			if !flush() {
				return 0, false
			}
			continue
		}
		f, folded := folds[r]
		ok := false
		switch {
		case r == 0x0345:
			iotas++
			ok = true
		case hasIotaSubscript(r):
			iotas++
			ok = take(strings.TrimSuffix(f, "ι"))
		case folded:
			ok = take(f)
		default:
			ok = bytes.HasPrefix(rest, text[p:p+n])
			if ok {
				rest = rest[n:]
			}
		}
		if !ok {
			return 0, false
		}
		p += n
	}
	if !flush() || len(rest) > 0 {
		return 0, false
	}
	return p, true
}

// boundary checks that [s, e) cuts the text between whole characters and, with
// Word, that no word character touches it. An exact pattern that itself starts
// with a mark may start inside a character.
func (m *Matcher) boundary(text []byte, s, e int) bool {
	var skip ignorable
	if m.k != nil {
		skip = m.k.skip
	}
	if insideRune(text, s) || insideRune(text, e) || attached(text, e, skip) {
		return false
	}
	if attached(text, s, skip) && !isExtend(rune0(m.pattern)) {
		return false
	}
	return !m.opt.Word || !wordBefore(text, s, skip) && !wordAfter(text, e, skip)
}

func (m *Matcher) classify(text []byte, s, e int) Level {
	if m.opt.Level <= Exact {
		return Exact
	}
	if m.opt.IgnoreCase {
		if bytes.Equal(exactFold(text[s:e]), exactFold(m.pattern)) {
			return Exact
		}
	} else if bytes.Equal(text[s:e], m.pattern) {
		return Exact
	}
	if m.opt.Level == Equivalent {
		return Equivalent
	}
	for _, x := range m.stricter() {
		if end, ok := x.matchAt(text[:e], s); ok && end == e {
			return x.opt.Level
		}
	}
	return m.opt.Level
}
