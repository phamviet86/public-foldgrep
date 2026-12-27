package foldmatch

import (
	"bufio"
	"compress/gzip"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// This file holds a second implementation of the matcher. It is slow and
// follows the definitions in the Unicode Standard (sections 3.7, 3.11, 3.12 and
// 3.13) step by step on whole strings. Its data comes from the Unicode Character
// Database files in testdata and not from golang.org/x/text; only the script of
// a letter comes from the Go standard library.

type ucd struct {
	canonical, compat map[rune][]rune
	ccc               map[rune]int
	mark              map[rune]bool
	fold              map[rune][]rune
}

func dataLines(t testing.TB, name string) [][]string {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	sc := bufio.NewScanner(z)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, ";")
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		out = append(out, f)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func hexRunes(t testing.TB, s string) []rune {
	var out []rune
	for _, h := range strings.Fields(s) {
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, rune(n))
	}
	return out
}

func loadUCD(t testing.TB) *ucd {
	u := &ucd{map[rune][]rune{}, map[rune][]rune{}, map[rune]int{}, map[rune]bool{}, map[rune][]rune{}}
	rangeStart := rune(0)
	for _, f := range dataLines(t, "UnicodeData-15.0.0.txt.gz") {
		r := hexRunes(t, f[0])[0]
		if strings.HasSuffix(f[1], ", First>") {
			rangeStart = r
		}
		if strings.HasSuffix(f[1], ", Last>") && (f[2][0] == 'M' || f[3] != "0") {
			t.Fatalf("range %x-%x needs handling", rangeStart, r)
		}
		if f[2][0] == 'M' {
			u.mark[r] = true
		}
		if n, _ := strconv.Atoi(f[3]); n != 0 {
			u.ccc[r] = n
		}
		if d := f[5]; d != "" {
			if d[0] == '<' {
				u.compat[r] = hexRunes(t, d[strings.Index(d, ">")+1:])
			} else {
				u.canonical[r] = hexRunes(t, d)
			}
		}
	}
	for _, f := range dataLines(t, "CaseFolding-15.0.0.txt.gz") {
		if f[1] == "C" || f[1] == "F" {
			u.fold[hexRunes(t, f[0])[0]] = hexRunes(t, f[2])
		}
	}
	return u
}

// decomposeOne is the full decomposition of one code point (D65, D68), with
// Hangul syllables decomposed arithmetically.
func (u *ucd) decomposeOne(r rune, compat bool) []rune {
	if s := int(r) - 0xAC00; s >= 0 && s < 11172 {
		out := []rune{rune(0x1100 + s/588), rune(0x1161 + s%588/28)}
		if s%28 != 0 {
			out = append(out, rune(0x11A7+s%28))
		}
		return out
	}
	d, ok := u.canonical[r]
	if !ok && compat {
		d, ok = u.compat[r]
	}
	if !ok {
		return []rune{r}
	}
	var out []rune
	for _, x := range d {
		out = append(out, u.decomposeOne(x, compat)...)
	}
	return out
}

// normalize is NFD or NFKD: decompose, then exchange neighbours until every run
// is in canonical order (D108, D109).
func (u *ucd) normalize(rs []rune, compat bool) []rune {
	var out []rune
	for _, r := range rs {
		out = append(out, u.decomposeOne(r, compat)...)
	}
	for swapped := true; swapped; {
		swapped = false
		for i := 1; i < len(out); i++ {
			if a, b := u.ccc[out[i-1]], u.ccc[out[i]]; a > b && b > 0 {
				out[i-1], out[i] = out[i], out[i-1]
				swapped = true
			}
		}
	}
	return out
}

func (u *ucd) foldCase(rs []rune) []rune {
	var out []rune
	for _, r := range rs {
		if f, ok := u.fold[r]; ok {
			out = append(out, f...)
		} else {
			out = append(out, r)
		}
	}
	return out
}

// extends is the documented rule for what continues a character.
func (u *ucd) extends(r rune) bool {
	return u.mark[r] || r >= 0x1160 && r <= 0x11FF || r >= 0xD7B0 && r <= 0xD7FB || r == 0xFF9E || r == 0xFF9F
}

// ignored reports whether the search ignores r, or everything r decomposes to.
func (u *ucd) ignored(r rune, opt Options) bool {
	if opt.Level == Exact {
		return false
	}
	for _, d := range u.decomposeOne(r, true) {
		if !u.listed(d, opt) {
			return false
		}
	}
	return true
}

