// Command generate_arib_sdt writes a short, deterministic transport stream
// whose SDT names its services in ARIB STD-B24 8-unit code, the text coding of
// Japanese ISDB broadcasts. It is built from scratch: no broadcast content is
// used, and the elementary streams are filler.
//
// The stream has two programs: program_number 1 (PMT PID 0x1001, MPEG-2 video
// on PID 0x0101) and program_number 2 (PMT PID 0x1002, MPEG-2 video on PID
// 0x0102); each video PID carries its program's PCR. The SDT actual
// (transport_stream_id 0x7FE8 and original_network_id 0x7880, the first value
// ARIB assigns to terrestrial networks) names both services. Every packet
// occupies one 20 ms slot of a constant-rate multiplex; there are 250 slots
// (5 s). In each run of ten slots, slot 0 carries the PAT, slot 1 the PMT of
// program 1, slot 2 the PMT of program 2 and slot 3 the SDT; the odd slots
// from 5 carry a video PES packet of program 1 and the even slots from 4 one
// of program 2, each with a PCR and a PTS 100 ms after it.
//
// The names exercise the code sets and invocations of STD-B24 (the bytes and
// their meaning are in serviceNames):
//
//   - service 1: "試験ほうそうテレビ１" (Kanji, Hiragana in GR, Katakana
//     locked into GR with LS3R, full-width alphanumeric with LS1) from provider
//     "ARIB Test" (alphanumeric in middle size: half width);
//   - service 2: "ﾗｼﾞｵ🈑🅊𠮷い" (JIS X 0201 Katakana designated to G1,
//     the additional symbols [字] and [HV], the additional Kanji 85-15 and a
//     Hiragana character single-shifted with SS2) from provider "放送".
//
// With -m2ts, each packet gets a 4-byte TP_extra_header whose
// arrival_time_stamp advances by one 20 ms slot per packet. With -trailer,
// each packet is followed by a 16-byte trailer, making 204-byte packets; the
// trailer is deterministic filler that is never a sync byte.
package main

import (
	"flag"
	"fmt"
	"os"
)

const (
	tsPacketSize      = 188
	slots             = 250
	transportStreamID = 0x7FE8
	originalNetworkID = 0x7880
	// slot90 is one 20 ms slot of the 90 kHz clock.
	slot90 = 20 * 90
	// ptsLead90 is the lead of every PTS over its slot's clock.
	ptsLead90 = 100 * 90
)

var programs = []struct {
	number, pmtPid, videoPid uint16
}{
	{1, 0x1001, 0x0101},
	{2, 0x1002, 0x0102},
}

// serviceNames are the service_provider_name and service_name of each
// program, encoded by hand from the code tables of STD-B24. The initial state
// is G0 Kanji, G1 alphanumeric, G2 Hiragana and G3 Katakana, with G0 invoked
// into GL and G2 into GR.
var serviceNames = []struct {
	provider, name []byte
}{
	{
		provider: []byte{
			0x0E,                          // LS1: G1 (alphanumeric) into GL
			0x89,                          // MSZ: middle size, so half width
			'A', 'R', 'I', 'B', 0x20, 'T', // "ARIB T"
			'e', 's', 't', // "est"
		},
		name: []byte{
			0x3B, 0x6E, 0x38, 0x33, // Kanji 試 (27-78) and 験 (24-19) in GL
			0xDB, 0xA6, 0xBD, 0xA6, // Hiragana ほうそう in GR (G2)
			0x1B, 0x7C, // LS3R: G3 (Katakana) into GR
			0xC6, 0xEC, 0xD3, // Katakana テレビ
			0x0E, 0x31, // LS1, then 1 in normal size: full-width １
		},
	},
	{
		provider: []byte{
			0x4A, 0x7C, 0x41, 0x77, // Kanji 放 (42-92) and 送 (33-87)
		},
		name: []byte{
			0x1B, 0x29, 0x49, // designate JIS X 0201 Katakana to G1
			0x0E,                   // LS1: G1 into GL
			0x57, 0x3C, 0x5E, 0x35, // ﾗｼﾞｵ
			0x0F,       // LS0: G0 (Kanji) into GL
			0x7A, 0x56, // additional symbol 90-54 [字]
			0x7A, 0x50, // additional symbol 90-48 [HV]
			0x75, 0x2F, // additional Kanji 85-15 𠮷
			0x19, 0x24, // SS2: one Hiragana character い from G2 in GL
		},
	},
}

