package store

import (
	"encoding/base64"
	"encoding/binary"
	"slices"
	"strconv"
)

// Each 12-bit half of a Base64 input group determines two output characters.
const (
	base64PairCount  = 1 << 12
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

// appendPayload encodes full triples with two lookups and delegates padding to the standard library.
func appendPayload(dst, raw []byte) []byte {
	dst = slices.Grow(dst, base64.StdEncoding.EncodedLen(len(raw)))
	for range len(raw) / base64GroupBytes {
		high := base64Pairs[binary.BigEndian.Uint16(raw)>>halfByteBits]
		low := base64Pairs[binary.BigEndian.Uint16(raw[1:])&(base64PairCount-1)]
		dst = binary.LittleEndian.AppendUint32(dst, uint32(high)|uint32(low)<<16)
		raw = raw[base64GroupBytes:]
	}
	return base64.StdEncoding.AppendEncode(dst, raw)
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
	if p.SrcIP.Zone() != "" || p.DstIP.Zone() != "" || !p.SrcIP.IsValid() || !p.DstIP.IsValid() {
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
