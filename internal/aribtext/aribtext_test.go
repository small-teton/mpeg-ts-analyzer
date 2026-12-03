package aribtext

import (
	"testing"
	"unicode/utf8"
)

const esc = 0x1B

func TestDecode(t *testing.T) {
	r := string(Replacement)
	for _, tc := range []struct {
		name string
		in   []byte
		want string
	}{
		{"empty", nil, ""},
		// Initial state: G0 Kanji in GL, G2 Hiragana in GR.
		{"kanji and hiragana", []byte{0x46, 0x7C, 0x4B, 0x5C, 0xCB, 0xDB, 0xF3}, "日本にほん"},
		{"space in normal size", []byte{0xA2, 0x20, 0xA2}, "あ　あ"},
		{"DEL", []byte{0xA2, 0x7F, 0xA2}, "ああ"},
		{"hiragana tail", []byte{0xF3, 0xF4, 0xF7, 0xFE}, "ん" + r + "ゝ・"},
		// Alphanumeric: full width in normal size, half width in middle and
		// small size; NSZ returns to normal size.
		{"alphanumeric normal", []byte{0x0E, 'A', 'z', 0x5C, 0x7E}, "Ａｚ￥￣"},
		{"alphanumeric middle", []byte{0x0E, 0x89, 'A', 0x20, 'z', 0x5C, 0x7E}, "A z¥‾"},
		{"alphanumeric small then normal", []byte{0x0E, 0x88, 'A', 0x8A, 'A', 0x20}, "AＡ　"},
		// Invocations.
		{"LS0", []byte{0x0E, 'A', 0x0F, 0x30, 0x21}, "Ａ亜"},
		{"LS2 and LS3", []byte{esc, 0x6E, 0x22, esc, 0x6F, 0x22}, "あア"},
		{"LS1R, LS3R, LS2R", []byte{esc, 0x7E, 0xC1, esc, 0x7C, 0xA2, esc, 0x7D, 0xA2}, "Ａアあ"},
		{"SS2 and SS3", []byte{0x19, 0x24, 0x30, 0x21, 0x1D, 0x24, 0x30, 0x21}, "い亜イ亜"},
		{"katakana tail", []byte{esc, 0x7C, 0xF4, 0xF6, 0xF7, 0xF8, 0xF9}, "ヴヶヽヾー"},
		// Designations of 1-byte sets.
		{"G0 alphanumeric", []byte{esc, 0x28, 0x4A, 'B'}, "Ｂ"},
		{"G1 JIS X 0201 katakana", []byte{esc, 0x29, 0x49, 0x0E, 0x21, 0x31, 0x5F, 0x60}, "｡ｱﾟ" + r},
		{"G2 and G3", []byte{esc, 0x2A, 0x31, esc, 0x2B, 0x30, 0xA2, 0x1D, 0x22}, "アあ"},
		{"proportional sets", []byte{esc, 0x28, 0x36, 'C', esc, 0x28, 0x37, 0x22, esc, 0x28, 0x38, 0x22}, "Ｃあア"},
		{"mosaic", []byte{esc, 0x28, 0x32, 0x21}, r},
		{"1-byte DRCS and macro", []byte{esc, 0x28, 0x20, 0x41, 0x21, esc, 0x29, 0x20, 0x70, 0x0E, 0x21}, r + r},
		// Designations of 2-byte sets.
		{"G0 kanji", []byte{esc, 0x28, 0x4A, esc, 0x24, 0x42, 0x30, 0x21}, "亜"},
		{"G0 kanji, ISO 2022 form", []byte{esc, 0x28, 0x4A, esc, 0x24, 0x28, 0x42, 0x30, 0x21}, "亜"},
		{"G1 kanji in GR", []byte{esc, 0x24, 0x29, 0x42, esc, 0x7E, 0xB0, 0xA1}, "亜"},
		{"additional symbols", []byte{esc, 0x24, 0x2A, 0x3B, 0xFA, 0xD6, 0xB0, 0xA1}, "🈑" + r},
		{"JIS compatible plane 1", []byte{esc, 0x24, 0x39, 0x30, 0x21, 0x75, 0x2F, 0x29, 0x21}, "亜" + r + r},
		{"JIS compatible plane 2", []byte{esc, 0x24, 0x3A, 0x30, 0x21}, r},
		{"2-byte DRCS", []byte{esc, 0x24, 0x28, 0x20, 0x40, 0x41, 0x41}, r},
		// Kanji rows.
		{"additional kanji and symbols", []byte{0x75, 0x2F, 0x7A, 0x50, 0x7A, 0x27, 0x76, 0x6C, 0x7C, 0x3A}, "𠮷🅊" + r + r + r},
		{"unassigned rows", []byte{0x29, 0x21, 0x2F, 0x7E, 0x77, 0x21, 0x74, 0x7E}, r + r + r + r},
		{"JIS0208.TXT mappings", []byte{0x21, 0x40, 0x21, 0x41, 0x21, 0x42, 0x21, 0x5D, 0x21, 0x71, 0x21, 0x72, 0x22, 0x4C}, "＼〜‖−¢£¬"},
		{"unassigned JIS X 0208 cell", []byte{0x22, 0x2F}, r},
		// Controls.
		{"APR", []byte{0xA2, 0x0D, 0xA2}, "あ\nあ"},
		{"dropped C0", []byte{0x00, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x18, 0x1E, 0x1F, 0xA2}, "あ"},
		{"PAPF and APS", []byte{0x16, 0x40, 0x1C, 0x41, 0x7F, 0xA2}, "あ"},
		{"colors and sizes", []byte{0x80, 0x87, 0x8B, 0x60, 0x8B, 0x64, 0xA2}, "あ"},
		{"one-parameter C1", []byte{0x91, 0x40, 0x91, 0x4F, 0x93, 0x42, 0x94, 0x45, 0x97, 0x4F, 0x98, 0x7F, 0xA2}, "あ"},
		{"COL and CDC", []byte{0x90, 0x48, 0x90, 0x7F, 0x90, 0x20, 0x4F, 0x92, 0x40, 0x92, 0x4F, 0x92, 0x20, 0x4A, 0xA2}, "あ"},
		{"SPL, STL", []byte{0x99, 0x9A, 0xA2}, "あ"},
		{"CSI", []byte(
			"\x9B12 S" + "\x9B8;3;15 S" + "\x9B8;0;20;3 S" + "\x9B8;1;9; S" + // SWF
				"\x9B2 T" + "\x9B15 n" + "\x9B170;30 a" + "\x9B960;540 V" + "\x9B0;0 _" + "\x9B36;36 W" + // CCC, RCS, ACPS, SDF, SDP, SSM
				"\x9B[" + "\x9B\\" + "\x9B4 X" + "\x9B24 Y" + "\x9B10;20 B" + "\x9B1 ]" + "\x9B3;0715 ^" + // PLD, PLU, SHS, SVS, GSM, GAA, SRC
				"\x9B9;3;15 b" + "\x9B0 e" + "\x9B1;0000 c" + "\x9B2;0715 c" + "\x9B0 c" + "\x9B3 c" + "\x9B3 d" + "\x9B1 f" + "\x9B0 h" + "\x9B5 i" + "\x9Bo" + // TCC, CFS, ORN, MDF, XCS, PRA, ACS, SCS
				"\xA2"), "あ"},
		{"TIME", []byte{0x9D, 0x20, 0x7F, 0x9D, 0x28, 0x43, 0xA2}, "あ"},
	} {
		got, ok := Decode(tc.in)
		if !ok || got != tc.want {
			t.Errorf("%s: Decode(% x) = %q, %v; want %q", tc.name, tc.in, got, ok, tc.want)
		}
	}
}