func crc32MPEG(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, b := range data {
		crc ^= uint32(b) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// section completes a PSI section: it fills in section_length and appends the
// CRC32. flags are the four bits before section_length (0xB0 for the PAT and
// PMT, 0xF0 for the SDT) and body is everything after the 3-byte header.
func section(tableID, flags byte, body []byte) []byte {
	length := len(body) + 4
	s := []byte{tableID, flags | byte(length>>8), byte(length)}
	s = append(s, body...)
	crc := crc32MPEG(s)
	return append(s, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
}

func patSection() []byte {
	body := []byte{
		transportStreamID >> 8, transportStreamID & 0xFF,
		0xC1,       // version 0, current_next_indicator 1
		0x00, 0x00, // section_number, last_section_number
	}
	for _, p := range programs {
		body = append(body, byte(p.number>>8), byte(p.number), 0xE0|byte(p.pmtPid>>8), byte(p.pmtPid))
	}
	return section(0x00, 0xB0, body)
}

func pmtSection(number, videoPid uint16) []byte {
	return section(0x02, 0xB0, []byte{
		byte(number >> 8), byte(number),
		0xC1,
		0x00, 0x00,
		0xE0 | byte(videoPid>>8), byte(videoPid), // PCR_PID
		0xF0, 0x00, // program_info_length 0
		0x02, 0xE0 | byte(videoPid>>8), byte(videoPid), 0xF0, 0x00,
	})
}

// sdtSection is the SDT actual (table_id 0x42) with one service_descriptor
// (service_type 0x01) per program.
func sdtSection() []byte {
	body := []byte{
		transportStreamID >> 8, transportStreamID & 0xFF,
		0xC1,
		0x00, 0x00,
		originalNetworkID >> 8, originalNetworkID & 0xFF,
		0xFF, // reserved_future_use
	}
	for i, p := range programs {
		names := serviceNames[i]
		descriptor := []byte{0x48, byte(3 + len(names.provider) + len(names.name)), 0x01, byte(len(names.provider))}
		descriptor = append(descriptor, names.provider...)
		descriptor = append(descriptor, byte(len(names.name)))
		descriptor = append(descriptor, names.name...)
		body = append(body,
			byte(p.number>>8), byte(p.number),
			0xFD,                                                 // EIT_schedule_flag 0, EIT_present_following_flag 1
			0x80|byte(len(descriptor)>>8), byte(len(descriptor)), // running_status 4
		)
		body = append(body, descriptor...)
	}
	return section(0x42, 0xF0, body)
}

func header(pid uint16, pusi bool, afc, cc byte) []byte {
	b1 := byte(pid >> 8)
	if pusi {
		b1 |= 0x40
	}
	return []byte{0x47, b1, byte(pid), afc<<4 | cc&0x0F}
}

func psiPacket(pid uint16, cc byte, s []byte) []byte {
	p := append(header(pid, true, 1, cc), 0x00) // pointer_field
	p = append(p, s...)
	for len(p) < tsPacketSize {
		p = append(p, 0xFF)
	}
	return p
}

// pcrBytes encodes a 27 MHz PCR as program_clock_reference_base (33 bits),
// 6 reserved bits and program_clock_reference_extension (9 bits).
func pcrBytes(pcr uint64) []byte {
	base, ext := pcr/300, pcr%300
	return []byte{
		byte(base >> 25), byte(base >> 17), byte(base >> 9), byte(base >> 1),
		byte(base<<7) | 0x7E | byte(ext>>8), byte(ext),
	}
}

// videoPacket is one TS packet with a PCR and a video PES packet with a PTS
// and 16 bytes of filler payload, padded with adaptation-field stuffing.
func videoPacket(pid uint16, cc byte, clock uint64) []byte {
	pts := clock + ptsLead90
	pes := []byte{
		0x00, 0x00, 0x01, 0xE0, 0x00, 0x00, 0x80, 0x80, 0x05,
		0x21 | byte(pts>>29)&0x0E, byte(pts >> 22), byte(pts>>14) | 0x01, byte(pts >> 7), byte(pts<<1) | 0x01,
	}
	for i := range 16 {
		pes = append(pes, byte(0xA0+i))
	}
	afLength := tsPacketSize - 4 - 1 - len(pes)
	af := append([]byte{byte(afLength), 0x10}, pcrBytes(clock*300)...)
	for len(af) < 1+afLength {
		af = append(af, 0xFF)
	}
	p := append(header(pid, true, 3, cc), af...)
	return append(p, pes...)
}

func generate() []byte {
	var out []byte
	var patCC, sdtCC byte
	pmtCC := make([]byte, len(programs))
	videoCC := make([]byte, len(programs))
	for slot := range slots {
		var p []byte
		switch k := slot % 10; k {
		case 0:
			p = psiPacket(0x0000, patCC, patSection())
			patCC++
		case 1, 2:
			prog := programs[k-1]
			p = psiPacket(prog.pmtPid, pmtCC[k-1], pmtSection(prog.number, prog.videoPid))
			pmtCC[k-1]++
		case 3:
			p = psiPacket(0x0011, sdtCC, sdtSection())
			sdtCC++
		default:
			i := 1 - slot%2 // odd slots: program 1, even slots: program 2
			p = videoPacket(programs[i].videoPid, videoCC[i], uint64(slot)*slot90)
			videoCC[i]++
		}
		out = append(out, p...)
	}
	return out
}

// m2ts prefixes every 188-byte packet with a TP_extra_header whose
// arrival_time_stamp advances by one slot per packet.
func m2ts(data []byte) []byte {
	out := make([]byte, 0, len(data)/tsPacketSize*(tsPacketSize+4))
	for i := 0; i+tsPacketSize <= len(data); i += tsPacketSize {
		ats := uint32(i/tsPacketSize*slot90*300) & 0x3FFFFFFF
		out = append(out, byte(ats>>24), byte(ats>>16), byte(ats>>8), byte(ats))
		out = append(out, data[i:i+tsPacketSize]...)
	}
	return out
}

// withTrailers follows every 188-byte packet with a 16-byte trailer, making
// 204-byte packets. The trailer of packet n is deterministic filler in
// 0x80..0xBF: never a sync byte, and not Reed-Solomon parity.
func withTrailers(data []byte) []byte {
	out := make([]byte, 0, len(data)/tsPacketSize*(tsPacketSize+16))
	for i := 0; i+tsPacketSize <= len(data); i += tsPacketSize {
		out = append(out, data[i:i+tsPacketSize]...)
		for k := range 16 {
			out = append(out, 0x80|byte((i/tsPacketSize+k)&0x3F))
		}
	}
	return out
}

func main() {
	output := flag.String("output", "", "output transport stream")
	asM2TS := flag.Bool("m2ts", false, "write 192-byte M2TS packets")
	withTrailer := flag.Bool("trailer", false, "write 204-byte packets: each TS packet followed by a 16-byte trailer")
	flag.Parse()
	if *output == "" || *asM2TS && *withTrailer {
		fmt.Fprintln(os.Stderr, "usage: generate_arib_sdt -output <out.ts> [-m2ts | -trailer]")
		os.Exit(2)
	}
	data := generate()
	if *asM2TS {
		data = m2ts(data)
	}
	if *withTrailer {
		data = withTrailers(data)
	}
	if err := os.WriteFile(*output, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
