package ui

import (
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// TestModelEventSize bounds value copies on every message, including ticks that change no rows.
func TestModelEventSize(t *testing.T) {
	t.Parallel()
	const maxEventBytes = 2 << 10
	if size := reflect.TypeFor[Model]().Size(); size > maxEventBytes {
		t.Fatalf("each UI event copies a %d-byte model, budget %d", size, maxEventBytes)
	}
}

// TestModelTableCopies preserves the previous layout when processing a new message.
func TestModelTableCopies(t *testing.T) {
	t.Parallel()
	const width = 100
	const height = 16
	for _, tc := range []struct {
		name     string
		snapshot bool
	}{{"live", false}, {"rewind", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := update(t, NewModelWithSource("test", nil), tea.WindowSizeMsg{Width: width, Height: height})
			packets := []store.Packet{samplePacket(1), samplePacket(2)}
			if tc.snapshot {
				m.timeline = timelineState{active: true, at: packets[0].Time}
				m.snapshot, m.rewindArchiveAt = true, m.timeline.at
			}
			m.setRows(packets)
			before, first := m.View(), m.table.Rows()[0][0]
			down, _ := update(t, m, keyMsg("down"))
			if down.table.Cursor() != 1 || m.table.Cursor() != 0 {
				t.Fatal("navigation moved both cursors")
			}
			wider, _ := update(t, m, tea.WindowSizeMsg{Width: width * 2, Height: height})
			if wider.table.Width() != width*2 || m.table.Width() != width || m.table.Rows()[0][0] != first || m.View() != before {
				t.Fatal("resize changed the previous page")
			}
			held := wider
			wider.setRows(nil)
			if len(wider.table.Rows()) != 0 || len(held.table.Model.Rows()) != len(packets) || len(m.table.Rows()) != len(packets) || m.View() != before {
				t.Fatal("empty replacement changed the previous selection")
			}
		})
	}
}

// TestModelEditorRecovery retains focus and input ownership across an invalid edit and a live tick.
func TestModelEditorRecovery(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "esc"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			initial := NewModelWithSource("test", nil)
			edit, _ := update(t, initial, keyMsg("/"))
			var failed, corrected Model
			frame := samplePacket(0)
			const valid = "proto=tcp"
			run := chaos.Builder{
				Name: "invalid filter with a concurrent arrival",
				Faults: []chaos.Fault{{
					Inject: func() {
						edit.filterBar.input.SetValue("badfield=bad")
						failed, _ = update(t, edit, keyMsg("enter"))
						failed, _ = update(t, failed, packetMsg(frame))
						failed, _ = update(t, failed, tickMsg(frame.Time))
					},
					Remediate: func() {
						corrected, _ = update(t, failed, keyMsg("esc"))
						corrected, _ = update(t, corrected, keyMsg("/"))
						corrected.filterBar.input.SetValue(valid)
					},
				}},
				During: []func(*testing.T){func(t *testing.T) {
					if initial.filterBar.input.Focused() || initial.filterBar.input.Value() != "" || failed.filterBar.err == nil || !failed.filterBar.input.Focused() || failed.displayed.count() != 1 {
						t.Fatal("invalid input lost focus, changed the old editor or hid the arriving row")
					}
				}},
				After: []func(*testing.T){func(t *testing.T) {
					final, _ := update(t, corrected, keyMsg(key))
					want := ""
					if key == "enter" {
						want = valid
					}
					if final.filterBar.editing || final.filterBar.input.Focused() || final.filterBar.err != nil || final.filterBar.text != want {
						t.Fatal("filter did not recover")
					}
					if !failed.filterBar.input.Focused() || !strings.Contains(failed.View(), "badfield=bad") || !corrected.filterBar.input.Focused() || corrected.filterBar.input.Value() != valid {
						t.Fatal("closing the editor changed an earlier input")
					}
				}},
			}.Build()
			run(t)
		})
	}
}