func TestDecodeRejects(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []byte
	}{
		{"0xA0", []byte{0xA0}},
		{"0xFF", []byte{0xFF}},
		{"undefined C0", []byte{0x01}},
		{"undefined C1", []byte{0x8C}},
		{"MACRO", []byte{0x95, 0x40}},
		{"truncated 2-byte character", []byte{0x30}},
		{"GR second byte in GL", []byte{0x30, 0xA1}},
		{"GL second byte in GR", []byte{esc, 0x24, 0x29, 0x42, esc, 0x7E, 0xB0, 0x21}},
		{"second byte above the range", []byte{0x30, 0x7F}},
		{"ESC at the end", []byte{esc}},
		{"unknown escape", []byte{esc, 0x41}},
		{"ESC 0x24 at the end", []byte{esc, 0x24}},
		{"designation without final byte", []byte{esc, 0x28}},
		{"DRCS without final byte", []byte{esc, 0x28, 0x20}},
		{"1-byte DRCS-0", []byte{esc, 0x28, 0x20, 0x40}},
		{"2-byte DRCS-1", []byte{esc, 0x24, 0x28, 0x20, 0x41}},
		{"unknown 1-byte set", []byte{esc, 0x28, 0x42}},
		{"unknown 2-byte set", []byte{esc, 0x24, 0x4A}},
		{"PAPF without parameter", []byte{0x16}},
		{"PAPF with a parameter below 0x40", []byte{0x16, 0x00, 0xA2}},
		{"APS with one parameter", []byte{0x1C, 0x41}},
		{"APS with a parameter above 0x7F", []byte{0x1C, 0x41, 0xA2}},
		{"FLC without parameter", []byte{0x91}},
		{"SZX with an undefined size", []byte{0x8B, 0x42, 0xA2}},
		{"FLC with a GR byte", []byte{0x91, 0xA2}},
		{"FLC with NUL", []byte{0x91, 0x00, 0xA2}},
		{"POL above 0x42", []byte{0x93, 0x43, 0xA2}},
		{"WMM with an undefined mode", []byte{0x94, 0x41, 0xA2}},
		{"HLC above 0x4F", []byte{0x97, 0x50, 0xA2}},
		{"RPC below 0x40", []byte{0x98, 0x3F, 0xA2}},
		{"COL without parameter", []byte{0x90}},
		{"COL below 0x48", []byte{0x90, 0x47, 0xA2}},
		{"COL 0x20 without parameter", []byte{0x90, 0x20}},
		{"COL palette above 0x4F", []byte{0x90, 0x20, 0x50, 0xA2}},
		{"CDC without parameter", []byte{0x92}},
		{"CDC with an undefined value", []byte{0x92, 0x41, 0xA2}},
		{"CDC replacing conceal above 0x4A", []byte{0x92, 0x20, 0x4B, 0xA2}},
		{"unterminated CSI", []byte{0x9B, 0x31}},
		{"CSI with an invalid byte", []byte{0x9B, 0x7F}},
		{"undefined CSI final byte", []byte{0x9B, 0x40, 0xA2}},
		{"SWF without its intermediate character", []byte("\x9B7S\xA2")},
		{"SWF in the long form, not horizontal", []byte("\x9B7;3;15 S\xA2")},
		{"SWF with an undefined size", []byte("\x9B8;2;15 S\xA2")},
		{"CCC with an undefined mode", []byte("\x9B1 T\xA2")},
		{"ACPS with one coordinate", []byte("\x9B170 a\xA2")},
		{"PLD with a parameter", []byte("\x9B1[\xA2")},
		{"SRC with a short color", []byte("\x9B3;071 ^\xA2")},
		{"TCC with an undefined direction", []byte("\x9B9;4;15 b\xA2")},
		{"ACS with an undefined value", []byte("\x9B6 i\xA2")},
		{"SWF with an undefined format", []byte("\x9B13 S\xA2")},
		{"RCS with an undefined color", []byte("\x9B16 n\xA2")},
		{"ORN hemming without a color", []byte("\x9B1 c\xA2")},
		{"ORN shade without a color", []byte("\x9B2 c\xA2")},
		{"CSI with a colon", []byte("\x9B1: d\xA2")},
		{"TIME without parameter", []byte{0x9D}},
		{"TIME with an unsupported mode", []byte{0x9D, 0x29, 0x41}},
		{"TIME without its second parameter", []byte{0x9D, 0x20}},
		{"TIME wait below 0x40", []byte{0x9D, 0x20, 0x00, 0xA2}},
		{"TIME mode above 0x43", []byte{0x9D, 0x28, 0x44, 0xA2}},
	} {
		if got, ok := Decode(tc.in); ok {
			t.Errorf("%s: Decode(% x) = %q, want rejected", tc.name, tc.in, got)
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte{0x0E, 0x45, 0x52, 0x42, esc, 0x7C, 0xC6, 0xEC, 0xD3, 0x31})
	f.Add([]byte{esc, 0x29, 0x49, 0x0E, 0x57, 0x3C, 0x0F, 0x7A, 0x56, 0x75, 0x2F, 0x19, 0x24})
	f.Add([]byte{esc, 0x24, 0x2A, 0x3B, 0xFA, 0xD6, 0x9B, 0x31, 0x53, 0x90, 0x20, 0x41})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		// An SI string has a one-byte length.
		if len(data) > 255 {
			return
		}
		if text, ok := Decode(data); ok && !utf8.ValidString(text) {
			t.Fatalf("decoded % x to invalid UTF-8 %q", data, text)
		}
	})
}
