package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const (
	terminalTimeout = 20 * time.Second
	terminalRows    = 40
	terminalColumns = 140
)

// closePTY releases a fixture that may already have been closed to interrupt terminal I/O.
func closePTY(t *testing.T, file *os.File) {
	t.Helper()
	if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		t.Errorf("close terminal: %v", err)
	}
}

// terminalPair connects Bubble Tea to a private, fixed-size Linux pseudo-terminal.
func terminalPair(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closePTY(t, controller) })
	fd := int(controller.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := os.OpenFile("/dev/pts/"+strconv.Itoa(number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closePTY(t, terminal) })
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: terminalRows, Col: terminalColumns}); err != nil {
		t.Fatal(err)
	}
	return controller, terminal
}

// terminalResult transfers the final model after all queued input and writes drain.
type terminalResult struct {
	model Model
	err   error
}

// startTerminal waits for the first real render and arranges bounded teardown on failure.
func startTerminal(t *testing.T, m Model) (*os.File, *bufio.Reader, <-chan terminalResult) {
	t.Helper()
	return startTerminalWithin(t, m, terminalTimeout)
}

// startTerminalWithin bounds the entire PTY session including scheduled input and shutdown.
func startTerminalWithin(t *testing.T, m Model, budget time.Duration) (*os.File, *bufio.Reader, <-chan terminalResult) {
	t.Helper()
	return startTerminalAt(t, m, budget, liveMarker)
}

// startTerminalAt requires the initial complete screen, including preloaded rewind selections.
func startTerminalAt(t *testing.T, m Model, budget time.Duration, marker string) (*os.File, *bufio.Reader, <-chan terminalResult) {
	t.Helper()
	controller, terminal := terminalPair(t)
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	t.Cleanup(cancel)
	if err := controller.SetReadDeadline(time.Now().Add(budget)); err != nil {
		t.Fatal(err)
	}
	done := runTerminalProgram(ctx, terminal, m)
	// A failed response can bypass finishTerminal. Release a blocked renderer
	// and drain any unclaimed model before the archive fixture is removed.
	t.Cleanup(func() {
		cancel()
		drainAbandonedTerminal(t, controller, done)
	})
	// A full width table can span many rows between ANSI commands.
	reader := bufio.NewReaderSize(controller, bufio.MaxScanTokenSize)
	if err := awaitTerminalFrame(reader, marker); err != nil {
		t.Fatalf("initial view: %v", err)
	}
	return controller, reader, done
}

// TestTerminalKeys verifies real input parsing, view changes and keyboard shutdown.
func TestTerminalKeys(t *testing.T) {
	t.Parallel()
	controller, reader, done := startTerminal(t, NewModelWithSource("eth0", newFakeSource()))
	for _, marker := range []string{helpMarker, liveMarker} {
		if _, err := controller.WriteString("?"); err != nil {
			t.Fatal(err)
		}
		if err := awaitTerminalFrame(reader, marker); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	result := finishCaptureTerminal(controller, done)
	if result.err != nil || result.model.source != nil {
		t.Fatalf("quit: %v", result.err)
	}
}

// TestTerminalSourceRecovery verifies that a source failure and resumed input reach a live terminal.
func TestTerminalSourceRecovery(t *testing.T) {
	t.Parallel()
	source := newFakeSource()
	controller, reader, done := startTerminal(t, NewModelWithSource("eth0", source))
	const outage = "fixture outage"
	check := func(marker string) func(*testing.T) {
		return func(t *testing.T) {
			if err := awaitTerminalFrame(reader, marker); err != nil {
				t.Fatalf("waiting for %q: %v", marker, err)
			}
		}
	}
	run := chaos.Builder{Name: "temporary capture failure", Faults: []chaos.Fault{{
		Inject:    func() { source.errs <- errors.New(outage) },
		Remediate: func() { source.packets <- samplePacket(1) },
	}}, During: []func(*testing.T){check("error: " + outage)}, After: []func(*testing.T){check("received 1 | source errors 1")}}.Build()
	run(t)
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	result := finishCaptureTerminal(controller, done)
	if result.err != nil || result.model.sourceErrors != 1 {
		t.Fatalf("source recovery: %v", result.err)
	}
}

// TestTerminalDrain requires shutdown to consume final output beyond the PTY buffer.
func TestTerminalDrain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		size int
	}{
		{"idle", 0},
		{"saturated", 1 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			controller, terminal := terminalPair(t)
			if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
				t.Fatal(err)
			}
			done := make(chan terminalResult, 1)
			fault := errors.New("shutdown fault")
			go func() {
				_, err := terminal.Write(make([]byte, tc.size))
				done <- terminalResult{err: errors.Join(fault, err)}
			}()
			result := finishTerminal(controller, done)
			if !errors.Is(result.err, fault) || result.err.Error() != fault.Error() {
				t.Fatalf("shutdown result: %v", result.err)
			}
		})
	}
}

