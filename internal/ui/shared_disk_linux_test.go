//go:build loopback && performance

package ui

import (
	"flag"
	"os"
	"testing"

	"github.com/jtrull101/tcpview/internal/store"
)

var sharedRecent = flag.Bool("shared-recent", false, "measure completed recent snapshots during competing writes")
var quarterGiBRetention = flag.Bool("quarter-gib-retention", false, "measure the 0.25 GiB archive cap under memory pressure")

const (
	trafficBlock   = 16 << 20
	historySamples = (workloadFrames + historyStride - 1) / historyStride
)

// TestSharedDiskTargetRate applies the unmodified history gates alongside synced writes.
func TestSharedDiskTargetRate(t *testing.T) {
	t.Parallel()
	measureSharedDisk(t, smallHistoryArchive())
}

// TestSharedJSONLTargetRate exercises the default archive on a busy filesystem.
func TestSharedJSONLTargetRate(t *testing.T) {
	t.Parallel()
	measureSharedDisk(t, store.ArchiveOptions{})
}

// TestSharedBinaryTargetRate changes only the format for comparison with JSONL.
func TestSharedBinaryTargetRate(t *testing.T) {
	t.Parallel()
	measureSharedDisk(t, store.ArchiveOptions{Binary: true})
}

// competingFile checks the final size before test cleanup removes the shared workload.
func competingFile(t *testing.T) *os.File {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "traffic")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		info, err := file.Stat()
		if err != nil {
			t.Error(err)
		} else if err := verifyTrafficSize(info.Size(), historySamples, trafficBlock); err != nil {
			t.Error(err)
		}
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	return file
}

// measureSharedDisk verifies all competing writes reached the archive filesystem.
func measureSharedDisk(t *testing.T, opts store.ArchiveOptions) {
	t.Helper()
	file := competingFile(t)
	if *quarterGiBRetention {
		const compactRetention = 256 << 20
		opts.MaxTotalBytes = compactRetention
		t.Logf("shared disk retention %d bytes", opts.MaxTotalBytes)
	}
	overlay := viewHelp
	if *sharedRecent {
		overlay = recentReadyTrial
	}
	entropyUDP.runWithDiskLoad(t, overlay, opts, true, diskLoad{competing: file})
}

// TestDedicatedBinaryTargetRate measures the binary archive without a competing file.
func TestDedicatedBinaryTargetRate(t *testing.T) {
	t.Parallel()
	entropyUDP.runLoopback(t, recentReadyTrial, store.ArchiveOptions{Binary: true}, true)
}

// TestHDDTargetRate exercises binary HDD writeback under the regular shared disk history gates.
func TestHDDTargetRate(t *testing.T) {
	t.Parallel()
	if !*sharedRecent || !*bufferedArchiveQueue {
		t.Fatal("HDD load requires recent snapshots and buffered capture")
	}
	measureSharedDisk(t, store.ArchiveOptions{Binary: true, HDD: true})
}

// TestDedicatedHDDTargetRate isolates the same writeback policy without competing test writes.
func TestDedicatedHDDTargetRate(t *testing.T) {
	t.Parallel()
	if !*bufferedArchiveQueue {
		t.Fatal("HDD load requires buffered capture")
	}
	entropyUDP.runLoopback(t, recentReadyTrial, store.ArchiveOptions{Binary: true, HDD: true}, true)
}

// TestFullHDDTargetRate times the full stream through segment and directory sync.
func TestFullHDDTargetRate(t *testing.T) {
	t.Parallel()
	measureFullHDD(t, minuteFrames, false, recentReadyTrial)
}

// TestFullHDDExport adds regular exports to the full retention and history checks.
func TestFullHDDExport(t *testing.T) {
	t.Parallel()
	measureFullHDD(t, minuteFrames, false, recentExportTrial)
}

// TestFullHDDSoak requires the five-minute build and verifies every payload after sync.
func TestFullHDDSoak(t *testing.T) {
	t.Parallel()
	measureFullHDD(t, soakFrames, false, recentReadyTrial)
}

// TestSharedFullHDDSoak requires full replay while another file is written and synced.
func TestSharedFullHDDSoak(t *testing.T) {
	t.Parallel()
	measureFullHDD(t, soakFrames, true, recentReadyTrial)
}

// measureFullHDD keeps full replay independent of rolling archive eviction.
func measureFullHDD(t *testing.T, expected int, shared bool, trial viewState) {
	t.Helper()
	fullLimit := fullArchiveLimit(workloadFrames, expected, *bufferedArchiveQueue)
	if fullLimit == 0 {
		t.Fatalf("full archive requires %d frames and buffered capture", expected)
	}
	// Reject unsupported storage before opening the live source or starting a
	// competing writer. Sample the same directory again at the capture boundary.
	opts := store.ArchiveOptions{Dir: t.TempDir(), Binary: true, HDD: true, MaxTotalBytes: fullLimit}
	if *requireRotational {
		if _, err := archiveDevice(opts.Dir, true); err != nil {
			t.Fatalf("rotational archive device required: %v", err)
		}
	}
	load := diskLoad{full: true}
	if shared {
		load.competing = competingFile(t)
	}
	entropyUDP.runWithDiskLoad(t, trial, opts, true, load)
}