func (u *ucd) listed(r rune, opt Options) bool {
	if opt.IgnoreInvisible && slices.Contains([]rune{0xAD, 0x200B, 0x2060, 0xFE0E, 0xFE0F, 0xFEFF}, r) {
		return true
	}
	if opt.IgnoreJoiners && (r == 0x200C || r == 0x200D) {
		return true
	}
	for _, l := range languages {
		if slices.Contains(opt.Languages, l.Code) && slices.Contains(l.Drop, r) {
			return true
		}
	}
	return false
}

func (u *ucd) without(rs []rune, opt Options) []rune {
	var out []rune
	for _, r := range rs {
		if !u.ignored(r, opt) {
			out = append(out, r)
		}
	}
	return out
}

// key reduces a whole string so that two strings match at opt.Level exactly
// when their keys are equal.
func (u *ucd) key(rs []rune, opt Options) string {
	if opt.Level == Exact {
		if !opt.IgnoreCase {
			return string(rs)
		}
		// Fold code point by code point, with the iota of an iota subscript
		// behind the other marks of its letter.
		var out []rune
		iotas := 0
		for i := 0; i <= len(rs); i++ {
			if i == len(rs) || u.ccc[rs[i]] == 0 {
				for ; iotas > 0; iotas-- {
					out = append(out, 'ι')
				}
				if i == len(rs) {
					break
				}
			}
			d := u.normalize(rs[i:i+1], false)
			f := u.foldCase(rs[i : i+1])
			if d[len(d)-1] == 0x345 {
				iotas++
				f = f[:len(f)-1]
			}
			out = append(out, f...)
		}
		return string(out)
	}
	compat := opt.Level >= Compat
	s := u.without(rs, opt)
	if opt.IgnoreInvisible {
		s = slices.Clone(s)
		for i, r := range s {
			if r == 0xA0 || r == 0x202F {
				s[i] = ' '
			}
		}
	}
	if opt.IgnoreCase {
		// The first step of D146. It is needed at every level here, because
		// folding turns the mark U+0345 into a letter.
		s = u.foldCase(u.normalize(s, false))
	}
	// A presentation form can decompose to ignored code points.
	var parts []rune
	for _, r := range s {
		parts = append(parts, u.decomposeOne(r, compat)...)
	}
	s = u.normalize(u.without(parts, opt), compat)
	if slices.Contains(opt.Languages, "ar") {
		var out []rune
		base := rune(0)
		for _, r := range s {
			if r == 0x671 {
				r = 0x627
			}
			if base == 0x627 && r >= 0x653 && r <= 0x655 {
				continue
			}
			if !u.mark[r] {
				base = r
			}
			out = append(out, r)
		}
		s = out
	}
	if opt.Level == NoAccent {
		var out []rune
		plain := false
		for _, r := range s {
			if !u.mark[r] {
				plain = unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic)
			} else if plain && r != 0x3099 && r != 0x309A &&
				unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic, unicode.Inherited) {
				continue
			}
			if l, ok := letterRules[r]; ok {
				out = append(out, []rune(l)...)
			} else {
				out = append(out, r)
			}
		}
		s = out
	}
	if opt.IgnoreCase {
		s = u.normalize(u.foldCase(s), compat)
	}
	return string(s)
}

