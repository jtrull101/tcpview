package store

import (
	"encoding/base64"
	"encoding/binary"
	"slices"
	"strconv"
)

// Each 12-bit half of a Base64 input group determines two output characters.
const (
	base64PairBits   = 12
	base64PairCount  = 1 << base64PairBits
	base64GroupBytes = 3
	halfByteBits     = 4
)

var base64Pairs = makeBase64Pairs()

// makeBase64Pairs derives the packed character pairs from the standard alphabet.
func makeBase64Pairs() [base64PairCount]uint16 {
	var table [base64PairCount]uint16
	var input [base64GroupBytes]byte
	var encoded [4]byte
	for i := range uint16(base64PairCount) {
		binary.BigEndian.PutUint16(input[:], i<<halfByteBits)
		base64.StdEncoding.Encode(encoded[:], input[:])
		table[i] = binary.LittleEndian.Uint16(encoded[:])
	}
	return table
}

// appendPayload reserves the full output and delegates the final short read and padding.
func appendPayload(dst, raw []byte) []byte {
	dst = slices.Grow(dst, base64.StdEncoding.EncodedLen(len(raw)))
	dst, tail := appendPayloadBlocks(dst, raw)
	return base64.StdEncoding.AppendEncode(dst, tail)
}

// appendPayloadBlocks consumes six bytes per eight-byte read and returns the unconsumed suffix.
func appendPayloadBlocks(dst, raw []byte) ([]byte, []byte) {
	const (
		readBytes  = 8
		blockBytes = 6 // Four 12-bit fields consume 48 bits of each read.
		pairBits   = 16
		mask       = base64PairCount - 1
		first      = 64 - base64PairBits
		second     = first - base64PairBits
		third      = second - base64PairBits
		fourth     = third - base64PairBits
	)
	for len(raw) >= readBytes {
		// Each 12-bit field selects two characters. The low 16 bits belong to the next read.
		word := binary.BigEndian.Uint64(raw)
		a := uint64(base64Pairs[word>>first])
		b := uint64(base64Pairs[(word>>second)&mask])
		c := uint64(base64Pairs[(word>>third)&mask])
		d := uint64(base64Pairs[(word>>fourth)&mask])
		dst = binary.LittleEndian.AppendUint64(dst, a|b<<pairBits|c<<(2*pairBits)|d<<(3*pairBits))
		raw = raw[blockBytes:]
	}
	return dst, raw
}

// appendLiveText accepts ordinary ASCII summaries, including the escaped direction marker.
// Delegate other JSON escaping and invalid UTF-8 handling to encoding/json.
func appendLiveText(dst []byte, text string) []byte {
	const firstPrintable = ' '
	for i := range len(text) {
		c := text[i]
		switch {
		case c == '>':
			dst = append(dst, `\u003e`...)
		case c < firstPrintable, c >= 0x80, c == '"', c == '\\', c == '<', c == '&':
			return nil
		default:
			dst = append(dst, c)
		}
	}
	return dst
}

// appendLiveLine encodes the common capture shape. A nil result requests the standard encoder.
func appendLiveLine(dst []byte, p *Packet) []byte {
	// AppendTo and MarshalText both leave missing addresses empty. Zones may need JSON escaping.
	if p.SrcIP.Zone() != "" || p.DstIP.Zone() != "" {
		return nil
	}
	dst, err := p.Time.AppendText(append(dst, `{"Time":"`...))
	if err != nil {
		return nil
	}
	dst = appendLiveText(append(dst, `","Iface":"`...), p.Iface)
	if dst == nil {
		return nil
	}
	dst = p.SrcIP.AppendTo(append(dst, `","SrcIP":"`...))
	dst = p.DstIP.AppendTo(append(dst, `","DstIP":"`...))
	dst = strconv.AppendUint(append(dst, `","SrcPort":`...), uint64(p.SrcPort), 10)
	dst = strconv.AppendUint(append(dst, `,"DstPort":`...), uint64(p.DstPort), 10)
	dst = appendLiveText(append(dst, `,"Proto":"`...), string(p.Proto))
	if dst == nil {
		return nil
	}
	dst = strconv.AppendInt(append(dst, `","Length":`...), int64(p.Length), 10)
	dst = appendLiveText(append(dst, `,"Summary":"`...), p.Summary)
	if dst == nil {
		return nil
	}
	dst = append(dst, `","Raw":`...)
	if p.Raw == nil {
		dst = append(dst, "null"...)
	} else {
		dst = appendPayload(append(dst, '"'), p.Raw)
		dst = append(dst, '"')
	}
	if p.LinkType != 0 {
		dst = strconv.AppendUint(append(dst, `,"LinkType":`...), uint64(p.LinkType), 10)
	}
	if p.HasLinkType {
		dst = append(dst, `,"HasLinkType":true`...)
	}
	if p.MetadataOnly {
		dst = append(dst, `,"MetadataOnly":true`...)
	}
	return append(dst, '}', '\n')
}
