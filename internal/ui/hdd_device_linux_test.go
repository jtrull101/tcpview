package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// deviceTraffic counts completed sectors across all users of one Linux block device.
type deviceTraffic struct {
	read, written uint64
}

// deviceTrial keeps the whole-device sample taken before a full archive trial.
type deviceTrial struct {
	dir        string
	rotational bool
	before     deviceTraffic
}

// archiveDevice resolves the archive filesystem instead of assuming a particular drive name.
func archiveDevice(dir string, requireRotational bool) (deviceTrial, error) {
	var info unix.Stat_t
	if err := unix.Stat(dir, &info); err != nil {
		return deviceTrial{}, &os.PathError{Op: "stat", Path: dir, Err: err}
	}
	id := fmt.Sprintf("%d:%d", unix.Major(info.Dev), unix.Minor(info.Dev))
	device, err := filepath.EvalSymlinks(filepath.Join("/sys/dev/block", id))
	if err != nil {
		return deviceTrial{}, err
	}
	return sampleDevice(device, requireRotational)
}

// sampleDevice includes traffic from sibling partitions that share this disk.
func sampleDevice(device string, requireRotational bool) (deviceTrial, error) {
	if _, err := os.Stat(filepath.Join(device, "partition")); err == nil {
		device = filepath.Dir(device)
	} else if !errors.Is(err, os.ErrNotExist) {
		return deviceTrial{}, err
	}
	kind, err := os.ReadFile(filepath.Join(device, "queue", "rotational"))
	if err != nil {
		return deviceTrial{}, err
	}
	value := strings.TrimSpace(string(kind))
	if value != "0" && value != "1" {
		return deviceTrial{}, fmt.Errorf("unexpected rotational value %q", value)
	}
	if requireRotational && value == "0" {
		return deviceTrial{}, fmt.Errorf("device %s is nonrotational", filepath.Base(device))
	}
	before, err := readDeviceTraffic(device)
	if err != nil {
		return deviceTrial{}, err
	}
	return deviceTrial{dir: device, rotational: value == "1", before: before}, nil
}

// readDeviceTraffic reads both counters from the same Linux block stat snapshot.
func readDeviceTraffic(device string) (deviceTraffic, error) {
	data, err := os.ReadFile(filepath.Join(device, "stat"))
	if err != nil {
		return deviceTraffic{}, err
	}
	const readSectors, writtenSectors, base, bits = 2, 6, 10, 64
	const baseFields = 11 // Later kernels append discard and flush counters.
	fields := strings.Fields(string(data))
	if len(fields) < baseFields {
		return deviceTraffic{}, fmt.Errorf("truncated device statistics with %d fields", len(fields))
	}
	read, err := strconv.ParseUint(fields[readSectors], base, bits)
	if err != nil {
		return deviceTraffic{}, err
	}
	written, err := strconv.ParseUint(fields[writtenSectors], base, bits)
	if err != nil {
		return deviceTraffic{}, err
	}
	return deviceTraffic{read: read, written: written}, nil
}

// report samples after sync but before replay. Linux stat counts 512-byte sectors even on 4K drives.
func (trial deviceTrial) report(elapsed time.Duration) (string, error) {
	after, err := readDeviceTraffic(trial.dir)
	if err != nil {
		return "", err
	}
	if elapsed <= 0 || after.read < trial.before.read || after.written < trial.before.written {
		return "", fmt.Errorf("invalid interval %v or device counter reset", elapsed)
	}
	const sectorBytes, bytesPerMB = 512, 1e6
	scale := sectorBytes / (bytesPerMB * elapsed.Seconds())
	return fmt.Sprintf("device %s rotational=%t, all traffic through sync: %.2f MB/s read, %.2f MB/s written",
		filepath.Base(trial.dir), trial.rotational, float64(after.read-trial.before.read)*scale, float64(after.written-trial.before.written)*scale), nil
}

