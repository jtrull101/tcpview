package ui

import (
	"fmt"
	"time"
)

// rewindStep is how far one scrub key press moves the viewed point in time.
const rewindStep = 10 * time.Second
const recentStep = 250 * time.Millisecond

// rewindWindow is the +/- window of traffic shown around the rewind point -
// like scrubbing a video to a timestamp and seeing what's playing around
// it, rather than a single instant.
const rewindWindow = 5 * time.Second

// timelineState tracks rewind mode: whether the user is viewing historical
// traffic around a point in time instead of the live tail, and that point.
type timelineState struct {
	active bool
	recent bool // at is the inclusive end instead of the center.
	at     time.Time
}

// stepBack enters rewind mode (if not already active, starting one step
// before now) or moves further back in time (if already rewound).
func (t *timelineState) stepBack(now time.Time) {
	if !t.active {
		t.active = true
		t.at = now.Add(-rewindStep)
		return
	}
	t.at = t.at.Add(-t.step())
}

// stepForward moves the rewind point forward; stepping forward past "now"
// exits rewind mode back to the live tail, same as scrubbing a video to
// its live edge.
func (t *timelineState) stepForward(now time.Time) {
	if !t.active {
		return
	}
	t.at = t.at.Add(t.step())
	if !t.at.Before(now) {
		t.jumpToLive()
	}
}

// step selects the interval for the current mode.
func (t timelineState) step() time.Duration {
	if t.recent {
		return recentStep
	}
	return rewindStep
}

// jumpToLive clears the selection and restores standard scrolling.
func (t *timelineState) jumpToLive() {
	*t = timelineState{}
}

// window returns the [from, to] range of traffic to display for the
// current rewind point.
func (t timelineState) window() (time.Time, time.Time) {
	if t.recent {
		// Both bounds are inclusive. Assign shared endpoints to the older window.
		return t.at.Add(time.Nanosecond - recentStep), t.at
	}
	return t.at.Add(-rewindWindow), t.at.Add(rewindWindow)
}

// view describes the selected time and available controls.
func (t timelineState) view() string {
	if !t.active {
		return "←/→ rewind  "
	}
	if t.recent {
		return fmt.Sprintf("RECENT through %s  ←/→ %s  L live  ", t.at.Format("15:04:05.000"), recentStep)
	}
	return fmt.Sprintf("REWOUND to %s  ←/→ scrub  L live  ", t.at.Format("15:04:05"))
}
