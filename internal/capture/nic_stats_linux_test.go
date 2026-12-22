//go:build nicstats

package capture

import (
	"os"
	"testing"
)

// TestPhysicalNICStats requires explicit operator selection and existing capture privileges.
func TestPhysicalNICStats(t *testing.T) {
	t.Parallel()
	name := os.Getenv("TCPVIEW_TEST_NIC")
	if err := hardwareAdapter(name); err != nil {
		t.Fatal(err)
	}
	checkCounterSample(t, name)
}
