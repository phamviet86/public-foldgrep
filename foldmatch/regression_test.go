package foldmatch

import (
	"strings"
	"testing"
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
