package ui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const frameBytes = 1024
const retainedWindow = 100 * time.Millisecond

// udpPattern selects a reproducible UDP fixture.
type udpPattern uint8

const (
	numberedUDP udpPattern = iota
	entropyUDP
	sequenceBytes = 8
)

// fill supports random access because retention removes the beginning of the stream.
func (pattern udpPattern) fill(payload *[frameBytes]byte, sequence uint64) {
	const bodyBytes = frameBytes - sequenceBytes
	if pattern == entropyUDP {
		var seed [32]byte
		binary.BigEndian.PutUint64(seed[:], sequence)
		if n, err := rand.NewChaCha8(seed).Read(payload[:bodyBytes]); err != nil || n != bodyBytes {
			panic(fmt.Sprintf("test payload %d of %d bytes: %v", n, bodyBytes, err))
		}
	} else {
		clear(payload[:bodyBytes])
	}
	binary.BigEndian.PutUint64(payload[bodyBytes:], sequence)
}

// matches regenerates a complete fixture, including the bytes preceding its sequence.
func (pattern udpPattern) matches(payload []byte, sequence uint64) bool {
	var expected [frameBytes]byte
	pattern.fill(&expected, sequence)
	return bytes.Equal(payload, expected[:])
}

// retainedEnd determines the inclusive end of the archive verification window.
func retainedEnd(start time.Time, planned, elapsed time.Duration) time.Time {
	return start.Add(max(planned, elapsed))
}

// verifyRetainedUDP checks a contiguous suffix of the fixture in small inclusive time windows.
func (pattern udpPattern) verifyRetainedUDP(reader *store.ArchiveReader, start, end time.Time, total uint64) (int, error) {
	return pattern.scanRetainedUDP(reader, start, end, total, nil)
}

// scanRetainedUDP optionally feeds each validated frame to the full replay verifier.
func (pattern udpPattern) scanRetainedUDP(reader *store.ArchiveReader, start, end time.Time, total uint64, observe func(store.Packet) error) (int, error) {
	read := reader.Snapshot()
	var next uint64
	count := 0
	for from := start; !from.After(end); {
		to := from.Add(retainedWindow - time.Nanosecond)
		if to.After(end) {
			to = end
		}
		frames, err := read(from, to)
		if err != nil {
			return count, err
		}
		for _, frame := range frames {
			if frame.Proto != store.ProtoUDP || len(frame.Raw) < frameBytes {
				return count, fmt.Errorf("invalid retained datagram at %d", count)
			}
			payload := frame.Raw[len(frame.Raw)-frameBytes:]
			observed := binary.BigEndian.Uint64(payload[frameBytes-sequenceBytes:])
			if count == 0 {
				next = observed
			}
			if observed != next {
				return count, fmt.Errorf("unexpected retained sequence %d, want %d", observed, next)
			}
			if next >= total || !pattern.matches(payload, next) {
				return count, fmt.Errorf("unexpected retained payload at sequence %d", next)
			}
			if observe != nil {
				if err := observe(frame); err != nil {
					return count, fmt.Errorf("compare sequence %d: %w", observed, err)
				}
			}
			next++
			count++
		}
		from = to.Add(time.Nanosecond)
	}
	if next != total {
		return count, fmt.Errorf("retained sequence ends before %d", total)
	}
	return count, nil
}

// TestRetainedUDP exercises actual segment reads across adjacent windows and equal timestamps.
func TestRetainedUDP(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		pattern udpPattern
	}{{"numbered", numberedUDP}, {"entropy", entropyUDP}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.pattern.checkRetainedUDP(t)
		})
	}
}