// spans returns every place where the pattern matches: from the start of a
// character to the end of one, with nothing at either end that the match does
// not need, such as an ignored code point.
func (u *ucd) spans(text, pattern string, opt Options) map[[2]int]bool {
	want := map[string]bool{u.key([]rune(pattern), opt): true}
	if slices.Contains(opt.Languages, "vi") {
		// Spell every word of the pattern both ways.
		forms := []string{""}
		word := ""
		flush := func() {
			alts := append([]string{word}, vietnameseTone(string(u.normalize([]rune(word), false)))...)
			var next []string
			for _, f := range forms {
				for _, a := range alts {
					next = append(next, f+a)
				}
			}
			forms, word = next, ""
		}
		inWord := false
		spelled := u.without([]rune(pattern), opt)
		if opt.IgnoreCase {
			spelled = u.foldCase(u.normalize(spelled, false)) // as in key
		}
		spelled = u.normalize(spelled, opt.Level >= Compat)
		for _, r := range u.without(spelled, opt) {
			if u.extends(r) {
				word += string(r)
				continue
			}
			if l := unicode.IsLetter(r); !l || !inWord {
				flush()
				inWord = l
			}
			word += string(r)
		}
		flush()
		for _, f := range forms {
			want[u.key([]rune(f), opt)] = true
		}
	}
	var at []int
	for i := range text {
		at = append(at, i)
	}
	at = append(at, len(text))
	rs := []rune(text)
	word := func(i, step int) bool {
		for ; i >= 0 && i < len(rs); i += step {
			if u.ignored(rs[i], opt) || step < 0 && u.mark[rs[i]] {
				continue
			}
			return rs[i] == '_' || unicode.IsLetter(rs[i]) || unicode.IsNumber(rs[i])
		}
		return false
	}
	// splits reports whether cutting before rs[i] separates a mark from the
	// character it belongs to, looking through ignored code points.
	splits := func(i int) bool {
		j := i
		for j < len(rs) && u.ignored(rs[j], opt) {
			j++
		}
		if j == len(rs) || !u.extends(rs[j]) {
			return false
		}
		for i--; i >= 0; i-- {
			if !u.ignored(rs[i], opt) {
				return rs[i] != '\n'
			}
		}
		return false
	}
	firstExtends := u.extends([]rune(pattern)[0])
	out := map[[2]int]bool{}
	for s := range rs {
		if u.ignored(rs[s], opt) || splits(s) && !firstExtends {
			continue
		}
		first := s + 1
		for splits(first) {
			first++
		}
		if u.key(rs[s:first], opt) == "" {
			continue
		}
		for e := s + 1; e <= len(rs) && rs[e-1] != '\n'; e++ {
			if u.ignored(rs[e-1], opt) || splits(e) || !want[u.key(rs[s:e], opt)] {
				continue
			}
			if !opt.Word || !word(s-1, -1) && !word(e, 1) {
				out[[2]int{at[s], at[e]}] = true
			}
			break
		}
	}
	return out
}

var alphabets = []string{
	"aAàéÉeE\u0301\u0300\u0323\u0302\u0327\u034F",
	"αΑιΙάίᾳᾴᾼᾷῼσςΣ\u0345\u0301\u0342\u0313\u0323",
	"aеёйЙиИ\u0306\u0308\u0483ßẞsSſKk\u212AåÅ\u212Bıİi\u0307IøØæÆđĐþ",
	"가각갂ㄱㅏ각\u11A8a\uFFA1\uFFC2한ᄒ",
	"かがガカｶﾞﾟ\u3099\u309Aaｱ",
	"با\u0640\u064E\u0651\u0653\u0654\u0655أإآٱؤ\uFE71\uFCF2\uFC5E ",
	"ש\u05C1\u05B8\u05BC\uFB2A\uFB49ל",
	"क\u093C\u093Fकि\u0958\u094D\u200Dष\u200C",
	"ก\u0E33\u0E4D\u0E32\u0E48\u0E34",
	"a \u00A0\u202F\u00AD\u200B\u2060\uFEFF\uFE0F\u200C\u200D\u0301\u0323_1",
	"ﬁfiﬀﬆ²2½⁄1㎏ｋkｇǅǆ㋀…",
	"hoaòàóáHÒÀuyúýqtn ",
	"hoòàuúýqy\u200B\u200D\u0300\u0301ｈｏａ",
	"\n a-_",
}

var checks = flag.Int("reference-checks", 30000, "random texts to compare with the reference")

