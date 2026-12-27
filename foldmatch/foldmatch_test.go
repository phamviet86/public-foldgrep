package foldmatch

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func must(t testing.TB, pattern string, opt Options) *Matcher {
	t.Helper()
	m, err := Compile(pattern, opt)
	if err != nil {
		t.Fatalf("Compile(%+q, %+v): %v", pattern, opt, err)
	}
	return m
}

func found(t testing.TB, pattern, text string, opt Options) []string {
	t.Helper()
	var out []string
	for _, x := range must(t, pattern, opt).FindAll([]byte(text)) {
		out = append(out, text[x.Start:x.End])
	}
	return out
}

func codePoints(t *testing.T, field string) string {
	var sb strings.Builder
	for _, h := range strings.Fields(field) {
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		sb.WriteRune(rune(n))
	}
	return sb.String()
}

// TestNormalizationConformance checks the matcher against the official Unicode
// test file. The columns are source, NFC, NFD, NFKC and NFKD of one string.
// Columns 1-3 are canonically equivalent, so are 4-5, and all five are
// compatibility equivalent. Every such pair must match, over exactly the bytes
// of the text, and pairs that are not canonically equivalent must not match at
// the default level.
func TestNormalizationConformance(t *testing.T) {
	if UnicodeVersion != "15.0.0" {
		t.Skipf("test file is for Unicode 15.0.0, this build uses %s", UnicodeVersion)
	}
	f, err := os.Open("testdata/NormalizationTest-15.0.0.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(z)
	rows, checks := 0, 0
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if strings.TrimSpace(line) == "" || line[0] == '@' {
			continue
		}
		cols := strings.Split(line, ";")
		var c [5]string
		for i := range c {
			// A base letter in front, because a pattern may not start with a mark.
			c[i] = "q" + codePoints(t, cols[i])
		}
		rows++
		for _, level := range []Level{Equivalent, Compat} {
			for i := range c {
				m := must(t, c[i], Options{Level: level})
				for j := range c {
					want := level == Compat || norm.NFD.String(c[i]) == norm.NFD.String(c[j])
					if !want && strings.HasPrefix(norm.NFD.String(c[j]), norm.NFD.String(c[i])) {
						continue // a shorter text can be found inside a longer one
					}
					text := "x " + c[j] + "!"
					got := m.FindAll([]byte(text))
					ok := len(got) == 1 && got[0].Start == 2 && got[0].End == len(text)-1
					if ok != want {
						t.Fatalf("level %v, pattern %+q, text %+q: got %v, want match %v (row %s)", level, c[i], text, got, want, line)
					}
					checks++
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if rows < 18000 {
		t.Fatalf("only %d rows read", rows)
	}
	t.Logf("%d rows, %d checks", rows, checks)
}

func TestScripts(t *testing.T) {
	eq, co, na := Options{Level: Equivalent}, Options{Level: Compat}, Options{Level: NoAccent}
	fold := func(o Options) Options { o.IgnoreCase = true; return o }
	lang := func(o Options, l string) Options { o.Languages = []string{l}; return o }
	inv := func(o Options) Options { o.IgnoreInvisible = true; return o }
	tests := []struct {
		name, pattern, text string
		opt                 Options
		want                int
	}{
		{"Latin NFD text", "café", "cafe\u0301", eq, 1},
		{"Latin NFC text", "cafe\u0301", "caf\u00e9", eq, 1},
		{"Latin accents differ", "café", "cafe cafè", eq, 0},
		{"Latin plain does not match accented", "cafe", "caf\u00e9 cafe\u0301 cafe", eq, 1},
		{"Latin mark order", "o\u0323\u0302", "o\u0302\u0323 \u1ed9 \u1ecd\u0302 \u00f4\u0323", eq, 4},
		{"Latin mark order that matters", "e\u0302\u0301", "e\u0301\u0302", eq, 0},
		{"Latin exact", "caf\u00e9", "caf\u00e9 cafe\u0301", Options{}, 1},
		{"Angstrom sign", "\u00c5", "\u212b A\u030a \u00c5", eq, 3},
		{"Kelvin sign", "K", "\u212a K", eq, 2},
		{"Ligature not equivalent", "file", "\ufb01le", eq, 0},
		{"Ligature", "file", "\ufb01le", co, 1},
		{"Ligature in the pattern", "\ufb01le", "file", co, 1},
		{"No match inside a ligature", "f", "\ufb01", co, 0},
		{"Full width", "Go 1", "\uff27\uff4f\u3000\uff11", co, 1},
		{"Superscript", "m2", "m\u00b2", co, 1},
		{"Superscript stays distinct", "m2", "m\u00b2", eq, 0},
		{"No accent", "resume", "résumé re\u0301sume\u0301 resume", na, 3},
		{"No accent, accented pattern", "résumé", "resume", na, 1},
		{"Letter rules", "Lodz smorrebrod strasse", "Łódź smørrebrød straße", na, 1},
		{"Letter rules, ae and oe", "aether oeuvre", "æther œuvre", na, 1},
		{"Letter rules, d", "da nang", "đà nẵng", na, 1},
		{"German eszett, exact -i", "STRASSE", "straße strasse", fold(Options{}), 2},
		{"German eszett", "straße", "STRASSE Straße STRA\u1e9eE", fold(eq), 3},
		{"Turkish dotless i is not merged", "ISIK", "ışık", fold(eq), 0},
		{"Turkish dotted capital folds to i and a dot", "i\u0307stanbul", "\u0130stanbul", fold(eq), 1},
		{"Turkish no accent", "isik istanbul", "ışık İstanbul", fold(na), 1},
		{"Greek tonos", "Αθήνα", "Αθη\u0301να", eq, 1},
		{"Greek oxia and tonos", "\u03ac", "\u1f71", eq, 1},
		{"Greek final sigma", "ΟΔΟΣ", "οδος οδοσ", fold(eq), 2},
		{"Greek no accent", "αθηνα", "Αθήνα", fold(na), 1},
		{"Greek iota subscript", "ᾳ", "\u03b1\u0345", eq, 1},
		{"Cyrillic short i", "Чайковский", "Чаи\u0306ковскии\u0306", eq, 1},
		{"Cyrillic yo", "ёлка", "е\u0308лка", eq, 1},
		{"Cyrillic yo is not ye", "елка", "ёлка", eq, 0},
		{"Cyrillic no accent", "елка", "ёлка", na, 1},
		{"Cyrillic case", "МОСКВА", "Москва", fold(eq), 1},
		{"Hangul jamo text", "한글", "\u1112\u1161\u11ab\u1100\u1173\u11af", eq, 1},
		{"Hangul jamo pattern", "\u1112\u1161\u11ab\u1100\u1173\u11af", "한글", eq, 1},
		{"Hangul no match inside a syllable", "하", "한 \u1112\u1161\u11ab 하", eq, 1},
		{"Kana voicing mark", "が", "か\u3099", eq, 1},
		{"Kana voicing is not an accent", "か", "が か\u3099", na, 0},
		{"Kana half width", "ガイド", "\uff76\uff9e\uff72\uff84\uff9e", co, 1},
		{"Kana hiragana is not katakana", "か", "カ", na, 0},
		{"Han compatibility ideograph", "豈", "\uf900", eq, 1},
		{"Arabic composed alef", "\u0623", "\u0627\u0654", eq, 1},
		{"Arabic mark order", "\u0628\u064e\u0651", "\u0628\u0651\u064e", eq, 1},
		{"Arabic presentation form", "\u0628", "\ufe91", co, 1},
		{"Arabic vowels without rules", "كتب", "كَتَبَ", eq, 0},
		{"Arabic vowels", "كتب", "كَتَبَ", lang(eq, "ar"), 1},
		{"Arabic tatweel", "كتاب", "كتـــاب", lang(eq, "ar"), 1},
		{"Arabic alef forms", "احمد", "أحمد إحمد آحمد ٱحمد", lang(eq, "ar"), 4},
		{"Arabic hamza on waw stays", "سوال", "سؤال", lang(eq, "ar"), 0},
		{"Hebrew presentation form", "\u05e9\u05c1", "\ufb2a", eq, 1},
		{"Hebrew niqqud without rules", "שלום", "שָׁלוֹם", eq, 0},
		{"Hebrew niqqud", "שלום", "שָׁלוֹם", lang(eq, "he"), 1},
		{"Devanagari nukta", "\u0958", "\u0915\u093c", eq, 1},
		{"Devanagari vowels are not accents", "क", "कि की", na, 0},
		{"Devanagari word", "हिन्दी", "यह हिन्दी है", eq, 1},
		{"Thai word", "ภาษาไทย", "ภาษาไทยง่าย", eq, 1},
		{"Thai tone marks are not accents", "มา", "ม้า", na, 0},
		{"Thai sara am", "น้ำ", "น้\u0e4d\u0e32", co, 1},
		{"Soft hyphen kept", "typography", "typo\u00adgraphy", eq, 0},
		{"Soft hyphen", "typography", "typo\u00adgraphy", inv(eq), 1},
		{"Zero-width space and BOM", "foobar", "foo\u200bbar foo\ufeffbar", inv(eq), 2},
		{"No-break space", "10 km", "10\u00a0km 10\u202fkm", inv(eq), 2},
		{"Soft hyphen in the pattern", "typo\u00adgraphy", "typography", inv(eq), 1},
		{"Emoji variation selector", "\u2764", "\u2764\ufe0f", inv(eq), 1},
		{"ZWNJ kept", "\u0645\u06cc\u062e\u0648\u0627\u0647\u0645", "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", inv(eq), 0},
		{"ZWNJ on request", "\u0645\u06cc\u062e\u0648\u0627\u0647\u0645", "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", Options{Level: Equivalent, IgnoreJoiners: true}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := found(t, tt.pattern, tt.text, tt.opt); len(got) != tt.want {
				t.Errorf("%+q in %+q: got %+q, want %d matches", tt.pattern, tt.text, got, tt.want)
			}
		})
	}
}

func TestLevelsAndOffsets(t *testing.T) {
	text := "caf\u00e9 cafe\u0301 \uff43\uff41\uff46\uff45\u0301 cafe"
	got := must(t, "caf\u00e9", Options{Level: NoAccent}).FindAll([]byte(text))
	want := []Match{{0, 5, Exact}, {6, 12, Equivalent}, {13, 27, Compat}, {28, 32, NoAccent}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWord(t *testing.T) {
	tests := []struct {
		pattern, text string
		want          int
	}{
		{"cafe", "cafe\u0301 cafes cafe", 1},
		{"tat", "e\u0301tat tat état _tat tat1 (tat)", 2},
		{"é", "e\u0301a a\u0301e\u0301 e\u0301", 1},
		{"한", "한글 한", 1},
		{"foo bar", "foo bar foo barn", 1},
		{"-x", "a -x --x", 2},
	}
	for _, tt := range tests {
		if got := found(t, tt.pattern, tt.text, Options{Level: Equivalent, Word: true}); len(got) != tt.want {
			t.Errorf("-w %+q in %+q: got %+q, want %d", tt.pattern, tt.text, got, tt.want)
		}
	}
}

func TestInvalidUTF8(t *testing.T) {
	text := "\xff caf\xe9 caf\u00e9 \xfe\u0301abc"
	if got := found(t, "caf\u00e9", text, Options{Level: Equivalent}); len(got) != 1 {
		t.Errorf("got %+q", got)
	}
	for _, opt := range []Options{{}, {IgnoreCase: true}, {Level: Equivalent}, {Level: NoAccent, IgnoreCase: true}} {
		if got := found(t, "caf\xe9", text, opt); len(got) != 1 {
			t.Errorf("%+v: got %+q", opt, got)
		}
		if got := found(t, "abc", text, opt); len(got) != 1 {
			t.Errorf("%+v: got %+q", opt, got)
		}
		if got := found(t, "\ufffd", text, opt); len(got) != 0 {
			t.Errorf("%+v: U+FFFD matched an invalid byte: %+q", opt, got)
		}
	}
}

func TestRefusedPatterns(t *testing.T) {
	for _, tt := range []struct {
		pattern string
		opt     Options
		err     error
	}{
		{"", Options{}, ErrEmpty},
		{"a\nb", Options{}, ErrNewline},
		{"\u0301", Options{Level: Equivalent}, ErrMark},
		{"\u00ad", Options{Level: Equivalent, IgnoreInvisible: true}, ErrNothing},
		{"a", Options{IgnoreInvisible: true}, ErrExact},
	} {
		if _, err := Compile(tt.pattern, tt.opt); err != tt.err {
			t.Errorf("Compile(%+q): %v, want %v", tt.pattern, err, tt.err)
		}
	}
	if _, err := Compile("a", Options{Level: Equivalent, Languages: []string{"xx"}}); err == nil {
		t.Error("unknown language accepted")
	}
	if got := found(t, "\u0301", "e\u0301 a", Options{}); len(got) != 1 {
		t.Errorf("exact search for a mark: %+q", got)
	}
}

// Vietnamese: build every spelling of syllables from a table of onsets, rhymes
// and tones, and require that all spellings of one syllable find each other.
func TestVietnameseSpellings(t *testing.T) {
	onsets := []string{"", "b", "ch", "đ", "g", "h", "kh", "l", "ng", "nh", "t", "th", "x"}
	open := []string{"oa", "oe", "uy"}
	closed := []string{"oan", "oang", "oat", "oai", "oet", "uyt", "uynh", "uyên", "uya"}
	tones := []string{"", "\u0300", "\u0301", "\u0303", "\u0309", "\u0323"}
	type syllable struct {
		name  string
		forms []string
	}
	unicodeForms := func(s string) []string {
		out := []string{norm.NFC.String(s)}
		if d := norm.NFD.String(s); d != out[0] {
			out = append(out, d)
		}
		// Letters composed, tone separate, as Windows code page 1258 text converts.
		var sb strings.Builder
		for _, r := range norm.NFC.String(s) {
			d := []rune(norm.NFD.String(string(r)))
			tone := ""
			rest := ""
			for _, x := range d {
				if isTone(x) {
					tone = string(x)
				} else {
					rest += string(x)
				}
			}
			sb.WriteString(norm.NFC.String(rest) + tone)
		}
		if x := sb.String(); !contains(out, x) {
			out = append(out, x)
		}
		return out
	}
	var all []syllable
	for _, o := range onsets {
		for _, tone := range tones {
			for _, r := range open {
				s := syllable{name: o + r + tone}
				s.forms = unicodeForms(o + r[:1] + tone + r[1:])
				if tone != "" {
					s.forms = append(s.forms, unicodeForms(o+r+tone)...)
				}
				all = append(all, s)
			}
			for _, r := range closed {
				if r == "uyên" {
					all = append(all, syllable{o + "uyên" + tone, unicodeForms(o + "uyê" + tone + "n")})
				} else {
					all = append(all, syllable{o + r + tone, unicodeForms(o + r[:2] + tone + r[2:])})
				}
			}
		}
	}
	for _, tone := range tones {
		all = append(all, syllable{"quy" + tone, unicodeForms("quy" + tone)})
	}
	var text strings.Builder
	owner := map[int]string{}
	for _, s := range all {
		for _, f := range s.forms {
			owner[text.Len()] = s.name
			text.WriteString(f + " ")
		}
	}
	b := []byte(text.String())
	for _, s := range all {
		for _, f := range s.forms {
			got := must(t, f, Options{Level: Equivalent, Word: true, Languages: []string{"vi"}}).FindAll(b)
			if len(got) != len(s.forms) {
				t.Fatalf("%+q (%s): %d matches, want %d", f, s.name, len(got), len(s.forms))
			}
			for _, x := range got {
				if owner[x.Start] != s.name {
					t.Fatalf("%+q (%s) found %s", f, s.name, owner[x.Start])
				}
				if !contains(s.forms, string(b[x.Start:x.End])) {
					t.Fatalf("%+q: offsets point at %+q", f, b[x.Start:x.End])
				}
			}
		}
	}
	t.Logf("%d syllables", len(all))
}

func TestVietnameseCases(t *testing.T) {
	vi := Options{Level: Equivalent, Languages: []string{"vi"}, Word: true}
	for _, tt := range []struct {
		pattern, text string
		want          int
	}{
		{"hòa", "hòa hoà hoa hóa hoá hỏa hoả", 2},
		{"HOÀ BÌNH", "HÒA BÌNH hòa bình", 1},
		{"hoàn", "hòan hoàn", 1}, // "hòan" is a misspelling, not a variant
		{"quý", "qúy quý", 1},    // so is "qúy"
		{"thủy", "thuỷ thủy thuy", 2},
		{"ủy hòa", "uỷ hoà, ủy hoà, uỷ hòa", 3},
		{"lòe", "loè", 1},
		{"thuở", "thủơ", 0},
	} {
		if got := found(t, tt.pattern, tt.text, vi); len(got) != tt.want {
			t.Errorf("%s in %s: got %q, want %d", tt.pattern, tt.text, got, tt.want)
		}
	}
	if got := found(t, "hòa", "hoà", Options{Level: Equivalent}); len(got) != 0 {
		t.Error("tone placement merged without --lang vi")
	}
	// Without Word, both spellings find the same places inside longer words.
	vi.Word = false
	text := "hoàn hòan hoà hòa quý thuý"
	a, b := found(t, "hòa", text, vi), found(t, "hoà", text, vi)
	if fmt.Sprint(a) != fmt.Sprint(b) || len(a) != 4 {
		t.Errorf("%q and %q differ", a, b)
	}
}

// naive is the simple search that the exact level must agree with.
func naive(text, pattern []byte) []Match {
	var out []Match
	for p := 0; ; {
		i := bytes.Index(text[p:], pattern)
		if i < 0 {
			return out
		}
		s, e := p+i, p+i+len(pattern)
		if insideRune(text, s) || insideRune(text, e) || attached(text, e, nil) || attached(text, s, nil) && !isExtend(rune0(pattern)) {
			p = s + 1
			continue
		}
		out = append(out, Match{s, e, Exact})
		p = e
	}
}

func FuzzExact(f *testing.F) {
	f.Add([]byte("caf\u00e9 cafe\u0301\nabc"), []byte("cafe"))
	f.Add([]byte("aaaa\xff\xffa"), []byte("aa"))
	f.Fuzz(func(t *testing.T, text, pattern []byte) {
		m, err := Compile(string(pattern), Options{})
		if err != nil {
			return
		}
		if got, want := m.FindAll(text), naive(text, pattern); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%q in %q: got %v, want %v", pattern, text, got, want)
		}
	})
}

// FuzzLevels checks, for any input: every match lies on character boundaries,
// matches do not overlap, the reported text really is equal to the pattern at
// the reported level, and a looser level finds a match on every line where a
// stricter one does.
func FuzzLevels(f *testing.F) {
	f.Add("caf\u00e9 cafe\u0301", "cafe\u0301", true)
	f.Add("\ufb01 \u1e9e ss \u0130", "ss", true)
	f.Add("한 \u1112\u1161\u11ab", "\u1112\u1161\u11ab", false)
	f.Add("o\u0302\u0323 \u1ed9K", "\u1ed9k", true)
	f.Fuzz(func(t *testing.T, text, pattern string, fold bool) {
		if !utf8.ValidString(pattern) {
			return // only an exact search can find part of a character
		}
		b := []byte(text)
		lines := map[int]bool{}
		for level := Exact; level <= NoAccent; level++ {
			m, err := Compile(pattern, Options{Level: level, IgnoreCase: fold})
			if err != nil {
				return
			}
			now := map[int]bool{}
			end := 0
			for _, x := range m.FindAll(b) {
				if x.Start < end || x.End <= x.Start || x.Level > level {
					t.Fatalf("bad match %v after %d", x, end)
				}
				end = x.End
				if attached(b, x.End, nil) || utf8.ValidString(text) && !utf8.Valid(b[x.Start:x.End]) {
					t.Fatalf("match %v splits a character in %+q", x, text)
				}
				if utf8.ValidString(text) && !fold {
					s := text[x.Start:x.End]
					same := map[Level]bool{
						Exact:      s == pattern,
						Equivalent: norm.NFD.String(s) == norm.NFD.String(pattern),
						Compat:     norm.NFKD.String(s) == norm.NFKD.String(pattern),
						NoAccent:   true,
					}[x.Level]
					if !same {
						t.Fatalf("%+q reported as %v for %+q", s, x.Level, pattern)
					}
				}
				now[bytes.Count(b[:x.Start], []byte("\n"))] = true
			}
			for l := range lines {
				if !now[l] {
					t.Fatalf("level %v loses line %d: %+q in %+q", level, l, pattern, text)
				}
			}
			lines = now
		}
	})
}
