package mathml

import "unicode/utf8"

// Variant is a letter's mathematical alphabet — the font a TeX command chose (\mathbb, \mathcal, \bm, …). texmath writes
// it as the Unicode mathematical alphanumeric character itself (𝒂, ℝ, ℱ), so a reading writes the same (`Styled`).
type Variant uint8

const (
	VariantNone Variant = iota
	Bold
	Italic
	BoldItalic
	Script
	BoldScript
	Fraktur
	BoldFraktur
	DoubleStruck
	SansSerif
	SansSerifBold
	SansSerifItalic
	SansSerifBoldItalic
	Monospace
)

// latinStart is each alphabet's capital A (the small letters follow 26 later); 0 for an alphabet with no Latin row.
var latinStart = map[Variant]rune{Bold: 0x1D400, Italic: 0x1D434, BoldItalic: 0x1D468, Script: 0x1D49C, BoldScript: 0x1D4D0,
	Fraktur: 0x1D504, DoubleStruck: 0x1D538, BoldFraktur: 0x1D56C, SansSerif: 0x1D5A0, SansSerifBold: 0x1D5D4,
	SansSerifItalic: 0x1D608, SansSerifBoldItalic: 0x1D63C, Monospace: 0x1D670}

// latinHoles are the letters Unicode had already encoded in Letterlike Symbols before the alphanumeric block: the block
// leaves their slots empty.
var latinHoles = map[Variant]map[rune]rune{
	Italic:       {'h': 0x210E},
	Script:       {'B': 0x212C, 'E': 0x2130, 'F': 0x2131, 'H': 0x210B, 'I': 0x2110, 'L': 0x2112, 'M': 0x2133, 'R': 0x211B, 'e': 0x212F, 'g': 0x210A, 'o': 0x2134},
	Fraktur:      {'C': 0x212D, 'H': 0x210C, 'I': 0x2111, 'R': 0x211C, 'Z': 0x2128},
	DoubleStruck: {'C': 0x2102, 'H': 0x210D, 'N': 0x2115, 'P': 0x2119, 'Q': 0x211A, 'R': 0x211D, 'Z': 0x2124},
}

var digitStart = map[Variant]rune{Bold: 0x1D7CE, DoubleStruck: 0x1D7D8, SansSerif: 0x1D7E2, SansSerifBold: 0x1D7EC, Monospace: 0x1D7F6}

var greekStart = map[Variant]rune{Bold: 0x1D6A8, Italic: 0x1D6E2, BoldItalic: 0x1D71C, SansSerifBold: 0x1D756, SansSerifBoldItalic: 0x1D790}

// greekIndex is a Greek letter's place in the alphanumeric block's Greek rows (Α…Ω with ϴ in the gap, ∇, α…ω, ∂, ϵ,
// ϑ, ϰ, ϕ, ϱ, ϖ), -1 for none.
func greekIndex(r rune) int {
	switch {
	case r >= 0x391 && r <= 0x3A9 && r != 0x3A2:
		return int(r - 0x391)
	case r == 0x3F4: // ϴ
		return 17
	case r == 0x2207: // ∇
		return 25
	case r >= 0x3B1 && r <= 0x3C9:
		return 26 + int(r-0x3B1)
	}
	for i, x := range []rune{0x2202, 0x3F5, 0x3D1, 0x3F0, 0x3D5, 0x3F1, 0x3D6} {
		if r == x {
			return 51 + i
		}
	}
	return -1
}

// Styled writes s in alphabet v: each Latin letter, digit and Greek letter the alphabet has becomes its mathematical
// alphanumeric character; anything else stays. VariantNone is s.
func Styled(s string, v Variant) string {
	if v == VariantNone {
		return s
	}
	out := make([]rune, 0, utf8.RuneCountInString(s))
	for _, r := range s {
		out = append(out, styledRune(r, v))
	}
	return string(out)
}

func styledRune(r rune, v Variant) rune {
	switch {
	case r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z':
		if h, ok := latinHoles[v][r]; ok {
			return h
		}
		if st, ok := latinStart[v]; ok {
			if r >= 'a' {
				return st + 26 + (r - 'a')
			}
			return st + (r - 'A')
		}
	case r >= '0' && r <= '9':
		if st, ok := digitStart[v]; ok {
			return st + (r - '0')
		}
	default:
		if i := greekIndex(r); i >= 0 {
			if st, ok := greekStart[v]; ok {
				return st + rune(i)
			}
		}
	}
	return r
}

// folded is what the canonical form forgets of a variant: italic is a single letter's default (texmath writes `a` for
// `a` and `𝑎` for `\mathit{a}`), and bold-italic is bold (texmath writes `\mathbf{x}` as 𝒙, where TeX sets an upright
// bold x). Built from Styled, so the two cannot disagree.
var folded = map[rune]rune{}

func init() {
	var plain []rune
	for r := 'A'; r <= 'Z'; r++ {
		plain = append(plain, r, r+32)
	}
	for r := rune(0x391); r <= 0x3C9; r++ {
		plain = append(plain, r)
	}
	plain = append(plain, 0x3F4, 0x2207, 0x2202, 0x3F5, 0x3D1, 0x3F0, 0x3D5, 0x3F1, 0x3D6)
	for _, r := range plain {
		if it := styledRune(r, Italic); it != r {
			folded[it] = r
		}
		if bi, b := styledRune(r, BoldItalic), styledRune(r, Bold); bi != r {
			folded[bi] = b
		}
	}
}
