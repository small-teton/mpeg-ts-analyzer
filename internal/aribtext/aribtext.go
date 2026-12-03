// Package aribtext decodes text in the 8-unit code of ARIB STD-B24 (Volume 1,
// Part 2, Chapter 7), the character coding of Japanese ISDB broadcasts, into
// UTF-8.
//
// It covers what SI strings such as service and provider names use: the
// graphic sets Kanji, alphanumeric, Hiragana, Katakana, JIS X 0201 Katakana,
// the proportional variants and the additional symbols, designated into G0-G3
// by escape sequences and invoked into GL and GR by locking and single
// shifts. The initial state is the one of STD-B24 for SI text: G0 Kanji, G1
// alphanumeric, G2 Hiragana, G3 Katakana, with G0 invoked into GL and G2 into
// GR.
//
// Display controls (colors, sizes, positions, flashing and the like) are
// dropped, except that APR becomes a line break, SP becomes a space and the
// character size selects the width of alphanumeric characters: full width in
// normal size, half width (ASCII) in middle and small size. A code that is
// valid but has no standard Unicode mapping (mosaic and DRCS characters, JIS
// X 0213 characters outside JIS X 0208, private-use additional symbols and
// unassigned cells) becomes [Replacement]. A string with a malformed or
// unsupported code (a truncated or unknown escape sequence, an undefined
// control code, a control parameter outside the values STD-B24 defines, a CSI
// sequence that Table 7-17 does not define, a macro, 0xA0 or 0xFF) is not
// decoded.
package aribtext

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// Replacement stands for a character with no Unicode mapping.
const Replacement = '\uFFFD'

// charset is a graphic set of Table 7-3.
type charset uint8

const (
	kanji charset = iota
	jisKanji1
	jisKanji2
	symbols
	alphanumeric
	hiragana
	katakana
	jisKatakana
	unmapped1 // mosaic, 1-byte DRCS and macro sets
	unmapped2 // 2-byte DRCS
)

func (c charset) width() int {
	switch c {
	case kanji, jisKanji1, jisKanji2, symbols, unmapped2:
		return 2
	}
	return 1
}

// oneByteSets and twoByteSets map final bytes F of designations to sets.
var oneByteSets = map[byte]charset{
	0x4A: alphanumeric, 0x36: alphanumeric, // proportional alphanumeric
	0x30: hiragana, 0x37: hiragana, // proportional hiragana
	0x31: katakana, 0x38: katakana, // proportional katakana
	0x49: jisKatakana,
	0x32: unmapped1, 0x33: unmapped1, 0x34: unmapped1, 0x35: unmapped1, // mosaic A-D
}

var twoByteSets = map[byte]charset{
	0x42: kanji, 0x39: jisKanji1, 0x3A: jisKanji2, 0x3B: symbols,
}

type size uint8

const (
	normalSize size = iota
	middleSize
	smallSize
)

type decoder struct {
	b     []byte
	i     int
	g     [4]charset
	gl    int // index into g of the set invoked into GL
	gr    int // index into g of the set invoked into GR
	shift int // single-shifted set for the next character, or -1
	size  size
	out   strings.Builder
}

// Decode decodes an 8-unit-code string. It returns false when the string
// contains a malformed or unsupported code.
func Decode(b []byte) (string, bool) {
	d := &decoder{b: b, g: [4]charset{kanji, alphanumeric, hiragana, katakana}, gr: 2, shift: -1}
	for d.i < len(d.b) {
		if !d.step() {
			return "", false
		}
	}
	return d.out.String(), true
}

// next consumes one byte; it returns false at the end of the string.
func (d *decoder) next() (byte, bool) {
	if d.i == len(d.b) {
		return 0, false
	}
	c := d.b[d.i]
	d.i++
	return c, true
}

// param consumes a parameter byte, which must be in first-last.
func (d *decoder) param(first, last byte) bool {
	p, ok := d.next()
	return ok && p >= first && p <= last
}

// paramOf consumes a parameter byte, which must be one of valid.
func (d *decoder) paramOf(valid ...byte) bool {
	p, ok := d.next()
	return ok && bytes.IndexByte(valid, p) >= 0
}

func (d *decoder) step() bool {
	c, _ := d.next()
	switch {
	case c < 0x20:
		return d.control0(c)
	case c == 0x20:
		if d.size == normalSize {
			d.out.WriteRune('\u3000')
		} else {
			d.out.WriteByte(' ')
		}
		return true
	case c == 0x7F: // DEL
		return true
	case c < 0x7F:
		set := d.g[d.gl]
		if d.shift >= 0 {
			set, d.shift = d.g[d.shift], -1
		}
		return d.graphic(set, c, 0x21)
	case c < 0xA0:
		return d.control1(c)
	case c == 0xA0 || c == 0xFF:
		return false
	}
	return d.graphic(d.g[d.gr], c&0x7F, 0xA1)
}

