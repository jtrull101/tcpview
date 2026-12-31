package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// syncArchivePath propagates errors from both the barrier and the final close.
func syncArchivePath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// syncArchive commits the segment data before its directory entry and keeps all errors.
func syncArchive(dir string, barrier func(string) error) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return errors.New("empty archive")
	}
	var failure error
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected archive entry %s", entry.Name())
		}
		failure = errors.Join(failure, barrier(filepath.Join(dir, entry.Name())))
	}
	return errors.Join(failure, barrier(dir))
}

// timedArchiveEnd counts the final barriers even when one fails.
func timedArchiveEnd(start time.Time, dir string, barrier func(string) error, now func() time.Time) (time.Duration, error) {
	err := syncArchive(dir, barrier)
	return now().Sub(start), err
}

// TestFullArchiveSync verifies barrier order, failure accounting and recovery on disk.
func TestFullArchiveSync(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"first", "last", "directory"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			paths := []string{filepath.Join(dir, "first"), filepath.Join(dir, "last"), dir}
			for _, name := range paths[:2] {
				if err := os.WriteFile(name, []byte("record"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			failure := errors.New("barrier failed")
			var broken bool
			check := func(t *testing.T) {
				t.Helper()
				var calls []string
				start := time.Unix(0, 0)
				now := start
				barrier := func(path string) error {
					calls = append(calls, path)
					now = now.Add(time.Second)
					if broken && (target == filepath.Base(path) || target == "directory" && path == dir) {
						return failure
					}
					return syncArchivePath(path)
				}
				elapsed, err := timedArchiveEnd(start, dir, barrier, func() time.Time { return now })
				if !slices.Equal(calls, paths) || elapsed != 3*time.Second || errors.Is(err, failure) != broken || !broken && err != nil {
					t.Fatalf("archive barriers %v elapsed %v: %v", calls, elapsed, err)
				}
			}
			scenario := chaos.Builder{Name: "failed " + target, Faults: []chaos.Fault{{Inject: func() { broken = true }, Remediate: func() { broken = false }}}, During: []func(*testing.T){check}, After: []func(*testing.T){check}}.Build()
			scenario(t)
		})
	}
}

// TestFullArchiveInputs rejects absent or empty directories and non-segment entries.
func TestFullArchiveInputs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if !errors.Is(syncArchivePath(missing), os.ErrNotExist) || !errors.Is(syncArchive(missing, syncArchivePath), os.ErrNotExist) {
		t.Fatal("missing archive accepted")
	}
	if err := syncArchive(dir, syncArchivePath); err == nil {
		t.Fatal("empty archive accepted")
	}
	if err := os.Mkdir(missing, 0700); err != nil {
		t.Fatal(err)
	}
	if err := syncArchive(dir, syncArchivePath); err == nil {
		t.Fatal("directory accepted as segment")
	}
}

// recordDigest hashes the live packet JSON fields including raw headers and payload.
// The generated loopback fixture uses UTF-8 text and has no offline-only fields.
type recordDigest struct {
	sum     hash.Hash
	encoder *json.Encoder
}

// newRecordDigest separates the comparison format from the binary archive codec.
func newRecordDigest() recordDigest {
	h := sha256.New()
	return recordDigest{h, json.NewEncoder(h)}
}

// add includes a record boundary and reports encoding failures to the trial.
func (d recordDigest) add(p store.Packet) error { return d.encoder.Encode(p) }

// verifyFullUDP requires every sequence from zero, including the prefix a rolling archive can evict.
func (pattern udpPattern) verifyFullUDP(reader *store.ArchiveReader, start, end time.Time, total int, expected []byte) (int, error) {
	replayed := newRecordDigest()
	count, err := pattern.scanRetainedUDP(reader, start, end, testsupport.Count(total), replayed.add)
	if err == nil && count != total {
		return count, fmt.Errorf("incomplete history: %d of %d", count, total)
	}
	if err == nil && !bytes.Equal(replayed.sum.Sum(nil), expected) {
		return count, errors.New("reopened records differ from live capture")
	}
	return count, err
}

// TestFullArchiveSequence compares a complete archive with a valid suffix and a corrupt stream.
func TestFullArchiveSequence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		ids      []uint64
		complete bool
	}{
		{"complete", []uint64{0, 1, 2}, true}, {"valid suffix", []uint64{1, 2}, false}, {"gap", []uint64{0, 2}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			a, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			at := time.Unix(11, 0)
			live := newRecordDigest()
			for _, id := range tc.ids {
				var body [frameBytes]byte
				entropyUDP.fill(&body, id)
				packet := store.Packet{Time: at, Raw: body[:], Proto: store.ProtoUDP}
				if err := live.add(packet); err != nil {
					t.Fatal(err)
				}
				if err := a.Write(packet); err != nil {
					t.Fatal(err)
				}
			}
			const total = 3
			count, err := entropyUDP.verifyFullUDP(store.NewArchiveReader(dir), at, at, total, live.sum.Sum(nil))
			if (err == nil) != tc.complete || tc.complete && count != total {
				t.Fatalf("full sequence returned %d: %v", count, err)
			}
		})
	}
}