// checkRetainedUDP exercises the selected payload distribution against disk.
func (pattern udpPattern) checkRetainedUDP(t *testing.T) {
	t.Helper()
	const total = 5
	for _, tc := range []struct {
		name   string
		ids    []uint64
		damage func([]byte) []byte
		want   string
	}{
		{"expired prefix", []uint64{2, 3, 4}, nil, ""},
		{"empty", nil, nil, "ends before"},
		{"gap", []uint64{1, 3, 4}, nil, "unexpected retained sequence 3, want 2"},
		{"duplicate", []uint64{3, 3, 4}, nil, "unexpected retained sequence 3, want 4"},
		{"missing tail", []uint64{2, 3}, nil, "ends before"},
		{"out of range", []uint64{5}, nil, "unexpected retained"},
		{"corrupt body", []uint64{4}, func(raw []byte) []byte { raw[0]++; return raw }, "unexpected retained payload at sequence 4"},
		{"short", []uint64{4}, func(raw []byte) []byte { return raw[1:] }, "invalid retained"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: store.NewArchiveSession()})
			if err != nil {
				t.Fatal(err)
			}
			start := time.Unix(42, 0)
			end := start.Add(retainedWindow)
			for i, id := range tc.ids {
				var payload [frameBytes]byte
				pattern.fill(&payload, id)
				raw := payload[:]
				if tc.damage != nil {
					raw = tc.damage(raw)
				}
				at := end
				if i == 0 {
					at = end.Add(-time.Nanosecond)
				}
				if err := writer.Write(store.Packet{Time: at, Proto: store.ProtoUDP, Raw: raw}); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := pattern.verifyRetainedUDP(store.NewArchiveReader(dir), start, end, total)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("want %q got %v", tc.want, err)
				}
			} else if err != nil || got != len(tc.ids) {
				t.Fatalf("read %d: %v", got, err)
			}
		})
	}
}

// TestRetainedUDPRecovery rejects an unreadable segment even if its remaining frames form a valid suffix.
func TestRetainedUDPRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		pattern udpPattern
	}{{"numbered", numberedUDP}, {"entropy", entropyUDP}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.pattern.checkRetainedUDPRecovery(t)
		})
	}
}

