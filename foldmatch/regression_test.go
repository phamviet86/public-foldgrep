package foldmatch

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// TestRegressions holds one or more cases for each matching defect of 0.1.0.
func TestRegressions(t *testing.T) {
	grave, dot := "\u0300", "\u0323"
	many := strings.Repeat(grave, 40)
	inv, join := Options{IgnoreInvisible: true}, Options{IgnoreJoiners: true}
	fold := Options{IgnoreCase: true}
	tests := []struct {
		name, pattern, text string
		opt                 Options
		levels              string // the levels that match, by first letter
	}{
		{"more than 30 marks, another order", "a" + dot + many, "a" + many + dot, Options{}, "ecn"},
		{"more than 30 marks, no U+034F made up", "a" + strings.Repeat(grave, 30) + "\u034F" + grave, "a" + strings.Repeat(grave, 31), Options{}, "n"},
		{"a real U+034F counts", "a\u034F\u0301", "a\u0301", Options{}, "n"},

		{"iota subscript, precomposed", "\u1FB4", "\u03AC\u03B9", fold, "xecn"},
		{"iota subscript, letters in the pattern", "\u03B1\u03B9", "\u1FB3", fold, "xecn"},
		{"iota subscript, letters in the text", "\u1FB3", "\u03B1\u03B9", fold, "xecn"},
		{"iota subscript before an accent", "\u1FB3\u0301", "\u03AC\u03B9", fold, "ecn"},
		{"iota subscript without -i", "\u1FB3", "\u03B1\u03B9", Options{}, "n"},

		{"order of marks across a joiner", "a\u0323\u0301", "a\u0301\u200D\u0323", join, "ecn"},
		{"mark behind an ignored code point", "a", "a\u200B\u0301", inv, "n"},
		{"mark behind a code point that counts", "a", "a\u200B\u0301", Options{}, "xecn"},

		{"Hangul vowel after a Latin letter", "a", "a\u1161", Options{}, ""},
		{"voicing mark after a Latin letter", "a", "a\uFF9E", Options{}, ""},
		{"accent after a Latin letter", "a", "a\u0301", Options{}, "n"},

		{"second byte of a letter", "\xa9", "\u00e9", Options{}, ""},
		{"first byte of a letter", "\xc3", "\u00e9", Options{}, ""},
		{"the same byte, alone", "\xa9", "x\xa9y", Options{}, "xecn"},

		{"Cherokee case", "\u13A0", "\uAB70", fold, "xecn"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			for level, letter := range []string{"x", "e", "c", "n"} {
				opt := tt.opt
				opt.Level = Exact + Level(level)
				if opt.Level == Exact {
					opt = Options{IgnoreCase: opt.IgnoreCase}
					opt.Level = Exact
				}
				m, err := Compile(tt.pattern, opt)
				if err != nil {
					t.Fatal(err)
				}
				if len(m.FindAll([]byte(tt.text))) > 0 {
					got += letter
				}
			}
			want := tt.levels
			if tt.name == "mark behind an ignored code point" {
				want = "xn" // Exact ignores nothing, so U+200B ends the character
			}
			if got != want {
				t.Errorf("matching levels %q, want %q", got, want)
			}
		})
	}
}

func TestMarkFirstAfterIgnored(t *testing.T) {
	if _, err := Compile("\u200B\u0301", Options{Level: Equivalent, IgnoreInvisible: true}); err != ErrMark {
		t.Errorf("got %v, want ErrMark", err)
	}
}

