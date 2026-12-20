//go:build loopback && performance

package ui

import (
	"os"
	"testing"

	"github.com/jtrull101/tcpview/internal/store"
)

const (
	trafficBlock   = 16 << 20
	historySamples = (workloadFrames + historyStride - 1) / historyStride
)

// TestSharedDiskTargetRate applies the unmodified history gates alongside synced writes.
func TestSharedDiskTargetRate(t *testing.T) {
	t.Parallel()
	file, err := os.CreateTemp(t.TempDir(), "traffic")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		info, err := file.Stat()
		if err != nil {
			t.Error(err)
		} else if info.Size() != int64(historySamples)*trafficBlock {
			t.Errorf("competing file size %d, want %d", info.Size(), historySamples*trafficBlock)
		}
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	entropyUDP.runWithDiskLoad(t, viewHelp, store.ArchiveOptions{Binary: true}, true, file)
}
