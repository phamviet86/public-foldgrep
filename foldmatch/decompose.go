package foldmatch

import (
	"sort"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The normalizer in x/text is "stream-safe": it inserts U+034F into runs of
// more than 30 marks. That is right for storing text and wrong for comparing
// it, so the functions here use only its tables.

// Invalid bytes travel through these functions as negative numbers.
func badByte(b byte) rune { return -1 - rune(b) }

// appendKey is appendRune for keys. A key marks an invalid byte with 0xFF, which
// never occurs in UTF-8, so that two such bytes cannot join into a character.
func appendKey(dst []byte, r rune) []byte {
	if r < 0 {
		return append(dst, 0xFF, byte(-1-r))
	}
	return utf8.AppendRune(dst, r)
}

func appendRune(dst []byte, r rune) []byte {
	if r < 0 {
		return append(dst, byte(-1-r))
	}
	return utf8.AppendRune(dst, r)
}

func appendDecomposed(dst []rune, r rune, raw []byte, form norm.Form) []rune {
	if r < 0xA0 {
		return append(dst, r)
	}
	if isHangulSyllable(r) {
		s := r - 0xAC00
		dst = append(dst, 0x1100+s/588, 0x1161+s%588/28)
		if t := s % 28; t > 0 {
			dst = append(dst, 0x11A7+t)
		}
		return dst
	}
	d := form.Properties(raw).Decomposition()
	if d == nil {
		return append(dst, r)
	}
	for len(d) > 0 {
		x, n := utf8.DecodeRune(d)
		dst = append(dst, x)
		d = d[n:]
	}
	return dst
}

func isHangulSyllable(r rune) bool { return r >= 0xAC00 && r <= 0xD7A3 }

func combiningClass(r rune) uint8 {
	if r < 0x300 {
		return 0
	}
	var b [utf8.UTFMax]byte
	return norm.NFD.Properties(b[:utf8.EncodeRune(b[:], r)]).CCC()
}

// order applies the canonical ordering algorithm.
func order(rs []rune) {
	for i := 0; i < len(rs); {
		if combiningClass(rs[i]) == 0 {
			i++
			continue
		}
		j := i + 1
		for j < len(rs) && combiningClass(rs[j]) != 0 {
			j++
		}
		if run := rs[i:j]; len(run) > 1 {
			sort.SliceStable(run, func(a, b int) bool { return combiningClass(run[a]) < combiningClass(run[b]) })
		}
		i = j
	}
}

// Compose returns s in form NFC. Unlike golang.org/x/text it follows the
// definition for any number of marks. Bytes that are not UTF-8 are kept.
func Compose(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		ascii = ascii && s[i] < utf8.RuneSelf
	}
	if ascii {
		return s
	}
	var rs []rune
	for b := []byte(s); len(b) > 0; {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			rs = append(rs, badByte(b[0]))
		} else {
			rs = appendDecomposed(rs, r, b[:n], norm.NFD)
		}
		b = b[n:]
	}
	order(rs)
	out := rs[:0]
	starter := -1 // index in out
	last := uint8(0)
	for _, r := range rs {
		c := combiningClass(r)
		// A mark is blocked by an earlier one of the same or a higher class.
		if starter >= 0 && (len(out) == starter+1 || last != 0 && last < c) {
			if x, ok := pair(out[starter], r); ok {
				out[starter] = x
				continue
			}
		}
		if c == 0 {
			starter = len(out)
		}
		last = c
		out = append(out, r)
	}
	var b []byte
	for _, r := range out {
		b = appendRune(b, r)
	}
	return string(b)
}

// pair composes two code points, if they have a primary composite.
func pair(a, b rune) (rune, bool) {
	if a < 'A' && a != '<' && a != '=' && a != '>' || b < 0x300 {
		return 0, false
	}
	s := norm.NFC.String(string([]rune{a, b}))
	r, n := utf8.DecodeRuneInString(s)
	return r, n == len(s)
}
