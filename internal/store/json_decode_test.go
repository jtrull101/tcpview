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
	clear(scratch.data[:])
	if (ref == nil) != (err == nil) || err == nil && !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %d bytes (%v), reference %d (%v)", len(got.Raw), err, len(want.Raw), ref)
	}
}

// TestJSONFlowChanges compares consecutive frames with independent standard decodes after scanner reuse.
func TestJSONFlowChanges(t *testing.T) {
	t.Parallel()
	const payloadSize = 1024
	first := archivePacket(time.Unix(42, 0).UTC(), "first")
	first.Raw, first.Length = bytes.Repeat([]byte{1}, payloadSize), payloadSize
	first.LinkType, first.HasLinkType = 1, true
	second := first
	second.Time = first.Time.Add(time.Nanosecond)
	second.Raw, second.Summary = bytes.Repeat([]byte{2}, payloadSize), "next"
	encode := func(p Packet) string {
		t.Helper()
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	prior, next := encode(first), encode(second)
	const stamp = "1970-01-01T00:00:42.000000001Z"
	beforeSummary, _, _ := strings.Cut(next, `"next"`)
	for _, tc := range []struct {
		name, token, replacement string
		reuse                    bool
	}{
		{"new payload", stamp, stamp, true},
		{"new zone", stamp, "1970-01-01T03:00:42+03:00", true},
		{"empty summary", `"next"`, `""`, true},
		{"null summary", `"next"`, "null", true},
		{"escaped summary", `"next"`, `"a\\b\"\u003e"`, true},
		{"changed interface", "eth0", "eth1", false},
		{"changed source", "10.0.0.1", "10.0.0.3", false},
		{"changed port", "1234", "5432", false},
		{"changed length", "1024", "2048", false},
		{"changed link", `"LinkType":1`, `"LinkType":113`, false},
		{"unknown link", `,"HasLinkType":true`, "", false},
		{"second time", `"next"`, `"next","Time":"2026-01-01T00:00:00Z"`, false},
		{"second summary", `"next"`, `"next","summary":"last"`, false},
		{"second raw", `"LinkType":1`, `"Raw":"AQ==","LinkType":1`, false},
		{"missing fields", beforeSummary, `{"Time":"` + stamp + `"`, false},
		{"missing time key", `{"Time":"`, "", false},
		{"invalid time", stamp, "bad clock", false},
		{"broken closing quote", stamp + `"`, stamp, false},
		{"invalid summary", `"next"`, `"unterminated`, false},
		{"object summary", `"next"`, "{}", false},
		{"bad Base64", `"Raw":"A`, `"Raw":"!`, true},
		{"trailing data", "}", "} x", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if !strings.Contains(next, tc.token) {
				t.Fatalf("missing fixture token %q", tc.token)
			}
			var decoder jsonLineBuffer
			checkJSONLine(t, &decoder, []byte(prior))
			buf := []byte(prior)
			got, err := decoder.decode(buf)
			if err != nil || !reflect.DeepEqual(got, first) {
				t.Fatalf("first frame mismatch: %v", err)
			}
			if decoder.previous.Raw != nil || decoder.previous.Summary != "" || !reflect.DeepEqual(decoder.input, Packet{}) {
				t.Fatal("retained frame data")
			}
			line := append(buf[:0], strings.Replace(next, tc.token, tc.replacement, 1)...)
			prefix, rest, _ := bytes.Cut(line, []byte(`,"Raw":"`))
			_, tail, _ := bytes.Cut(rest, []byte{'"'})
			var candidate Packet
			if reused := decoder.reuseFields(prefix, tail, &candidate); reused != tc.reuse {
				t.Fatalf("reused fields %t, want %t", reused, tc.reuse)
			}
			checkJSONLine(t, &decoder, line)
			clear(line)
			checkJSONLine(t, &decoder, []byte(next))
			checkJSONLine(t, &decoder, []byte(`{"Length":1}`))
			if !reflect.DeepEqual(decoder.input, Packet{}) {
				t.Fatal("fallback retained the last decoded packet")
			}
			if !reflect.DeepEqual(got, first) {
				t.Fatal("later frame changed an earlier packet")
			}
		})
	}
}

// FuzzArchiveDecoder keeps a long payload in every case while varying its framing and contents.
func FuzzArchiveDecoder(f *testing.F) {
	f.Add(`{"Length":1024,"Raw":"`, "", `"}`)
	f.Add(`{"other":{"Length":0,"Raw":"`, "\r", `"}}`)
	f.Add(`{"Summary":"text","Raw":"`, "AQ==", `","HasLinkType":true}`)
	f.Add(`{"Raw":"","raw":"`, `\n`, `","Raw":null}`)
	seed := archivePacket(time.Unix(42, 0).UTC(), "old")
	seed.Raw = bytes.Repeat([]byte{1}, 1024)
	first := appendLiveLine(nil, &seed)
	start, _, _ := bytes.Cut(first, []byte(`,"Raw":"`))
	f.Add(string(start)+`,"Raw":"`, "", `"}`)
	f.Fuzz(func(t *testing.T, prefix, extra, suffix string) {
		var scratch jsonLineBuffer
		const size = 1024
		checkJSONLine(t, &scratch, []byte(prefix+strings.Repeat("A", size)+extra+suffix))
		var repeated jsonLineBuffer
		for range 2 {
			if _, err := repeated.decode(bytes.TrimSuffix(first, []byte{'\n'})); err != nil {
				t.Fatal(err)
			}
		}
		checkJSONLine(t, &repeated, []byte(prefix+strings.Repeat("A", size)+extra+suffix))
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

// BenchmarkJSONFlowReader includes changing timestamps, payloads and summaries in each scan.
func BenchmarkJSONFlowReader(b *testing.B) {
	const count = 512
	const size = 1024
	for _, tc := range []struct {
		name           string
		summary, mixed bool
	}{
		{"no summary", false, false}, {"one flow", true, false}, {"changing flow", true, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			frame := archivePacket(time.Unix(1700000000, 0).UTC(), "")
			frame.Raw = make([]byte, size)
			frame.Length, frame.LinkType, frame.HasLinkType = size, 1, true
			var lines []byte
			for range count {
				frame.Time = frame.Time.Add(time.Microsecond)
				frame.Raw[0]++
				if tc.mixed {
					frame.SrcPort++
				}
				if tc.summary {
					frame.Summary = frame.String()
				}
				lines = appendLiveLine(lines, &frame)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(lines)))
			window := &packetWindow{to: frame.Time, reserved: count}
			for b.Loop() {
				packets, skipped, err := decodeSection("capture.jsonl", bytes.NewReader(lines), nil, window)
				if err != nil || skipped != 0 || len(packets) != count || !reflect.DeepEqual(packets[count-1], frame) {
					b.Fatalf("read %d frames with %d skipped and error %v", len(packets), skipped, err)
				}
			}
		})
	}
}
