package store

import (
	"encoding/base64"
	"strconv"
)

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
		dst = base64.StdEncoding.AppendEncode(append(dst, '"'), p.Raw)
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
