package testsupport

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// cleanupReport records errors while preserving the test handle used by the helper.
type cleanupReport struct {
	testing.TB
	errors []string
}

// Errorf records the rendered cleanup diagnostic instead of failing the parent test.
func (r *cleanupReport) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

// TestCleanup reports each failure at the point of release and continues unwinding.
func TestCleanup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"clean", nil},
		{"failed close", errors.New("delayed device failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			report := &cleanupReport{TB: t}
			file, err := os.CreateTemp(t.TempDir(), "fixture")
			if err != nil {
				t.Fatal(err)
			}
			const releases = 256
			calls := 0
			func() {
				defer Cleanup(report, file.Close)
				for i := range releases {
					defer Cleanup(report, func() error {
						if calls != releases-1-i {
							t.Fatalf("release %d after %d calls", i, calls)
						}
						calls++
						return tc.err
					})
				}
				if calls != 0 {
					t.Fatalf("released %d fixtures before return", calls)
				}
			}()
			if err := file.Close(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("fixture still open after cleanup: %v", err)
			}
			want := 0
			if tc.err != nil {
				want = releases
			}
			if calls != releases || len(report.errors) != want {
				t.Fatalf("%d calls, %d errors, want %d and %d", calls, len(report.errors), releases, want)
			}
			for _, message := range report.errors {
				if !strings.Contains(message, tc.err.Error()) {
					t.Fatalf("lost release error in %q", message)
				}
			}
		})
	}
}