var errTerminalOutputEnded = errors.New("terminal output ended before shutdown")

// finishTerminal drains final redraws so a full PTY cannot block the renderer during quit.
func finishTerminal(controller *os.File, done <-chan terminalResult) terminalResult {
	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, controller)
		drained <- err
	}()
	select {
	case result := <-done:
		closeErr := controller.Close()
		readErr := <-drained
		if errors.Is(readErr, os.ErrClosed) {
			readErr = nil // Closing the master interrupts the outstanding read.
		}
		result.err = errors.Join(result.err, closeErr, readErr)
		return result
	case err := <-drained:
		return terminalResult{err: errors.Join(errTerminalOutputEnded, err)}
	}
}

// finishCaptureTerminal joins runTerminalProgram's single result before the trial syncs the archive.
func finishCaptureTerminal(controller *os.File, done <-chan terminalResult) terminalResult {
	result := finishTerminal(controller, done)
	if errors.Is(result.err, errTerminalOutputEnded) {
		// Unblock any pending redraw before waiting for the final model.
		outputErr := errors.Join(result.err, controller.Close())
		result = <-done
		result.err = errors.Join(outputErr, result.err)
	}
	// Match the CLI even when a deadline interrupts quit after capture stops.
	result.model.Shutdown()
	result.err = errors.Join(result.err, result.model.ShutdownError())
	return result
}

// TestTerminalCaptureExit keeps all ring frames inside the timed shutdown even after a deadline.
func TestTerminalCaptureExit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		readFirst bool
		frames    int
	}{
		{"program expired", false, 1},
		{"output expired before result", true, ringCapacity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var interrupted bool
			check := func(t *testing.T) {
				t.Helper()
				m, dir := archivedModelWithFormat(t, true)
				m.startPipeline()
				at := time.Unix(42, 0)
				for i := range tc.frames {
					p := samplePacket(i)
					p.Time = at
					m.ring.Add(p)
				}
				fault := errors.New("prior source failed")
				var programErr error
				if interrupted {
					programErr = context.DeadlineExceeded
					m.finishSwitch = func() error { return fault }
				} else {
					m.Shutdown()
				}
				delayed := interrupted && tc.readFirst
				controller, done := captureExitFixture(t, terminalResult{m, programErr}, delayed)
				result := finishCaptureTerminal(controller, done)
				if result.model.pipeline != m.pipeline || !result.model.closed || result.model.source != nil || m.archive.Acknowledged() != testsupport.Count(tc.frames) {
					t.Fatalf("before replay closed %v, archived %d of %d: %v", result.model.closed, m.archive.Acknowledged(), tc.frames, result.err)
				}
				if errors.Is(result.err, context.DeadlineExceeded) != interrupted || errors.Is(result.err, fault) != interrupted || errors.Is(result.err, os.ErrDeadlineExceeded) != delayed || !interrupted && result.err != nil {
					t.Fatalf("wrong terminal errors: %v", result.err)
				}
				rows, err := store.NewArchiveReader(dir).Range(at, at)
				if err != nil || len(rows) != tc.frames {
					t.Fatalf("reopened %d of %d: %v", len(rows), tc.frames, err)
				}
			}
			run := chaos.Builder{Name: tc.name, Faults: []chaos.Fault{{
				Inject: func() { interrupted = true }, Remediate: func() { interrupted = false },
			}}, During: []func(*testing.T){check}, After: []func(*testing.T){check}}.Build()
			run(t)
		})
	}
}

