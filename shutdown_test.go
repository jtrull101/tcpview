package main

import (
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/ui"
)

// shutdownSource counts closes and releases buffered packets on terminal exit.
type shutdownSource struct {
	*noopSource
	calls   int
	failure error
}

// Close finishes the stream once and preserves the original failure.
func (s *shutdownSource) Close() error {
	s.calls++
	if s.calls == 1 {
		close(s.packets)
		close(s.errs)
	}
	return s.failure
}

// TestProgramShutdown exercises the messages Bubble Tea handles before UI updates.
func TestProgramShutdown(t *testing.T) {
	t.Parallel()
	const count = 2048
	for _, tc := range []struct {
		name             string
		msg              tea.Msg
		terminal, source error
	}{
		{"terminate", tea.QuitMsg{}, nil, nil},
		{"interrupt", tea.InterruptMsg{}, tea.ErrInterrupted, nil},
		{"failed close", tea.QuitMsg{}, nil, errors.New("source close failed")},
		{"simultaneous failures", tea.InterruptMsg{}, tea.ErrInterrupted, errors.New("capture close failed")},
		{"keyboard", tea.KeyMsg{Type: tea.KeyCtrlC}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true})
			if err != nil {
				t.Fatal(err)
			}
			reader := store.NewArchiveReader(dir)
			source := &shutdownSource{noopSource: newNoopSource(), failure: tc.source}
			source.packets = make(chan store.Packet, count)
			start := time.Unix(1700000000, 0)
			for i := range count {
				source.packets <- store.Packet{Time: start.Add(time.Duration(i)), Length: i + 1}
			}
			m := ui.NewModelWithSource("fixture", source)
			m.EnableArchive(archive, reader)
			program := tea.NewProgram(m, tea.WithInput(nil), tea.WithoutRenderer(), tea.WithoutSignalHandler(), tea.WithContext(t.Context()))
			go program.Send(tc.msg)
			got := runProgram(program)
			if source.calls != 1 {
				t.Fatalf("source closed %d times", source.calls)
			}
			if (tc.terminal == nil && tc.source == nil && got != nil) || (tc.terminal != nil && !errors.Is(got, tc.terminal)) || (tc.source != nil && !errors.Is(got, tc.source)) {
				t.Fatalf("exit error %v", got)
			}
			frames, err := reader.Range(start, start.Add(time.Second))
			if err != nil || len(frames) != count {
				t.Fatalf("read %d frames: %v", len(frames), err)
			}
			for i, p := range frames {
				if p.Length != i+1 {
					t.Fatalf("frame %d length %d", i, p.Length)
				}
			}
		})
	}
}
