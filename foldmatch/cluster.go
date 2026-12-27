package foldmatch

import (
	"unicode"
	"unicode/utf8"
)

// isExtend reports whether r continues the character before it: any Unicode
// mark (category M), a conjoining Hangul vowel or final consonant, or a
// half-width Katakana voicing mark.
func isExtend(r rune) bool {
	switch {
	case r < 0x300:
		return false
	case r <= 0x36F:
		return true
	case r >= 0x1E00 && r <= 0x20CF:
		return false
	case r >= 0x3400 && r <= 0x9FFF:
		return false
	case isJamoTail(r), r == 0xFF9E, r == 0xFF9F:
		return true
	}
	return unicode.Is(unicode.M, r)
}

func isJamoTail(r rune) bool {
	return r >= 0x1160 && r <= 0x11FF || r >= 0xD7B0 && r <= 0xD7FB
}

// ignorable is the set of code points a search ignores. They are transparent:
// a mark behind them still belongs to the character in front of them. The nil
// set is empty.
type ignorable map[rune]bool

// clusterEnd returns the end of the character that starts at p: one code point
// and every mark after it, also behind ignored code points. Ignored code points
// at the end are left out. A byte that is not valid UTF-8 is a character of its
// own. Marks after a line feed or an invalid byte do not attach to it.
func clusterEnd(text []byte, p int, skip ignorable) int {
	b := text[p]
	if b < utf8.RuneSelf {
		p++
		if b == '\n' {
			return p
		}
	} else {
		r, n := utf8.DecodeRune(text[p:])
		p += n
		if r == utf8.RuneError && n == 1 {
			return p
		}
	}
	// 0xC2 is the first byte of the ignored code points, and 0xCC of the
	// lowest mark.
	for q := p; q < len(text) && text[q] >= 0xC2; {
		r, n := utf8.DecodeRune(text[q:])
		q += n
		switch {
		case skip[r]:
		case isExtend(r):
			p = q
		default:
			return p
		}
	}
	return p
}

// attached reports whether a mark starts at p and belongs to a character
// before p, so that cutting the text at p would split that character.
func attached(text []byte, p int, skip ignorable) bool {
	if p <= 0 || p >= len(text) || text[p] < 0xCC {
		return false
	}
	r, _ := utf8.DecodeRune(text[p:])
	if !isExtend(r) || skip[r] {
		return false
	}
	for p > 0 {
		r, n := utf8.DecodeLastRune(text[:p])
		if r == '\n' || r == utf8.RuneError && n == 1 {
			return false
		}
		if !skip[r] {
			return true
		}
		p -= n
	}
	return false
}

// insideRune reports whether p lies between the bytes of one code point.
func insideRune(text []byte, p int) bool {
	if p >= len(text) || text[p]&0xC0 != 0x80 {
		return false
	}
	for q := p - 1; q >= 0 && q > p-utf8.UTFMax; q-- {
		if text[q]&0xC0 != 0x80 {
			_, n := utf8.DecodeRune(text[q:])
			return q+n > p
		}
	}
	return false
}

func isWordRune(r rune) bool {
	if r < utf8.RuneSelf {
		return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// wordBefore reports whether the character before p belongs to a word. Marks
// and ignored code points do not decide; what stands before them does.
func wordBefore(text []byte, p int, skip ignorable) bool {
	for p > 0 {
		r, n := utf8.DecodeLastRune(text[:p])
		if r == utf8.RuneError && n == 1 {
			return false
		}
		if !unicode.Is(unicode.M, r) && !skip[r] {
			return isWordRune(r)
		}
		p -= n
	}
	return false
}

func wordAfter(text []byte, p int, skip ignorable) bool {
	for p < len(text) {
		r, n := utf8.DecodeRune(text[p:])
		if r == utf8.RuneError && n == 1 {
			return false
		}
		if !skip[r] {
			return isWordRune(r)
		}
		p += n
	}
	return false
}

// letterAt reports whether the character at p is a letter.
func letterAt(text []byte, p int) bool {
	r, n := utf8.DecodeRune(text[p:])
	return !(r == utf8.RuneError && n == 1) && unicode.IsLetter(r)
}
