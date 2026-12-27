package foldmatch

import (
	"fmt"
	"sync"
	"unicode"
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
	lang      *compiledLang
	skip      ignorable // nil when nothing is ignored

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
		invisible: opt.IgnoreInvisible, lang: lang,
	}
	if opt.IgnoreInvisible || opt.IgnoreJoiners || lang != nil && len(lang.drop) > 0 {
		k.skip = ignorable{}
		if opt.IgnoreInvisible {
			for _, r := range invisibles {
				k.skip[r] = true
			}
		}
		if opt.IgnoreJoiners {
			k.skip[0x200C], k.skip[0x200D] = true, true
		}
		if lang != nil {
			for r := range lang.drop {
				k.skip[r] = true
			}
		}
	}
	if opt.Level >= Compat {
		k.form = norm.NFKD
	}
	if k.skip != nil {
		// Presentation forms of nothing but ignored code points are ignored
		// too, at every level, so that the levels agree on where a character
		// ends.
	forms:
		for r := rune(0xFB1D); r < 0xFEFF; r++ {
			d := norm.NFKD.Properties([]byte(string(r))).Decomposition()
			if d == nil {
				continue
			}
			for _, x := range string(d) {
				if !k.skip[x] {
					continue forms
				}
			}
			k.skip[r] = true
		}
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
	for r := range k.skip {
		add(r)
	}
	add(0x00A0)
	add(0x202F)
	k.starts = make(map[rune][]rune)
	for r, key := range k.changed {
		if len(key) == 0 {
			continue
		}
		b := rune0(key)
		k.starts[b] = append(k.starts[b], r)
	}
	for i := range k.low {
		k.low[i] = k.append(nil, utf8.AppendRune(nil, rune(0x80+i)))
	}
	for i := range k.high {
		k.high[i] = k.append(nil, utf8.AppendRune(nil, rune(0x1E00+i)))
	}
	return k
}

// invisibles are the code points IgnoreInvisible removes; it also turns the
// no-break spaces U+00A0 and U+202F into a space. The joiners U+200C
// and U+200D are not among them, because they carry meaning in Persian, in
// Indic scripts and in emoji.
var invisibles = []rune{0x00AD, 0x200B, 0x2060, 0xFE0E, 0xFE0F, 0xFEFF}

// one returns the key of a character made of the single code point r, whose
// bytes are enc. The result must not be modified.
func (k *keyer) one(r rune, enc []byte) []byte {
	switch {
	case r == utf8.RuneError && len(enc) == 1:
		return []byte{0xFF, enc[0]} // as appendKey does
	case r < 0x250 && r >= 0x80:
		return k.low[r-0x80]
	case r >= 0x1E00 && r < 0x1F00:
		return k.high[r-0x1E00]
	case r >= 0x3400 && r <= 0x9FFF:
		return enc
	case isHangulSyllable(r):
		return k.append(nil, enc)
	}
	if c, ok := k.changed[r]; ok {
		return c
	}
	return enc
}

// append appends the key of one character: a code point and its marks, with
// any ignored code points between them.
func (k *keyer) append(dst, cluster []byte) []byte {
	var a, b [32]rune
	d := a[:0]
	for len(cluster) > 0 {
		r, n := utf8.DecodeRune(cluster)
		raw := cluster[:n]
		cluster = cluster[n:]
		switch {
		case r == utf8.RuneError && n == 1:
			d = append(d, badByte(raw[0]))
			continue
		case k.skip[r]:
			continue
		case k.invisible && (r == 0x00A0 || r == 0x202F):
			d = append(d, ' ')
			continue
		}
		at := len(d)
		if k.fold {
			d = appendDecomposed(d, r, raw, norm.NFD)
		} else {
			d = appendDecomposed(d, r, raw, k.form)
		}
		if k.skip != nil {
			// A presentation form can decompose to ignored code points.
			keep := d[:at]
			for _, x := range d[at:] {
				if !k.skip[x] {
					keep = append(keep, x)
				}
			}
			d = keep
		}
	}
	order(d)
	if k.fold {
		d = k.foldIota(d)
	}

	out := b[:0]
	base := rune(-1)
	for _, r := range d {
		if k.lang != nil {
			if to, ok := k.lang.replace[r]; ok {
				r = to
			}
			if k.lang.dropAfter[base][r] {
				continue
			}
		}
		if r < 0x300 || !unicode.Is(unicode.M, r) {
			base = r
		} else if k.strip && accented(base) && removable(r) {
			continue
		}
		if k.strip {
			if s, ok := letterRules[r]; ok {
				for _, x := range s {
					out = append(out, x)
				}
				continue
			}
		}
		out = append(out, r)
	}
	if !k.fold {
		for _, r := range out {
			dst = appendKey(dst, r)
		}
		return dst
	}
	// Definitions D145 and D146 of the Unicode Standard, section 3.13: fold,
	// then decompose again.
	folds := fullFolds()
	d = d[:0]
	for _, r := range out {
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			d = append(d, r)
		} else if f, ok := folds[r]; ok {
			for i, x := range f {
				d = appendDecomposed(d, x, []byte(f[i:i+utf8.RuneLen(x)]), k.form)
			}
		} else {
			d = append(d, r)
		}
	}
	order(d)
	for _, r := range d {
		dst = appendKey(dst, r)
	}
	return dst
}

// foldIota turns the Greek iota subscript into the letter iota, as case folding
// does. This happens before compatibility decomposition (D146) and before marks
// are removed, because afterwards the iota is no longer a mark. It returns d
// decomposed and in order for k.form.
func (k *keyer) foldIota(d []rune) []rune {
	for i, r := range d {
		if r == 0x0345 {
			d[i] = 'ι'
		}
	}
	if k.form != norm.NFKD {
		return d
	}
	var out []rune
	var enc [utf8.UTFMax]byte
	for _, r := range d {
		if r < 0xA0 {
			out = append(out, r)
			continue
		}
		for _, x := range appendDecomposed(nil, r, enc[:utf8.EncodeRune(enc[:], r)], k.form) {
			if !k.skip[x] {
				out = append(out, x)
			}
		}
	}
	order(out)
	return out
}

// spelling returns the pattern as language rules read it: decomposed for the
// level and without ignored code points. It has the same key as the pattern.
func (k *keyer) spelling(s []byte) []byte {
	var rs []rune
	for len(s) > 0 {
		r, n := utf8.DecodeRune(s)
		if r == utf8.RuneError && n == 1 {
			r = badByte(s[0])
		}
		rs = append(rs, r)
		s = s[n:]
	}
	decomposed := func(rs []rune, form norm.Form) []rune {
		var out, one []rune
		var enc [utf8.UTFMax]byte
		for _, r := range rs {
			one = append(one[:0], r)
			if r >= 0 && !k.skip[r] {
				one = appendDecomposed(one[:0], r, enc[:utf8.EncodeRune(enc[:], r)], form)
			}
			for _, x := range one {
				// An ignored code point behind an invalid byte stays. Without
				// it the bytes around it could join into a character.
				if !k.skip[x] || len(out) > 0 && out[len(out)-1] < 0 {
					out = append(out, x)
				}
			}
		}
		order(out)
		return out
	}
	if k.fold {
		// The order of steps in append and foldIota.
		rs = decomposed(rs, norm.NFD)
		for i, r := range rs {
			if r == 0x0345 {
				rs[i] = 'ι'
			}
		}
	}
	var out []byte
	for _, r := range decomposed(rs, k.form) {
		out = appendRune(out, r)
	}
	return out
}