// TestSpellingOrder: the iota subscript becomes a letter before compatibility
// decomposition, also when a language rule respells the pattern.
func TestSpellingOrder(t *testing.T) {
	m, err := Compile("\u03a9\u0345\uff9e", Options{Level: Compat, IgnoreCase: true, Languages: []string{"vi"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Next([]byte("\u1ffc\uff9e"), 0); !ok {
		t.Error("no match")
	}
}

func TestVariantsAfterIgnoring(t *testing.T) {
	for _, tt := range []struct {
		pattern, text string
		level         Level
		want          bool
	}{
		{"h\u00f2\u200Ba", "ho\u00e0", Equivalent, true},
		{"q\u200B\u00fay", "qu\u00fd", Equivalent, false},
		{"q\u200B\u00fay", "q\u00fay", Equivalent, true},
		{"\uff48\u00f2\uff41", "ho\u00e0", Compat, true},
		{"\u24d7\u00f2\u24d0", "ho\u00e0", Compat, true}, // circled letters
		{"\u24e0\u00fay", "qu\u00fd", Compat, false},
	} {
		m, err := Compile(tt.pattern, Options{Level: tt.level, IgnoreInvisible: true, Languages: []string{"vi"}})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(m.FindAll([]byte(tt.text))) > 0; got != tt.want {
			t.Errorf("%+q in %+q at %v: %v", tt.pattern, tt.text, tt.level, got)
		}
	}
}

// TestInvalidBytesStayApart compares with a search on lists of code points and
// single invalid bytes, from which the ignored code point is removed.
func TestInvalidBytesStayApart(t *testing.T) {
	split := func(s string) (parts []string, at []int) {
		for i := 0; i < len(s); {
			_, n := utf8.DecodeRuneInString(s[i:])
			if p := s[i : i+n]; p != "\u200B" {
				parts, at = append(parts, p), append(at, i)
			}
			i += n
		}
		return parts, at
	}
	find := func(text, pattern string) int {
		a, at := split(text)
		b, _ := split(pattern)
		for i := 0; i+len(b) <= len(a); i++ {
			if strings.Join(a[i:i+len(b)], "|") == strings.Join(b, "|") {
				return at[i]
			}
		}
		return -1
	}
	rnd := rand.New(rand.NewSource(3))
	parts := []string{"\xc2", "\xa3", "\u00a3", "\u200B", "\xe2", "\x82", "\xac", "\u20ac", "a", "\xff"}
	random := func(n int) string {
		s := ""
		for range n {
			s += parts[rnd.Intn(len(parts))]
		}
		return s
	}
	cases := [][2]string{{"\xc2\u200B\xa3", "\u00a3"}, {"\u00a3", "\xc2\u200B\xa3"}, {"\xc2\u200B\xa3", "\xc2\u200B\u200B\xa3"}}
	for range 50000 {
		cases = append(cases, [2]string{random(1 + rnd.Intn(4)), random(1 + rnd.Intn(8))})
	}
	for i, c := range cases {
		opt := Options{Level: Equivalent + Level(i%3), IgnoreInvisible: true}
		if i%2 == 0 {
			opt.Languages = []string{"vi"}
		}
		m, err := Compile(c[0], opt)
		if err == ErrNothing {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		got := -1
		if x, ok := m.Next([]byte(c[1]), 0); ok {
			got = x.Start
		}
		if want := find(c[1], c[0]); got != want {
			t.Fatalf("%+q in %+q: got %d, want %d", c[0], c[1], got, want)
		}
	}
}

func TestCompose(t *testing.T) {
	// x/text is right for fewer than 30 marks in a row.
	rnd := rand.New(rand.NewSource(4))
	var all []rune
	for _, a := range alphabets {
		all = append(all, []rune(a)...)
	}
	for r := rune(0xA0); r < 0x30000; r++ {
		if norm.NFKD.Properties([]byte(string(r))).Decomposition() != nil {
			all = append(all, r)
		}
	}
	for range 200000 {
		var s []rune
		for range 1 + rnd.Intn(8) {
			if rnd.Intn(2) == 0 {
				s = append(s, all[rnd.Intn(120)])
			} else {
				s = append(s, all[rnd.Intn(len(all))])
			}
		}
		if got, want := Compose(string(s)), norm.NFC.String(string(s)); got != want {
			t.Fatalf("%+q: got %+q, want %+q", string(s), got, want)
		}
	}
	grave := strings.Repeat("\u0300", 40)
	if got, want := Compose("a"+grave+"\u0323"), "\u1ea1"+grave; got != want {
		t.Errorf("long run: %+q", got)
	}
	if got := Compose("e\u0301\xcc\x81\xff"[0:3] + "\xff\u0301"); !bytes.Equal([]byte(got), []byte("\u00e9\xff\u0301")) {
		t.Errorf("invalid bytes: %+q", got)
	}
}
