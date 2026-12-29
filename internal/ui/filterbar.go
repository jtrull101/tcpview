package ui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/jtrull101/tcpview/internal/filter"
)

// filterBarState holds everything about the "/"-triggered filter editor:
// the text input, the last successfully applied Filter (and its source
// text, so re-opening the editor starts from what's currently active
// rather than blank), and any parse error from the most recent attempt.
type filterBarState struct {
	editing bool
	input   *textinput.Model
	active  filter.Filter
	text    string // raw expression behind `active`, "" means no filter
	err     error
}

// newFilterBarState keeps the editor out of model copies on each capture event.
func newFilterBarState() filterBarState {
	ti := textinput.New()
	ti.Placeholder = "proto=tcp dport=443 src=10.0.0.0/24"
	ti.CharLimit = 200
	ti.Width = 60
	return filterBarState{input: &ti}
}

// startEditing prepares a private editor with the last accepted expression.
func (f *filterBarState) startEditing() {
	f.editing = true
	f.err = nil
	input := *f.input
	input.SetValue(f.text)
	input.CursorEnd()
	f.input = &input
}

// cancelEditing leaves the active filter and the previous model's focus unchanged.
func (f *filterBarState) cancelEditing() {
	f.editing = false
	f.err = nil
	input := *f.input
	input.Blur()
	f.input = &input
}

// apply commits a successfully parsed filter and exits edit mode.
func (f *filterBarState) apply(active filter.Filter) {
	f.active = active
	f.text = f.input.Value()
	f.cancelEditing()
}

// view displays the editor or the active expression. Each screen owns its navigation hints.
func (f filterBarState) view() string {
	if f.editing {
		s := fmt.Sprintf("filter: %s\n", f.input.View())
		if f.err != nil {
			s += fmt.Sprintf("  %v\n", f.err)
		}
		s += "enter apply  esc cancel\n"
		return s
	}
	if f.text != "" {
		return fmt.Sprintf("filter: %s  (/ edit, clear with an empty expression)\n", f.text)
	}
	return ""
}

// liveView adds the live shortcuts only while the table owns keyboard input.
func (f filterBarState) liveView() string {
	if f.editing {
		return f.view()
	}
	if f.text != "" {
		return f.view() + "q quit\n"
	}
	return "/ filter  q quit\n"
}
