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

// clusterEnd returns the end of the character that starts at p: one code point
// and every mark after it. A byte that is not valid UTF-8 is a character of its
// own. Marks after a line feed do not attach to the line feed.
func clusterEnd(text []byte, p int) int {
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
	// 0xCC is the first UTF-8 byte of U+0300, the lowest mark.
	for p < len(text) && text[p] >= 0xCC {
		r, n := utf8.DecodeRune(text[p:])
		if !isExtend(r) {
			break
		}
		p += n
	}
	return p
}

// markAt reports whether a mark starts at p and belongs to the character
// before p, so that cutting the text at p would split a combining sequence.
func markAt(text []byte, p int) bool {
	if p <= 0 || p >= len(text) || text[p] < 0xCC || text[p-1] == '\n' {
		return false
	}
	r, _ := utf8.DecodeRune(text[p:])
	if !isExtend(r) {
		return false
	}
	// A mark after a byte that is not UTF-8 has nothing to attach to.
	q, n := utf8.DecodeLastRune(text[:p])
	return q != utf8.RuneError || n != 1
}

func isWordRune(r rune) bool {
	if r < utf8.RuneSelf {
		return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func wordBefore(text []byte, p int) bool {
	for p > 0 {
		r, n := utf8.DecodeLastRune(text[:p])
		if r == utf8.RuneError && n == 1 {
			return false
		}
		if !unicode.Is(unicode.M, r) {
			return isWordRune(r)
		}
		p -= n
	}
	return false
}

func wordAfter(text []byte, p int) bool {
	if p >= len(text) {
		return false
	}
	r, n := utf8.DecodeRune(text[p:])
	return !(r == utf8.RuneError && n == 1) && isWordRune(r)
}

// letterAt reports whether the character at p is a letter.
func letterAt(text []byte, p int) bool {
	r, n := utf8.DecodeRune(text[p:])
	return !(r == utf8.RuneError && n == 1) && unicode.IsLetter(r)
}
