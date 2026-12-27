package foldmatch

import (
	"fmt"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// keyer turns one character of text into its comparison key. Two texts are
// equal at a level when the keys of their characters, joined, are equal.
type keyer struct {
	form      norm.Form // NFD or NFKD
	fold      bool
	strip     bool
	invisible bool
	joiners   bool
	lang      *compiledLang

	// changed holds the keys of the code points whose key is not simply their
	// own bytes, except for Hangul syllables. low and high repeat the Latin
	// part of it in arrays, for speed.
	changed map[rune][]byte
	// starts lists the code points in changed by the first code point of
	// their key.
	starts map[rune][]rune
	low    [0x250 - 0x80][]byte
	high   [0x100][]byte // U+1E00 to U+1EFF
}

// keyers caches one keyer for each combination of options.
var keyers sync.Map

func keyerFor(opt Options, lang *compiledLang) *keyer {
	id := fmt.Sprint(max(opt.Level, Equivalent), opt.IgnoreCase, opt.IgnoreInvisible, opt.IgnoreJoiners, opt.Languages)
	if k, ok := keyers.Load(id); ok {
		return k.(*keyer)
	}
	k, _ := keyers.LoadOrStore(id, newKeyer(opt, lang))
	return k.(*keyer)
}

func newKeyer(opt Options, lang *compiledLang) *keyer {
	k := &keyer{
		form: norm.NFD, fold: opt.IgnoreCase, strip: opt.Level == NoAccent,
		invisible: opt.IgnoreInvisible, joiners: opt.IgnoreJoiners, lang: lang,
	}
	if opt.Level >= Compat {
		k.form = norm.NFKD
	}
	k.changed = make(map[rune][]byte, 4096)
	var folds map[rune]string
	if k.fold {
		folds = fullFolds()
	}
	var enc [utf8.UTFMax]byte
	add := func(r rune) {
		n := utf8.EncodeRune(enc[:], r)
		key := k.append(nil, enc[:n])
		if string(key) != string(enc[:n]) {
			k.changed[r] = key
		}
	}
	for _, x := range [][2]rune{{0x80, 0x33FF}, {0xA640, 0xABFF}, {0xF900, 0xFFEF}, {0x10400, 0x11FFF}, {0x16D60, 0x16EFF}, {0x1BC00, 0x1FBFF}, {0x2F800, 0x2FA1F}} {
		for r := x[0]; r <= x[1]; r++ {
			n := utf8.EncodeRune(enc[:], r)
			if k.form.Properties(enc[:n]).Decomposition() != nil {
				add(r)
			} else if _, ok := folds[r]; ok {
				add(r)
			}
		}
	}
	if k.strip {
		for r := range letterRules {
			add(r)
		}
	}
	if k.lang != nil {
		for r := range k.lang.touches {
			add(r)
		}
	}
	for _, r := range invisibles {
		add(r)
	}
	add(0x200C)
	add(0x200D)
	k.starts = make(map[rune][]rune)
	for r, key := range k.changed {
		if len(key) > 0 {
			b := rune0(key)
			k.starts[b] = append(k.starts[b], r)
		}
	}
	for i := range k.low {
		k.low[i] = k.append(nil, utf8.AppendRune(nil, rune(0x80+i)))
	}
	for i := range k.high {
		k.high[i] = k.append(nil, utf8.AppendRune(nil, rune(0x1E00+i)))
	}
	return k
}

// invisibles are the code points IgnoreInvisible acts on. The joiners U+200C
// and U+200D are not among them, because they carry meaning in Persian, in
// Indic scripts and in emoji.
var invisibles = []rune{0x00A0, 0x00AD, 0x200B, 0x202F, 0x2060, 0xFE0E, 0xFE0F, 0xFEFF}

func isHangulSyllable(r rune) bool { return r >= 0xAC00 && r <= 0xD7A3 }

// one returns the key of a character made of the single code point r, whose
// bytes are enc. The result must not be modified.
func (k *keyer) one(r rune, enc []byte) []byte {
	switch {
	case r < 0x250 && r >= 0x80:
		if len(enc) == 1 {
			return enc // not UTF-8
		}
		return k.low[r-0x80]
	case r >= 0x1E00 && r < 0x1F00:
		return k.high[r-0x1E00]
	case r >= 0x3400 && r <= 0x9FFF:
		return enc
	case isHangulSyllable(r):
		return k.form.Append(nil, enc...)
	}
	if c, ok := k.changed[r]; ok {
		return c
	}
	return enc
}

// append appends the key of one character: a code point and its marks.
func (k *keyer) append(dst, cluster []byte) []byte {
	var a, b [64]byte
	d := k.form.Append(a[:0], cluster...)
	if !k.strip && !k.invisible && !k.joiners && k.lang == nil {
		return k.finish(dst, d)
	}
	out := b[:0]
	base := rune(-1)
	for i := 0; i < len(d); {
		r, n := utf8.DecodeRune(d[i:])
		raw := d[i : i+n]
		i += n
		if r == utf8.RuneError && n == 1 {
			out = append(out, raw...)
			continue
		}
		if k.invisible {
			switch r {
			case 0x00AD, 0x200B, 0x2060, 0xFEFF, 0xFE0E, 0xFE0F:
				continue
			case 0x00A0, 0x202F:
				r, raw = ' ', []byte{' '}
			}
		}
		if k.joiners && (r == 0x200C || r == 0x200D) {
			continue
		}
		if l := k.lang; l != nil {
			if l.drop[r] {
				continue
			}
			if to, ok := l.replace[r]; ok {
				r = to
				raw = utf8.AppendRune(nil, to)
			}
			if l.dropAfter[base][r] {
				continue
			}
		}
		if !isExtend(r) {
			base = r
		} else if k.strip && accented(base) {
			continue
		}
		if k.strip {
			if s, ok := letterRules[r]; ok {
				out = append(out, s...)
				continue
			}
		}
		out = append(out, raw...)
	}
	return k.finish(dst, out)
}

// finish applies case folding as in definitions D145 and D146 of the Unicode
// Standard, section 3.13: fold, then decompose again.
func (k *keyer) finish(dst, d []byte) []byte {
	if !k.fold {
		return append(dst, d...)
	}
	var a [64]byte
	f := appendFold(a[:0], d)
	for _, c := range f {
		if c >= utf8.RuneSelf {
			return append(dst, k.form.Bytes(f)...)
		}
	}
	return append(dst, f...)
}