// TestFullArchiveFirst checks that a reader still sees exactly one unaltered first sample.
func TestFullArchiveFirst(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		copies int
		alter  bool
	}{
		{"one", 1, false}, {"missing", 0, false}, {"duplicate", 2, false}, {"different", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := store.NewArchive(store.ArchiveOptions{Dir: t.TempDir(), Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, a.Close)
			packet := store.Packet{Time: time.Unix(1, 0), Raw: []byte("first")}
			samples := make(chan store.Packet, 1)
			samples <- packet
			close(samples)
			if tc.alter {
				packet.Raw = []byte("other")
			}
			for range tc.copies {
				if err := a.Write(packet); err != nil {
					t.Fatal(err)
				}
			}
			probe := historyProbe{full: true, progress: func() capture.Progress { return capture.Progress{} }}
			err = probe.checkHistory(a, samples, 0, 1<<20)
			wantFailure := tc.copies != 1 || tc.alter
			if (err != nil) != wantFailure || err != nil && !strings.Contains(err.Error(), "first sample missing or altered") {
				t.Fatalf("first sample: %v", err)
			}
		})
	}
}

// TestFullArchiveLimit prevents a short build or rolling retention from passing a full soak.
func TestFullArchiveLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		frames, want int
		buffered     bool
		bytes        int64
	}{
		{"minute", 6_000_000, 6_000_000, true, 8 << 30},
		{"soak", 30_000_000, 30_000_000, true, 40 << 30},
		{"missing soak tag", 6_000_000, 30_000_000, true, 0},
		{"missing buffer", 30_000_000, 30_000_000, false, 0},
		{"unsupported duration", 100_000, 100_000, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := fullArchiveLimit(tc.frames, tc.want, tc.buffered); got != tc.bytes {
				t.Fatalf("full archive limit %d want %d", got, tc.bytes)
			}
		})
	}
}

// fullArchiveLimit reserves eight GiB per minute only for the requested buffered workload.
func fullArchiveLimit(frames, expected int, buffered bool) int64 {
	if frames != expected || !buffered {
		return 0
	}
	const minuteLimit = 8 << 30
	switch frames {
	case minuteFrames:
		return minuteLimit
	case soakFrames:
		return 5 * minuteLimit
	default:
		return 0
	}
}

const (
	minuteFrames = 6_000_000
	soakFrames   = 30_000_000
)

// TestFullArchiveIdentity rejects validly encoded changes outside the generated payload.
func TestFullArchiveIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*store.Packet)
	}{
		{"header", func(p *store.Packet) { p.Raw[0]++ }},
		{"summary", func(p *store.Packet) { p.Summary = "different" }},
		{"link", func(p *store.Packet) { p.LinkType++ }},
		{"time", func(p *store.Packet) { p.Time = p.Time.Add(time.Nanosecond) }},
		{"port", func(p *store.Packet) { p.SrcPort++ }},
		{"interface", func(p *store.Packet) { p.Iface = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := time.Unix(1, 0)
			var body [frameBytes]byte
			entropyUDP.fill(&body, 0)
			original := store.Packet{Time: at, Raw: append([]byte{0}, body[:]...), Proto: store.ProtoUDP, HasLinkType: true, LinkType: 1, Iface: "lo"}
			live := newRecordDigest()
			if err := live.add(original); err != nil {
				t.Fatal(err)
			}
			altered := original
			altered.Raw = slices.Clone(original.Raw)
			tc.change(&altered)
			check := func(t *testing.T, p store.Packet, wantError bool) {
				t.Helper()
				dir := t.TempDir()
				a, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true})
				if err != nil {
					t.Fatal(err)
				}
				if err := errors.Join(a.Write(p), a.Close()); err != nil {
					t.Fatal(err)
				}
				count, err := entropyUDP.verifyFullUDP(store.NewArchiveReader(dir), at, at.Add(time.Second), 1, live.sum.Sum(nil))
				if count != 1 || (err != nil) != wantError {
					t.Fatalf("record identity count %d error %v", count, err)
				}
			}
			check(t, altered, true)
			check(t, original, false)
		})
	}
}
