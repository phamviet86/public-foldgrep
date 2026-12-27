package foldmatch

import (
	"fmt"
	"sort"
	"strings"
)

// Language is a set of spelling rules for one language, for spellings that
// Unicode does not treat as equal. All fields but Code and Summary are optional.
// Rules see text in canonical decomposition (NFD), so "é" arrives as "e" and
// U+0301. They apply at Equivalent and every looser level.
type Language struct {
	Code    string // ISO 639-1
	Summary string // one line, shown by foldgrep --help

	// Drop lists code points to ignore.
	Drop []rune
	// Replace maps a code point to the one it is compared as.
	Replace map[rune]rune
	// DropAfter lists marks to ignore when they follow the given base letter,
	// after Replace.
	DropAfter map[rune][]rune
	// Variants returns the other accepted spellings of one word of the
	// pattern (a run of letters, decomposed for the level and without
	// ignored code points), or nil.
	Variants func(word string) []string
}

// languages is the table to extend when you add a language.
var languages = []Language{
	{
		Code:      "ar",
		Summary:   "Arabic: ignore tatweel and vowel marks; treat alef with hamza, madda or wasla as plain alef",
		Drop:      append(runeRange(0x064B, 0x0652), 0x0640, 0x0670),
		Replace:   map[rune]rune{0x0671: 0x0627},
		DropAfter: map[rune][]rune{0x0627: {0x0653, 0x0654, 0x0655}},
	},
	{
		Code:    "he",
		Summary: "Hebrew: ignore niqqud (vowel points) and cantillation marks",
		Drop:    append(runeRange(0x0591, 0x05BD), 0x05BF, 0x05C1, 0x05C2, 0x05C4, 0x05C5, 0x05C7),
	},
	{
		Code:     "vi",
		Summary:  "Vietnamese: accept the tone mark on either vowel of open oa, oe, uy (hòa = hoà)",
		Variants: vietnameseTone,
	},
}

func runeRange(lo, hi rune) []rune {
	var out []rune
	for r := lo; r <= hi; r++ {
		out = append(out, r)
	}
	return out
}

// Languages returns the available language rules, sorted by code.
func Languages() []Language {
	out := append([]Language(nil), languages...)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// compiledLang is a Language, or several, prepared for lookup.
type compiledLang struct {
	drop      map[rune]bool
	replace   map[rune]rune
	dropAfter map[rune]map[rune]bool
	variants  []func(string) []string
	touches   map[rune]bool // every code point a rule reads
}

func compileLangs(codes []string) (*compiledLang, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	c := &compiledLang{map[rune]bool{}, map[rune]rune{}, map[rune]map[rune]bool{}, nil, map[rune]bool{}}
next:
	for _, code := range codes {
		for _, l := range languages {
			if l.Code != code {
				continue
			}
			for _, r := range l.Drop {
				c.drop[r], c.touches[r] = true, true
			}
			for r, to := range l.Replace {
				c.replace[r], c.touches[r] = to, true
			}
			for base, marks := range l.DropAfter {
				if c.dropAfter[base] == nil {
					c.dropAfter[base] = map[rune]bool{}
				}
				for _, r := range marks {
					c.dropAfter[base][r] = true
				}
			}
			if l.Variants != nil {
				c.variants = append(c.variants, l.Variants)
			}
			continue next
		}
		return nil, fmt.Errorf("no rules for language %q; available: %s", code, strings.Join(langCodes(), ", "))
	}
	return c, nil
}

func langCodes() []string {
	var out []string
	for _, l := range Languages() {
		out = append(out, l.Code)
	}
	return out
}

// vietnameseOnsets are the initial consonants that can stand before the rhymes
// oa, oe and uy. "q" is absent on purpose: in "quý" the u belongs to "qu", the
// only vowel is y, and there is one correct spelling.
var vietnameseOnsets = map[string]bool{
	"": true, "b": true, "c": true, "ch": true, "d": true, "đ": true,
	"g": true, "h": true, "k": true, "kh": true, "l": true, "m": true,
	"n": true, "ng": true, "nh": true, "p": true, "ph": true, "r": true,
	"s": true, "t": true, "th": true, "tr": true, "v": true, "x": true,
}

// vietnameseTone moves the tone mark of an open syllable in oa, oe or uy to the
// other vowel. It needs a tone on exactly one of the two vowels and returns nil
// for anything else, such as "hoàn", which has a final consonant and therefore
// one correct place for the mark.
func vietnameseTone(word string) []string {
	rs := []rune(word)
	n := len(rs)
	if n < 3 {
		return nil
	}
	var v1, v2, tone rune
	first := isTone(rs[n-2]) // letter, mark, letter
	if first {
		v1, tone, v2 = rs[n-3], rs[n-2], rs[n-1]
	} else if isTone(rs[n-1]) {
		v1, v2, tone = rs[n-3], rs[n-2], rs[n-1]
	} else {
		return nil
	}
	switch strings.ToLower(string([]rune{v1, v2})) {
	case "oa", "oe", "uy":
	default:
		return nil
	}
	onset := string(rs[:n-3])
	if !vietnameseOnsets[strings.ToLower(onset)] {
		return nil
	}
	if first {
		return []string{onset + string([]rune{v1, v2, tone})}
	}
	return []string{onset + string([]rune{v1, tone, v2})}
}

func isTone(r rune) bool {
	switch r {
	case 0x0300, 0x0301, 0x0303, 0x0309, 0x0323:
		return true
	}
	return false
}
