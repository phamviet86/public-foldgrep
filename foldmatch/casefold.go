package foldmatch

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// fullFolds maps every code point above ASCII that full case folding changes to
// its folded form. The common entries of the Unicode CaseFolding file are used
// (status C and F); the Turkic entries (status T) are not.
var fullFolds = sync.OnceValue(func() map[rune]string {
	m := map[rune]string{}
	c := cases.Fold()
	for _, x := range [][2]rune{{0x80, 0x2FFF}, {0xA640, 0xABFF}, {0xFB00, 0xFB17}, {0xFF21, 0xFF3A}, {0x10400, 0x10FFF}, {0x11800, 0x118FF}, {0x16E40, 0x16EFF}, {0x1E900, 0x1E943}} {
		for r := x[0]; r <= x[1]; r++ {
			s := string(r)
			if f := c.String(s); f != s {
				m[r] = f
			}
		}
	}
	// Cherokee folds to upper case, unlike every other script. x/text has it
	// the other way round.
	for r := rune(0x13A0); r <= 0x13F5; r++ {
		delete(m, r)
	}
	for r := rune(0x13F8); r <= 0x13FD; r++ {
		m[r] = string(r - 8)
	}
	for r := rune(0xAB70); r <= 0xABBF; r++ {
		m[r] = string(r - 0xAB70 + 0x13A0)
	}
	return m
})

// exactFold is the case folding of an Exact search. It folds code point by code
// point, except that the iota of a Greek iota subscript goes behind the other
// marks of its letter. Without that, text with marks in one order would equal
// other text at Exact and not at Equivalent.
func exactFold(src []byte) []byte {
	var out []byte
	iotas := 0
	flush := func() {
		for ; iotas > 0; iotas-- {
			out = append(out, "ι"...)
		}
	}
	folds := fullFolds()
	for len(src) > 0 {
		r, n := utf8.DecodeRune(src)
		if combiningClass(r) == 0 || r == utf8.RuneError {
			flush()
		}
		switch {
		case r == 0x0345:
			iotas++
		case hasIotaSubscript(r):
			f := folds[r]
			out = append(out, strings.TrimSuffix(f, "ι")...)
			iotas++
		default:
			out = appendFold(out, src[:n])
		}
		src = src[n:]
	}
	flush()
	return out
}

func hasIotaSubscript(r rune) bool {
	if r < 0x1F80 || r > 0x1FFC {
		return false
	}
	return strings.HasSuffix(string(norm.NFD.Properties([]byte(string(r))).Decomposition()), "\u0345")
}

// appendFold appends the full case folding of src, code point by code point.
func appendFold(dst, src []byte) []byte {
	var folds map[rune]string
	for len(src) > 0 {
		if b := src[0]; b < utf8.RuneSelf {
			dst = append(dst, lowerASCII(b))
			src = src[1:]
			continue
		}
		if folds == nil {
			folds = fullFolds()
		}
		r, n := utf8.DecodeRune(src)
		if f, ok := folds[r]; ok {
			dst = append(dst, f...)
		} else {
			dst = append(dst, src[:n]...)
		}
		src = src[n:]
	}
	return dst
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}

// letterRules are the letters that Unicode does not decompose but that people
// type as plain letters when they leave accents out. They apply at NoAccent.
var letterRules = map[rune]string{
	'đ': "d", 'Đ': "D", // Vietnamese, Serbo-Croatian, Sami
	'ø': "o", 'Ø': "O", // Danish, Norwegian, Faroese
	'ł': "l", 'Ł': "L", // Polish, Sorbian
	'ß': "ss", 'ẞ': "SS", // German
	'æ': "ae", 'Æ': "AE", // Danish, Norwegian, Icelandic
	'œ': "oe", 'Œ': "OE", // French
	'þ': "th", 'Þ': "TH", // Icelandic
	'ð': "d", 'Ð': "D", // Icelandic, Faroese
	'ħ': "h", 'Ħ': "H", // Maltese
	'ŧ': "t", 'Ŧ': "T", // Sami
	'ı': "i", // Turkish; İ already loses its dot as a mark
}

// accented reports whether NoAccent removes marks after the base character r.
// Elsewhere marks are vowels or change the consonant, so they stay.
func accented(r rune) bool {
	return unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic)
}

// removable reports whether the mark r is an accent that NoAccent can remove,
// as opposed to a Hangul vowel or a Kana voicing mark that happens to follow a
// Latin letter.
func removable(r rune) bool {
	return r != 0x3099 && r != 0x309A && unicode.Is(unicode.M, r) &&
		(accented(r) || unicode.Is(unicode.Inherited, r))
}
