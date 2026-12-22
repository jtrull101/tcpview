package capture

import (
	"testing"
	"time"
)

// TestLinuxReadBudget checks the idle read deadline for draining partial blocks.
func TestLinuxReadBudget(t *testing.T) {
	t.Parallel()
	if got := (Options{}).withDefaults().Timeout; got != 25*time.Millisecond {
		t.Fatalf("default read timeout %v, want 25ms", got)
	}
}