// TestAgainstReference compares the matcher with the reference on random text,
// and checks that each level finds everything the stricter levels find.
func TestAgainstReference(t *testing.T) {
	u := loadUCD(t)
	rnd := rand.New(rand.NewSource(2))
	var assigned []rune
	for r := range u.canonical {
		assigned = append(assigned, r)
	}
	for r := range u.compat {
		assigned = append(assigned, r)
	}
	for r := range u.mark {
		assigned = append(assigned, r)
	}
	for r := range u.fold {
		assigned = append(assigned, r)
	}
	slices.Sort(assigned)
	langs := [][]string{nil, nil, nil, {"ar"}, {"he"}, {"vi"}, {"ar", "he", "vi"}}
	hits := map[Level]int{}
	for n := range *checks {
		alphabet := []rune(alphabets[rnd.Intn(len(alphabets))])
		if rnd.Intn(3) == 0 {
			alphabet = append(slices.Clone(alphabet), []rune(alphabets[rnd.Intn(len(alphabets))])...)
		}
		random := func(k int) []rune {
			var out []rune
			for range k {
				if rnd.Intn(12) == 0 {
					out = append(out, assigned[rnd.Intn(len(assigned))])
				} else {
					out = append(out, alphabet[rnd.Intn(len(alphabet))])
				}
			}
			return out
		}
		text := random(1 + rnd.Intn(9))
		// Most patterns are a part of the text in another spelling.
		pattern := random(1 + rnd.Intn(3))
		if rnd.Intn(5) > 0 {
			i := rnd.Intn(len(text))
			pattern = slices.Clone(text[i : i+1+rnd.Intn(len(text)-i)])
			switch rnd.Intn(5) {
			case 0:
				pattern = u.normalize(pattern, false)
			case 1:
				pattern = u.normalize(pattern, true)
			case 2:
				pattern = u.foldCase(pattern)
			case 3:
				pattern = []rune(u.key(pattern, Options{Level: NoAccent}))
			}
		}
		opt := Options{
			IgnoreCase: rnd.Intn(2) == 0, Word: rnd.Intn(4) == 0,
			IgnoreInvisible: rnd.Intn(3) == 0, IgnoreJoiners: rnd.Intn(3) == 0,
			Languages: langs[rnd.Intn(len(langs))],
		}
		b, p := []byte(string(text)), string(pattern)
		var before map[[2]int]bool
		for level := Exact; level <= NoAccent; level++ {
			opt.Level = level
			o := opt
			if level == Exact {
				o = Options{IgnoreCase: opt.IgnoreCase, Word: opt.Word}
			}
			m, err := Compile(p, o)
			if err != nil {
				continue
			}
			want := u.spans(string(b), p, o)
			got := map[[2]int]bool{}
			for s := range b {
				if e, ok := m.anyMatchAt(b, s); ok && b[s] != '\n' && m.boundary(b, s, e) {
					got[[2]int{s, e}] = true
					if !m.first[b[s]] && m.anchor == nil {
						t.Fatalf("%d: byte %#x starts a match and is not in first\npattern %+q\ntext %+q\n%+v", n, b[s], p, b, o)
					}
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("%d: pattern %+q text %+q\n%+v\ngot  %v\nwant %v", n, p, b, o, got, want)
			}
			// FindAll must take the leftmost ones.
			var list []Match
			for s := 0; s < len(b); s++ {
				for e := s + 1; e <= len(b); e++ {
					if want[[2]int{s, e}] {
						list = append(list, Match{Start: s, End: e})
						s = e - 1
						break
					}
				}
			}
			all := m.FindAll(b)
			ok := len(all) == len(list)
			for i := 0; ok && i < len(all); i++ {
				ok = all[i].Start == list[i].Start && all[i].End == list[i].End && all[i].Level <= level
			}
			if !ok {
				t.Fatalf("%d: FindAll %+q in %+q\n%+v\ngot  %v\nwant %v", n, p, b, o, all, list)
			}
			// Exact takes no ignore flags and no languages, so compare it
			// only without them.
			if level > Exact+1 || !opt.IgnoreInvisible && !opt.IgnoreJoiners && opt.Languages == nil {
				for s := range before {
					// The same place is enough. The bounds can move when a
					// presentation form decomposes to ignored code points.
					found := false
					for g := range got {
						found = found || g[0] < s[1] && s[0] < g[1]
					}
					if !found {
						t.Fatalf("%d: %v loses %v\npattern %+q\ntext %+q\n%+v", n, level, s, p, b, o)
					}
				}
			}
			before = got
			hits[level] += len(got)
		}
	}
	t.Logf("matches compared: %v", hits)
}

// anyMatchAt is matchAt for all levels; Exact without IgnoreCase has a faster
// path that does not use it.
func (m *Matcher) anyMatchAt(text []byte, p int) (int, bool) {
	if m.opt.Level == Exact && !m.opt.IgnoreCase {
		return p + len(m.pattern), strings.HasPrefix(string(text[p:]), string(m.pattern))
	}
	if !utf8.RuneStart(text[p]) {
		return 0, false
	}
	return m.matchAt(text, p)
}

// TestCharacterStarts checks an assumption of the matcher: ordering marks never
// moves anything across the start of a character.
func TestCharacterStarts(t *testing.T) {
	u := loadUCD(t)
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if u.extends(r) != isExtend(r) {
			t.Errorf("%U: isExtend is %v", r, isExtend(r))
		}
		if int(combiningClass(r)) != u.ccc[r] {
			t.Errorf("%U: combining class %d, want %d", r, combiningClass(r), u.ccc[r])
		}
		if !u.extends(r) && u.ccc[u.decomposeOne(r, true)[0]] != 0 {
			t.Errorf("%U starts a character and decomposes to a mark", r)
		}
		if f, ok := fullFolds()[r]; r >= 0x80 && ok != (u.fold[r] != nil) || ok && f != string(u.fold[r]) {
			t.Errorf("%U: folds to %+q, want %+q", r, f, string(u.fold[r]))
		}
	}
}