// TestTerminalExportBusy waits for a real refusal frame while the first write is still queued.
func TestTerminalExportBusy(t *testing.T) {
	t.Parallel()
	m := NewModelWithSource("eth0", nil)
	dir := snapshotExportDir(t)
	m.SetExportDir(dir)
	packet := samplePacket(1)
	packet.Raw = []byte("original")
	m.ring.Add(packet)
	m.refreshRows()
	m, write := update(t, m, keyMsg("e"))
	if write == nil || m.pendingExport == nil {
		t.Fatal("first export was not scheduled")
	}
	controller, terminal := terminalPair(t)
	ctx, cancel := context.WithTimeout(t.Context(), terminalTimeout)
	defer cancel()
	if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
		t.Fatal(err)
	}
	done := runTerminalProgram(ctx, terminal, m)
	reader := bufio.NewReaderSize(controller, bufio.MaxScanTokenSize)
	first := snapshotConfirmation{name: filepath.Base(m.pendingExport.path), rows: m.pendingExport.count}
	requests := snapshotExports{dir: dir}
	name, err := requests.awaitExport(reader, first.rows)
	if err == nil && name != first.name {
		err = fmt.Errorf("initial export got %q, want %q", name, first.name)
	}
	if err == nil {
		requests.confirmed = append(requests.confirmed, first)
		err = requests.request(controller, reader, m.pendingExport.count)
	}
	// A direct terminal exit runs the queued command once before returning.
	cancel()
	result := finishCaptureTerminal(controller, done)
	if !errors.Is(err, errExportBusy) || len(requests.confirmed) != 1 || requests.confirmed[0] != first || result.err != nil {
		t.Fatalf("refusal %v, selections %v, shutdown %v", err, requests.confirmed, result.err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != filepath.Base(m.pendingExport.path) {
		t.Fatalf("expected just the original file, got %v: %v", files, err)
	}
}

// TestTerminalExportInterrupted expires the terminal after capture stops but before publication.
func TestTerminalExportInterrupted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		fail bool
	}{{"queued", false}, {"unavailable destination", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := newArchivedModel(t)
			dir := t.TempDir()
			if tc.fail {
				dir = filepath.Join(dir, "unavailable")
			}
			m.SetExportDir(dir)
			m.ring.Add(samplePacket(1))
			m.refreshRows()
			m, _ = update(t, m, keyMsg("e"))
			m, _ = update(t, m, keyMsg("q"))
			if !m.closed || m.pendingExport == nil {
				t.Fatal("expected closed capture with a pending export")
			}
			controller, done := captureExitFixture(t, terminalResult{m, context.DeadlineExceeded}, false)
			result := finishCaptureTerminal(controller, done)
			if result.model.pendingExport != nil || !errors.Is(result.err, context.DeadlineExceeded) || errors.Is(result.err, os.ErrNotExist) != tc.fail {
				t.Fatalf("terminal deadline lost the export outcome: %v", result.err)
			}
			if !tc.fail {
				if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
					t.Fatalf("terminal deadline left no export: %v %v", files, err)
				}
			}
		})
	}
}

// captureExitFixture can hold the final result until the failed controller releases its peer.
func captureExitFixture(t *testing.T, final terminalResult, delayed bool) (*os.File, <-chan terminalResult) {
	t.Helper()
	controller, terminal := terminalPair(t)
	deadline := time.Now()
	if !delayed {
		deadline = deadline.Add(terminalTimeout)
	} else if err := terminal.SetReadDeadline(deadline.Add(terminalTimeout)); err != nil {
		t.Fatal(err)
	}
	if err := controller.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	done := make(chan terminalResult, 1)
	t.Cleanup(func() {
		closePTY(t, controller)
		for pending := range done {
			pending.model.Shutdown()
			t.Error("terminal result left for cleanup")
		}
	})
	go func() {
		defer close(done)
		if delayed {
			var b [1]byte
			if _, err := terminal.Read(b[:]); !errors.Is(err, io.EOF) && !errors.Is(err, unix.EIO) {
				t.Errorf("expected controller hangup: %v", err)
			}
		}
		done <- final
	}()
	return controller, done
}

// TestTerminalDrainDeadline ensures a missing exit cannot strand the shutdown reader.
func TestTerminalDrainDeadline(t *testing.T) {
	t.Parallel()
	controller, _ := terminalPair(t)
	if err := controller.SetReadDeadline(time.Now()); err != nil {
		t.Fatal(err)
	}
	result := finishTerminal(controller, make(chan terminalResult))
	if !errors.Is(result.err, os.ErrDeadlineExceeded) {
		t.Fatalf("expected terminal deadline, got %v", result.err)
	}
}

// TestTerminalAbandoned checks cleanup after a trial exits before sending the quit key.
func TestTerminalAbandoned(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		frames int
	}{
		{"idle", 0}, {"pending", 1}, {"buffered", 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := archivedModelWithFormat(t, true)
			source := m.source.(*fakeSource)
			for i := range tc.frames {
				source.packets <- samplePacket(i)
			}
			t.Cleanup(func() {
				select {
				case _, ok := <-source.packets:
					if ok {
						t.Fatal("unexpected unread packet")
					}
				default:
					t.Fatal("terminal cleanup left the capture source open")
				}
				if got := m.archive.Acknowledged(); got != testsupport.Count(tc.frames) {
					t.Fatalf("archived %d of %d frames", got, tc.frames)
				}
			})
			startTerminal(t, m)
		})
	}
}

