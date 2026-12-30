package ui

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// errShortCapture identifies a verifier exit before the last input frame was forwarded.
var errShortCapture = errors.New("capture ended before all scheduled frames arrived")

// captureOutcome marks incomplete input while keeping a late failure available for ordinary shutdown.
func captureOutcome(forwarded, expected int, err error) error {
	if forwarded < expected {
		return errors.Join(errShortCapture, err)
	}
	return err
}

// TestTerminalInputCount keeps a final-frame loss distinct from a late history or digest error.
func TestTerminalInputCount(t *testing.T) {
	t.Parallel()
	const expected = 1024
	cause := errors.New("verification failed")
	for _, tc := range []struct {
		name      string
		forwarded int
		cause     error
		short     bool
	}{
		{"absent input", 0, nil, true},
		{"missing last frame", expected - 1, cause, true},
		{"all forwarded, late error", expected, cause, false},
		{"all forwarded", expected, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := captureOutcome(tc.forwarded, expected, tc.cause)
			if errors.Is(got, errShortCapture) != tc.short || tc.cause != nil && !errors.Is(got, tc.cause) || !tc.short && got != tc.cause {
				t.Fatalf("wrong capture outcome: %v", got)
			}
		})
	}
}

// terminalInput releases a scheduled wait or blocked PTY read when a frame can no longer arrive.
type terminalInput struct {
	controller *os.File
	deadline   time.Time
	stopped    chan struct{}
	done       chan struct{}
	err        error
}

// observeTerminalInput preserves ordinary errors for reporting after all scheduled interactions.
func observeTerminalInput(controller *os.File, deadline time.Time, result <-chan error) *terminalInput {
	v := &terminalInput{controller: controller, deadline: deadline, stopped: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(v.done)
		v.err = <-result
		if errors.Is(v.err, errShortCapture) {
			// Publish the stop before waking a blocked read so the caller can always collect the cause.
			close(v.stopped)
			v.err = errors.Join(v.err, controller.SetReadDeadline(time.Now()))
		}
	}()
	return v
}

// finish joins the verifier and restores the original deadline for the last redraw after interruption.
func (v *terminalInput) finish() error {
	<-v.done
	if errors.Is(v.err, errShortCapture) {
		return errors.Join(v.err, v.controller.SetReadDeadline(v.deadline))
	}
	return v.err
}

// interrupted joins a short capture with the triggering error without waiting for healthy input.
func (v *terminalInput) interrupted(transport error) error {
	select {
	case <-v.stopped:
		return errors.Join(v.finish(), transport)
	default:
		return transport
	}
}

// waitUntil keeps the original arrival schedule unless the input ended short.
func (v *terminalInput) waitUntil(arrival time.Time) error {
	select {
	case <-v.stopped:
		return v.finish()
	case <-time.After(time.Until(arrival)):
		return v.interrupted(nil)
	}
}

// TestTerminalInputRecovery interrupts a missing frame, joins both errors and reads the last redraw.
func TestTerminalInputRecovery(t *testing.T) {
	t.Parallel()
	controller, terminal := terminalPair(t)
	deadline := time.Now().Add(terminalTimeout)
	if err := controller.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	verified := make(chan error, 1)
	input := observeTerminalInput(controller, deadline, verified)
	gap := errors.New("sequence gap")
	interrupted := make(chan error, 1)
	const redraw = "R"
	check := chaos.Builder{
		Name: "short capture during redraw",
		Faults: []chaos.Fault{{
			Inject: func() {
				go func() {
					var data [1]byte
					_, err := controller.Read(data[:])
					interrupted <- input.interrupted(err)
				}()
				verified <- errors.Join(errShortCapture, gap)
			},
			Remediate: func() {
				if _, err := terminal.WriteString(redraw); err != nil {
					t.Error(err)
				}
			},
		}},
		During: []func(*testing.T){func(t *testing.T) {
			err := <-interrupted
			if !errors.Is(err, gap) || !errors.Is(err, errShortCapture) || !errors.Is(err, os.ErrDeadlineExceeded) || !time.Now().Before(deadline) {
				t.Fatalf("missing immediate capture error: %v", err)
			}
			if err := input.waitUntil(deadline); !errors.Is(err, gap) || !time.Now().Before(deadline) {
				t.Fatalf("scheduled response lost gap: %v", err)
			}
		}},
		After: []func(*testing.T){func(t *testing.T) {
			var data [len(redraw)]byte
			if n, err := controller.Read(data[:]); err != nil || n != len(data) || string(data[:]) != redraw {
				t.Fatalf("lost final redraw: %q, %v", data, err)
			}
		}},
	}.Build()
	check(t)
}

// TestTerminalInputCompletion checks that a late verification error never interrupts scheduled input.
func TestTerminalInputCompletion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		result error
	}{
		{"complete stream", nil},
		{"late history error", errors.New("missing history")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			controller, terminal := terminalPair(t)
			deadline := time.Now().Add(terminalTimeout)
			if err := controller.SetReadDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			verified := make(chan error, 1)
			input := observeTerminalInput(controller, deadline, verified)
			transport := errors.New("output failed")
			if got := input.interrupted(transport); got != transport {
				t.Fatalf("unexpected transport error: %v", got)
			}
			verified <- tc.result
			<-input.done
			if err := input.waitUntil(time.Now()); err != nil {
				t.Fatalf("premature interruption: %v", err)
			}
			const marker = "M"
			if _, err := terminal.WriteString(marker); err != nil {
				t.Fatal(err)
			}
			var data [len(marker)]byte
			if n, err := controller.Read(data[:]); err != nil || n != len(data) || string(data[:]) != marker {
				t.Fatalf("lost scheduled response: %q, %v", data, err)
			}
			if got := input.finish(); got != tc.result {
				t.Fatalf("lost completed verification result: %v", got)
			}
		})
	}
}
