package store

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestJSONLinePayload checks direct decoding and fallback against the reference decoder.
func TestJSONLinePayload(t *testing.T) {
	t.Parallel()
	const limit = 1024
	const head = `{"Summary":"","Raw":"`
	const tail = `"}`
	const tagged = `","LinkType":65535,"HasLinkType":true,"MetadataOnly":true}`
	const format = `{"Summary":"%s","Raw":"%s"}`
	fixed := len(head) + len(tail)
	// Keep the payload a multiple of four when varying the complete line size.
	boundary := func(size int) string {
		const encoded = 1000
		return fmt.Sprintf(format, strings.Repeat("a", size-fixed-encoded), strings.Repeat("A", encoded))
	}
	payload := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xfb, 0xff, 0, 1}, 256))
	normal := head + payload + tail
	for _, tc := range []struct {
		name, line string
		direct     bool
	}{
		{"exact line limit", boundary(limit), false},
		{"above line limit", boundary(limit + 1), true},
		{"full metadata buffer", fmt.Sprintf(format, strings.Repeat("s", limit-fixed), payload), true},
		{"large metadata", fmt.Sprintf(format, strings.Repeat("s", limit-fixed+1), payload), false},
		{"empty payload", head + tail, false},
		{"ordinary payload", normal, true},
		{"all trailing fields", head + payload + tagged, true},
		{"escaped summary", fmt.Sprintf(format, `quoted \"field\" \u003e`, payload), true},
		{"unknown trailing field", head + payload + `","Extension":true}`, false},
		{"ignored nested raw", `{"ignored":` + normal + `}`, false},
		{"superseded by null", head + payload + `","raw":null}`, false},
		{"second raw wins", head + payload + `","Raw":"AA=="}`, false},
		{"duplicate before", `{"Raw":"AQ==","Raw":"` + payload + tail, true},
		{"escaped data", head + `\u002b` + payload[1:] + tail, false},
		{"invalid metadata", `{"Length":"wrong","Raw":"` + payload + tail, false},
		{"bad alphabet", head + "!" + payload[1:] + tail, false},
		{"invalid padding", head + payload + "=" + tail, false},
		{"carriage return", head + "\r" + payload + tail, false},
		{"line break", head + "\n" + payload + tail, false},
		{"missing quote", head + payload + "}", false},
		{"no raw", `{"Summary":"` + payload + `"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var scratch jsonLineBuffer
			var packet Packet
			if direct := scratch.decodePayload([]byte(tc.line), &packet); direct != tc.direct {
				t.Errorf("direct payload decoding = %t, want %t", direct, tc.direct)
			}
			for _, line := range []string{normal, tc.line, normal} {
				checkJSONLine(t, &scratch, []byte(line))
			}
		})
	}
}

// checkJSONLine compares accepted values, rejection and storage ownership across scratch reuse.
func checkJSONLine(t *testing.T, scratch *jsonLineBuffer, line []byte) {
	t.Helper()
	var want Packet
	ref := json.Unmarshal(line, &want)
	got, err := scratch.decode(line)
	clear(scratch[:])
	if (ref == nil) != (err == nil) || err == nil && !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %d bytes (%v), reference %d (%v)", len(got.Raw), err, len(want.Raw), ref)
	}
}

// FuzzArchiveDecoder keeps a long payload in every case while varying its framing and contents.
func FuzzArchiveDecoder(f *testing.F) {
	f.Add(`{"Length":1024,"Raw":"`, "", `"}`)
	f.Add(`{"other":{"Length":0,"Raw":"`, "\r", `"}}`)
	f.Add(`{"Summary":"text","Raw":"`, "AQ==", `","HasLinkType":true}`)
	f.Add(`{"Raw":"","raw":"`, `\n`, `","Raw":null}`)
	f.Fuzz(func(t *testing.T, prefix, extra, suffix string) {
		var scratch jsonLineBuffer
		const size = 1024
		checkJSONLine(t, &scratch, []byte(prefix+strings.Repeat("A", size)+extra+suffix))
	})
}

// BenchmarkJSONReader measures complete archive scans at several frame sizes.
func BenchmarkJSONReader(b *testing.B) {
	const count = 512
	for _, size := range []int{64, 1024, 8192} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			var lines []byte
			frame := archivePacket(time.Unix(1, 123456789).UTC(), "")
			frame.Raw = make([]byte, size)
			for i := range frame.Raw {
				frame.Raw[i] = byte(i)
			}
			frame.Length, frame.LinkType, frame.HasLinkType = size, 1, true
			frame.Summary = frame.String()
			for range count {
				lines = appendLiveLine(lines, &frame)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(lines)))
			window := &packetWindow{to: frame.Time, reserved: count}
			for b.Loop() {
				packets, skipped, err := decodeSection("capture.jsonl", bytes.NewReader(lines), nil, window)
				if err != nil || skipped != 0 || len(packets) != count || !bytes.Equal(packets[count-1].Raw, frame.Raw) {
					b.Fatalf("read %d packets, skipped %d: %v", len(packets), skipped, err)
				}
			}
		})
	}
}