// TestHDDDeviceTraffic uses independent field values to detect swapped counters, wrong units and lossy subtraction.
func TestHDDDeviceTraffic(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		media     string
		partition bool
		want      string
	}{
		{"disk", "0", false, "rotational=false"},
		{"partition", "1", true, "rotational=true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			device := filepath.Join(t.TempDir(), "disk")
			write := deviceFixture(t, device)
			write("queue/rotational", tc.media+"\n")
			node := device
			if tc.partition {
				node = filepath.Join(device, "part3")
				write("part3/partition", "3\n")
				write("part3/stat", "1 1 1 1 1 1 1 1 0 1 1")
			}
			write("stat", "  5 6 9007199254740993 8 9 10 11 12 0 14 15\n")
			if _, err := sampleDevice(node, true); (err == nil) != (tc.media == "1") {
				t.Fatalf("rotational requirement for %s: %v", tc.media, err)
			}
			trial, err := sampleDevice(node, false)
			if err != nil {
				t.Fatal(err)
			}
			write("stat", "6 8 9007199254741003 10 13 16 31 17 0 21 23 0 0 0 0 0 0\n")
			got, err := trial.report(time.Millisecond)
			want := "device disk " + tc.want + ", all traffic through sync: 5.12 MB/s read, 10.24 MB/s written"
			if err != nil || got != want {
				t.Fatalf("device report %q, want %q: %v", got, want, err)
			}
		})
	}
}

// deviceFixture writes private sysfs fixtures for a single disk trial.
func deviceFixture(t *testing.T, dir string) func(string, string) {
	t.Helper()
	return func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestHDDDeviceFailure rejects ambiguous media and counter faults without wrapping to a plausible rate.
func TestHDDDeviceFailure(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "removed")
	var pathErr *os.PathError
	if _, err := archiveDevice(missing, true); !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != missing {
		t.Fatalf("missing archive directory: %v", err)
	}
	const start = "0 0 2 0 0 0 4 0 0 0 0"
	for _, tc := range []struct {
		name  string
		field string
		value string
	}{
		{"invalid media", "queue/rotational", "2"},
		{"missing writes", "stat", "0 0 0 0 0 0"},
		{"partial base counters", "stat", "0 0 2 0 0 0 4 0 0 0"},
		{"missing media", "queue/rotational", ""},
		{"counter overflow", "stat", "0 0 2 0 0 0 18446744073709551616 0 0 0 0"},
		{"invalid reads", "stat", "0 0 -1 0 0 0 4 0 0 0 0"},
		{"invalid writes", "stat", "0 0 2 0 0 0 x 0 0 0 0"},
		{"read rollback", "stat", "0 0 1 0 0 0 4 0 0 0 0"},
		{"write rollback", "stat", "0 0 2 0 0 0 3 0 0 0 0"},
		{"missing counters", "stat", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write := deviceFixture(t, dir)
			restore := func() {
				write("queue/rotational", "1")
				write("stat", start)
			}
			restore()
			trial, err := sampleDevice(dir, true)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := trial.report(0); err == nil || got != "" {
				t.Fatalf("reported zero duration %s", got)
			}
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{Inject: func() {
					if tc.value == "" {
						if err := os.Remove(filepath.Join(dir, tc.field)); err != nil {
							t.Fatal(err)
						}
						return
					}
					write(tc.field, tc.value)
				}, Remediate: restore}},
				During: []func(*testing.T){func(t *testing.T) {
					if tc.field == "stat" {
						if got, err := trial.report(time.Second); err == nil || got != "" {
							t.Fatalf("reported invalid counters %s", got)
						}
					} else if _, err := sampleDevice(dir, true); err == nil {
						t.Fatal("accepted unknown rotational state")
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					fresh, err := sampleDevice(dir, true)
					if err != nil {
						t.Fatal(err)
					}
					if got, err := fresh.report(time.Second); err != nil || !strings.HasSuffix(got, "0.00 MB/s read, 0.00 MB/s written") {
						t.Fatalf("recovery %s: %v", got, err)
					}
				}},
			}.Build()
			run(t)
		})
	}
}