// drainAbandonedTerminal owns terminal output when a trial exits without collecting its result.
func drainAbandonedTerminal(t *testing.T, controller *os.File, done <-chan terminalResult) {
	t.Helper()
	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, controller)
		// A failed read must unblock any writer still waiting for PTY space.
		closePTY(t, controller)
		drained <- err
	}()
	for result := range done {
		if result.err != nil {
			t.Errorf("unclaimed terminal result: %v", result.err)
		}
		result.model.Shutdown()
		if err := result.model.ShutdownError(); err != nil {
			t.Errorf("interrupted terminal shutdown: %v", err)
		}
	}
	closePTY(t, controller)
	if err := <-drained; err != nil && !errors.Is(err, os.ErrClosed) {
		t.Errorf("drain abandoned terminal: %v", err)
	}
}

// TestTerminalAbandonedOutput requires the final redraw to finish before controller closure.
func TestTerminalAbandonedOutput(t *testing.T) {
	t.Parallel()
	controller, terminal := terminalPair(t)
	if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
		t.Fatal(err)
	}
	done := make(chan terminalResult, 1)
	m := NewModelWithSource("eth0", newFakeSource())
	go func() {
		defer close(done)
		const saturated = 1 << 20
		_, err := terminal.Write(make([]byte, saturated))
		done <- terminalResult{model: m, err: err}
	}()
	drainAbandonedTerminal(t, controller, done)
}

// terminalProgram signals when Bubble Tea's detached size query has finished with the descriptor.
func terminalProgram(terminal *os.File, m Model, started func()) *tea.Program {
	if terminal == nil {
		started()
		return tea.NewProgram(m, tea.WithInput(nil), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	}
	resize := tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		if _, ok := msg.(tea.WindowSizeMsg); ok {
			started()
		}
		return msg
	})
	return tea.NewProgram(m, tea.WithInput(terminal), tea.WithOutput(terminal), tea.WithAltScreen(), tea.WithoutSignalHandler(), resize)
}

// runTerminalProgram waits for the initial size before accepting input or quitting a PTY.
func runTerminalProgram(ctx context.Context, terminal *os.File, m Model) <-chan terminalResult {
	ready := make(chan struct{})
	started := sync.OnceFunc(func() { close(ready) })
	program := terminalProgram(terminal, m, started)
	// Bubble Tea's context cancellation kills the renderer without joining
	// the input reader. Quit lets the reader finish before its pipe closes.
	stopQuit := context.AfterFunc(ctx, func() {
		<-ready
		program.Quit()
	})
	done := make(chan terminalResult, 1)
	go func() {
		defer close(done)
		defer started() // Release waiters on a startup error.
		defer stopQuit()
		final, err := program.Run()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = errors.Join(err, ctx.Err())
		}
		model, ok := final.(Model)
		if !ok {
			model = m
			err = errors.Join(err, fmt.Errorf("invalid terminal result %T", final))
		}
		done <- terminalResult{model, err}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
	}
	return done
}

// TestTerminalExpiredBudget preserves the deadline and flushes the last frame on program exit.
func TestTerminalExpiredBudget(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"headless", "PTY"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithDeadline(t.Context(), time.Time{})
			defer cancel()
			m, _ := archivedModelWithFormat(t, true)
			m.ring.Add(samplePacket(0))
			controller, terminal := terminalPair(t)
			if err := controller.SetReadDeadline(time.Now().Add(terminalTimeout)); err != nil {
				t.Fatal(err)
			}
			if mode == "headless" {
				terminal = nil
			}
			result := finishCaptureTerminal(controller, runTerminalProgram(ctx, terminal, m))
			if mode == "PTY" && (result.model.width != terminalColumns || result.model.height != terminalRows) {
				t.Fatalf("quit before initial resize, got %dx%d", result.model.width, result.model.height)
			}
			if !errors.Is(result.err, context.DeadlineExceeded) || !result.model.closed || result.model.source != nil || m.archive.Acknowledged() != 1 {
				t.Fatalf("deadline returned %v with %d archived", result.err, m.archive.Acknowledged())
			}
		})
	}
}
