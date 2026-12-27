package foldmatch

import (
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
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
	return m
})

// appendFold appends the full case folding of src.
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
