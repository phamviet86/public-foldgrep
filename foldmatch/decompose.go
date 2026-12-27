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

// decompose returns s in NFD, for the language rules.
func decompose(s []byte) string {
	var rs []rune
	for len(s) > 0 {
		r, n := utf8.DecodeRune(s)
		if r == utf8.RuneError && n == 1 {
			rs = append(rs, badByte(s[0]))
		} else {
			rs = appendDecomposed(rs, r, s[:n], norm.NFD)
		}
		s = s[n:]
	}
	order(rs)
	var out []byte
	for _, r := range rs {
		out = appendRune(out, r)
	}
	return string(out)
}