// graphic writes the character starting with c (reduced to 0x21-0x7E) of
// set. A 2-byte character's second byte must be in the same half, which
// starts at low.
func (d *decoder) graphic(set charset, c byte, low byte) bool {
	if set.width() == 1 {
		d.out.WriteRune(d.oneByte(set, c))
		return true
	}
	c2, ok := d.next()
	if !ok || c2 < low || c2 > low+0x5D {
		return false
	}
	d.out.WriteRune(twoByte(set, int(c)-0x20, int(c2-low)+1))
	return true
}

func (d *decoder) oneByte(set charset, c byte) rune {
	switch set {
	case alphanumeric:
		half := d.size != normalSize
		switch {
		case c == 0x5C && half:
			return '\u00A5' // YEN SIGN
		case c == 0x5C:
			return '\uFFE5' // FULLWIDTH YEN SIGN
		case c == 0x7E && half:
			return '\u203E' // OVERLINE
		case c == 0x7E:
			return '\uFFE3' // FULLWIDTH MACRON
		case half:
			return rune(c)
		}
		return rune(c) - 0x21 + 0xFF01
	case hiragana:
		return hiraganaSet[c-0x21]
	case katakana:
		return katakanaSet[c-0x21]
	case jisKatakana:
		if c <= 0x5F {
			return rune(c) - 0x21 + 0xFF61
		}
	}
	return Replacement
}

// twoByte maps row and cell (1-94) of a 2-byte set.
func twoByte(set charset, row, cell int) rune {
	switch {
	case set != kanji && set != jisKanji1 && set != symbols:
		return Replacement
	case row >= 85:
		if set == jisKanji1 {
			return Replacement
		}
		return additional[row-85][cell-1]
	case set != symbols && (row <= 8 || row >= 16):
		return jisX0208(row, cell)
	}
	return Replacement
}

// jisX0208Standard are the cells where the WHATWG EUC-JP table of x/text
// follows Windows code page 932 instead of the JIS X 0208 mapping of the
// Unicode Consortium (JIS0208.TXT), which is used.
var jisX0208Standard = map[[2]int]rune{
	{1, 33}: '\u301C', // WAVE DASH, not FULLWIDTH TILDE
	{1, 34}: '\u2016', // DOUBLE VERTICAL LINE, not PARALLEL TO
	{1, 61}: '\u2212', // MINUS SIGN, not FULLWIDTH HYPHEN-MINUS
	{1, 81}: '\u00A2', // CENT SIGN, not FULLWIDTH CENT SIGN
	{1, 82}: '\u00A3', // POUND SIGN, not FULLWIDTH POUND SIGN
	{2, 44}: '\u00AC', // NOT SIGN, not FULLWIDTH NOT SIGN
}

// jisX0208 maps a cell of JIS X 0208 through its EUC-JP form.
func jisX0208(row, cell int) rune {
	if r, ok := jisX0208Standard[[2]int{row, cell}]; ok {
		return r
	}
	// A decoder keeps state, so each call takes its own. It decodes the two
	// bytes to one character, U+FFFD for an unassigned cell, and never fails.
	b, _ := japanese.EUCJP.NewDecoder().Bytes([]byte{byte(row) + 0xA0, byte(cell) + 0xA0})
	r, _ := utf8.DecodeRune(b)
	return r
}

// control0 handles a C0 code (Table 7-15).
func (d *decoder) control0(c byte) bool {
	switch c {
	case 0x0D: // APR
		d.out.WriteByte('\n')
	case 0x0E: // LS1
		d.gl = 1
	case 0x0F: // LS0
		d.gl = 0
	case 0x19: // SS2
		d.shift = 2
	case 0x1D: // SS3
		d.shift = 3
	case 0x1B:
		return d.escape()
	case 0x16: // PAPF P1
		return d.param(0x40, 0x7F)
	case 0x1C: // APS P1 P2
		for range 2 {
			if !d.param(0x40, 0x7F) {
				return false
			}
		}
	case 0x00, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x18, 0x1E, 0x1F:
		// NUL, BEL, APB, APF, APD, APU, CS, CAN, RS, US
	default:
		return false
	}
	return true
}

// control1 handles a C1 code (Table 7-16), with the parameter values the
// table defines. MACRO (0x95) and the time-specification form of TIME are not
// supported.
func (d *decoder) control1(c byte) bool {
	switch c {
	case 0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87: // BKF ... WHF
	case 0x88:
		d.size = smallSize // SSZ
	case 0x89:
		d.size = middleSize // MSZ
	case 0x8A:
		d.size = normalSize // NSZ
	case 0x8B: // SZX
		return d.paramOf(0x60, 0x41, 0x44, 0x45, 0x6B, 0x64)
	case 0x90: // COL: a color, or 0x20 and a palette
		p, ok := d.next()
		return ok && (p >= 0x48 && p <= 0x7F || p == 0x20 && d.param(0x40, 0x4F))
	case 0x91: // FLC
		return d.paramOf(0x40, 0x47, 0x4F)
	case 0x92: // CDC: single conceal, or 0x20 and a replacing conceal
		p, ok := d.next()
		return ok && (p == 0x40 || p == 0x4F || p == 0x20 && d.param(0x40, 0x4A))
	case 0x93: // POL
		return d.param(0x40, 0x42)
	case 0x94: // WMM
		return d.paramOf(0x40, 0x44, 0x45)
	case 0x97: // HLC
		return d.param(0x40, 0x4F)
	case 0x98: // RPC
		return d.param(0x40, 0x7F)
	case 0x99, 0x9A: // SPL, STL
	case 0x9B:
		return d.csi()
	case 0x9D: // TIME: wait (0x20 P2) or time control mode (0x28 P2)
		p, ok := d.next()
		return ok && (p == 0x20 && d.param(0x40, 0x7F) || p == 0x28 && d.param(0x40, 0x43))
	default:
		return false
	}
	return true
}

