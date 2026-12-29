package capture

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestOfflineAccessTimes verifies that owned inputs stay unchanged during browsing, export and rejection.
func TestOfflineAccessTimes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, format string
		truncated    bool
	}{
		{"classic", "pcap", false},
		{"next generation", "pcapng", false},
		{"short classic", "pcap", true},
		{"short next generation", "pcapng", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := replacementFixture(t, tc.format, 1024)
			if tc.truncated {
				data = data[:len(data)-1]
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "capture."+tc.format)
			if err := os.WriteFile(path, data, 0400); err != nil {
				t.Fatal(err)
			}
			stat := func(name string) unix.Stat_t {
				t.Helper()
				var info unix.Stat_t
				if err := unix.Stat(name, &info); err != nil {
					t.Fatal(err)
				}
				return info
			}
			// Force relatime to record a normal read, even on a brand-new fixture.
			for _, name := range []string{path, dir} {
				if err := os.Chtimes(name, time.Unix(1, 0), time.Unix(42, 0)); err != nil {
					t.Fatal(err)
				}
			}
			before, parent := stat(path), stat(dir)
			f, err := OpenOffline(path)
			if tc.truncated {
				if err == nil || f != nil {
					t.Fatal("accepted incomplete capture")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				func() {
					defer testsupport.Cleanup(t, f.Close)
					checkOfflineExport(t, f, []int{1, 0})
				}()
			}
			if after := stat(path); before != after {
				t.Fatalf("capture changed, access time %v to %v, stat before %+v after %+v", before.Atim, after.Atim, before, after)
			}
			if after := stat(dir); parent != after {
				t.Fatalf("capture directory changed from %+v to %+v", parent, after)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
				t.Fatalf("input contents changed: %v", err)
			}
		})
	}
}