// checkRetainedUDPRecovery exercises the selected payload distribution against disk.
func (pattern udpPattern) checkRetainedUDPRecovery(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	at := time.Unix(42, 0)
	writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: store.NewArchiveSession()})
	if err != nil {
		t.Fatal(err)
	}
	var payload [frameBytes]byte
	pattern.fill(&payload, 0)
	if err := writer.Write(store.Packet{Time: at, Proto: store.ProtoUDP, Raw: payload[:]}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one segment: %v", err)
	}
	path := filepath.Join(dir, files[0].Name())
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replace := func(content []byte) func() {
		return func() {
			if err := os.WriteFile(path, content, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	reader := store.NewArchiveReader(dir)
	run := chaos.Builder{Name: "corrupt line before intact suffix", Faults: []chaos.Fault{{
		Inject: replace(append([]byte("{\n"), data...)), Remediate: replace(data),
	}}, During: []func(*testing.T){func(t *testing.T) {
		_, err := pattern.verifyRetainedUDP(reader, at, at, 1)
		var damaged *store.CorruptLinesError
		if !errors.As(err, &damaged) || damaged.Lines != 1 {
			t.Fatalf("expected one corrupt line: %v", err)
		}
	}}, After: []func(*testing.T){func(t *testing.T) {
		if count, err := pattern.verifyRetainedUDP(reader, at, at, 1); err != nil || count != 1 {
			t.Fatalf("recovered %d frames: %v", count, err)
		}
	}}}.Build()
	run(t)
}

// TestUDPPatterns checks body diversity, reproducible random access and buffer reuse.
func TestUDPPatterns(t *testing.T) {
	t.Parallel()
	var first, second, again [frameBytes]byte
	const last = 6_000_000 - 1
	entropyUDP.fill(&first, 0)
	entropyUDP.fill(&second, last)
	entropyUDP.fill(&again, 0)
	const body = frameBytes - sequenceBytes
	if first != again || bytes.Equal(first[:body], second[:body]) || binary.BigEndian.Uint64(second[body:]) != last {
		t.Fatal("sequence did not select a distinct reproducible payload")
	}
	numberedUDP.fill(&second, 0)
	if second != [frameBytes]byte{} || second == first {
		t.Fatal("zero fixture contaminated or random body missing")
	}
}

// TestRetainedUDPOverrun distinguishes a delayed final frame from a missing or damaged one.
func TestRetainedUDPOverrun(t *testing.T) {
	t.Parallel()
	const planned = retainedWindow
	const elapsed = planned + time.Nanosecond
	for _, tc := range []struct {
		name             string
		missing, corrupt bool
		want             string
	}{
		{"late intact", false, false, ""},
		{"late corrupt", false, true, "unexpected retained payload"},
		{"missing", true, false, "ends before"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Session: store.NewArchiveSession()})
			if err != nil {
				t.Fatal(err)
			}
			start := time.Unix(42, 0)
			for id, at := range []time.Duration{planned, elapsed} {
				if id == 1 && tc.missing {
					break
				}
				var raw [frameBytes]byte
				entropyUDP.fill(&raw, uint64(id))
				if id == 1 && tc.corrupt {
					raw[0]++
				}
				if err := writer.Write(store.Packet{Time: start.Add(at), Proto: store.ProtoUDP, Raw: raw[:]}); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			count, err := entropyUDP.verifyRetainedUDP(store.NewArchiveReader(dir), start, retainedEnd(start, planned, elapsed), 2)
			if tc.want == "" {
				if err != nil || count != 2 {
					t.Fatalf("read %d: %v", count, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %s, got %v", tc.want, err)
			}
		})
	}
}

// TestRetainedEnd preserves the planned inspection window even when capture finishes early.
func TestRetainedEnd(t *testing.T) {
	t.Parallel()
	start := time.Unix(42, 0)
	for _, tc := range []struct {
		name          string
		elapsed, want time.Duration
	}{
		{"early", retainedWindow - time.Nanosecond, retainedWindow},
		{"exact", retainedWindow, retainedWindow},
		{"late", retainedWindow + time.Nanosecond, retainedWindow + time.Nanosecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := retainedEnd(start, retainedWindow, tc.elapsed).Sub(start); got != tc.want {
				t.Fatalf("window %v, want %v", got, tc.want)
			}
		})
	}
}

// TestLivePayload checks expired-prefix corruption independently of archive readback.
func TestLivePayload(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		pattern udpPattern
	}{
		{"numbered", numberedUDP}, {"entropy", entropyUDP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var frame [frameBytes]byte
			tc.pattern.fill(&frame, 0)
			if !tc.pattern.matches(frame[:], 0) || tc.pattern.matches(frame[1:], 0) || tc.pattern.matches(frame[:], 1) {
				t.Fatal("incorrect payload length or sequence validation")
			}
			for i := range frame {
				frame[i] ^= 1
				if tc.pattern.matches(frame[:], 0) {
					t.Fatalf("missed corruption at byte %d", i)
				}
				frame[i] ^= 1
			}
			if !tc.pattern.matches(frame[:], 0) {
				t.Fatal("restored frame was rejected")
			}
		})
	}
}

// TestRetainedObserver preserves the failing sequence and the underlying comparison error.
func TestRetainedObserver(t *testing.T) {
	t.Parallel()
	at := time.Unix(42, 0)
	dir := t.TempDir()
	a, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	const seq = 7
	var payload [frameBytes]byte
	entropyUDP.fill(&payload, seq)
	if err := errors.Join(a.Write(store.Packet{Time: at, Raw: payload[:], Proto: store.ProtoUDP}), a.Close()); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("comparison failed")
	reader := store.NewArchiveReader(dir)
	count, err := entropyUDP.scanRetainedUDP(reader, at, at, seq+1, func(store.Packet) error { return failure })
	if count != 0 || !errors.Is(err, failure) || !strings.Contains(err.Error(), "sequence 7:") {
		t.Fatalf("observer failure at %d: %v", count, err)
	}
	if count, err := entropyUDP.verifyRetainedUDP(reader, at, at, seq+1); err != nil || count != 1 {
		t.Fatalf("recovery %d: %v", count, err)
	}
}