// csiForms are the extension controls of Table 7-17, by final byte: the
// parameters and intermediate characters between CSI and the final byte.
var csiForms = map[byte]*regexp.Regexp{
	0x53: regexp.MustCompile(`^(([0-9]|1[0-2]) |8;[013];\d+(;\d*)? )$`), // SWF
	0x54: regexp.MustCompile(`^[0234] $`),                               // CCC
	0x6E: regexp.MustCompile(`^([0-9]|1[0-5]) $`),                       // RCS
	0x61: regexp.MustCompile(`^\d+;\d+ $`),                              // ACPS
	0x56: regexp.MustCompile(`^\d+;\d+ $`),                              // SDF
	0x5F: regexp.MustCompile(`^\d+;\d+ $`),                              // SDP
	0x57: regexp.MustCompile(`^\d+;\d+ $`),                              // SSM
	0x5B: regexp.MustCompile(`^$`),                                      // PLD
	0x5C: regexp.MustCompile(`^$`),                                      // PLU
	0x58: regexp.MustCompile(`^\d+ $`),                                  // SHS
	0x59: regexp.MustCompile(`^\d+ $`),                                  // SVS
	0x42: regexp.MustCompile(`^\d+;\d+ $`),                              // GSM
	0x5D: regexp.MustCompile(`^[01] $`),                                 // GAA
	0x5E: regexp.MustCompile(`^[0-3];\d{4} $`),                          // SRC
	0x62: regexp.MustCompile(`^\d;[0-3];\d+ $`),                         // TCC
	0x65: regexp.MustCompile(`^\d+ $`),                                  // CFS
	0x63: regexp.MustCompile(`^([03](;\d{4})?|[12];\d{4}) $`),           // ORN
	0x64: regexp.MustCompile(`^[0-3] $`),                                // MDF
	0x66: regexp.MustCompile(`^[01] $`),                                 // XCS
	0x68: regexp.MustCompile(`^\d+ $`),                                  // PRA
	0x69: regexp.MustCompile(`^[0-5] $`),                                // ACS
	0x6F: regexp.MustCompile(`^$`),                                      // SCS
}

// csi skips a control sequence of Table 7-17: parameters and intermediate
// characters, then a final byte 0x40-0x6F that names the control and the form
// they must have.
func (d *decoder) csi() bool {
	start := d.i
	for {
		c, ok := d.next()
		switch {
		case !ok:
			return false
		case c >= 0x40 && c <= 0x6F:
			form, ok := csiForms[c]
			return ok && form.Match(d.b[start:d.i-1])
		case c != 0x20 && (c < 0x30 || c > 0x3B):
			return false
		}
	}
}

// escape handles an escape sequence: an invocation or a designation (Tables
// 7-1 and 7-2).
func (d *decoder) escape() bool {
	c, ok := d.next()
	if !ok {
		return false
	}
	switch c {
	case 0x6E: // LS2
		d.gl = 2
	case 0x6F: // LS3
		d.gl = 3
	case 0x7E: // LS1R
		d.gr = 1
	case 0x7D: // LS2R
		d.gr = 2
	case 0x7C: // LS3R
		d.gr = 3
	case 0x28, 0x29, 0x2A, 0x2B:
		return d.designate(int(c-0x28), false)
	case 0x24:
		c, ok = d.next()
		switch {
		case !ok:
			return false
		case c >= 0x28 && c <= 0x2B:
			return d.designate(int(c-0x28), true)
		}
		// ESC 0x24 F designates a 2-byte set to G0.
		d.i--
		return d.designate(0, true)
	default:
		return false
	}
	return true
}

// designate reads the final byte of a designation to G[n], with 0x20 before
// it for a DRCS set.
func (d *decoder) designate(n int, twoBytes bool) bool {
	f, ok := d.next()
	if !ok {
		return false
	}
	if f == 0x20 {
		f, ok = d.next()
		switch {
		case !ok:
			return false
		case twoBytes && f == 0x40: // DRCS-0
			d.g[n] = unmapped2
		case !twoBytes && (f >= 0x41 && f <= 0x4F || f == 0x70): // DRCS-1-15, macro
			d.g[n] = unmapped1
		default:
			return false
		}
		return true
	}
	sets := oneByteSets
	if twoBytes {
		sets = twoByteSets
	}
	set, ok := sets[f]
	if !ok {
		return false
	}
	d.g[n] = set
	return true
}
