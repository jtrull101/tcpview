package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/viewport"
)

// packetTable keeps Bubbles navigation while caching complete, fixed snapshot lines.
type packetTable struct {
	table.Model
	fixed    []table.Row
	top      int
	rendered string
}

// beginSnapshot gives Bubbles empty rows for cursor movement. Only the page renderer sees packet text.
func (t *packetTable) beginSnapshot(size int) {
	t.fixed = make([]table.Row, size)
	t.top = 0
	t.Model.SetRows(make([]table.Row, size))
}

// SetRows releases the cached page when switching to ordinary live or offline rows.
func (t *packetTable) SetRows(rows []table.Row) {
	t.fixed = nil
	t.rendered = ""
	t.Model.SetRows(rows)
}

// Rows exposes the prepared cells of the active view.
func (t packetTable) Rows() []table.Row {
	if t.fixed != nil {
		return t.fixed
	}
	return t.Model.Rows()
}

// renderSnapshot keeps the selection in view and formats only the active page.
func (t *packetTable) renderSnapshot(styles table.Styles) {
	cursor := t.Cursor()
	height := t.Height()
	lastTop := max(0, len(t.fixed)-height)
	// Move only as far as needed to reveal the cursor, including after a resize.
	t.top = min(lastTop, max(0, min(t.top, cursor), cursor-height+1))
	title := styles.Header.Render(t.Columns()[0].Title)
	visible := t.fixed[t.top:min(len(t.fixed), t.top+height)]
	lines := make([]string, len(visible))
	for i, row := range visible {
		line := " " + row[0] + " "
		if t.top+i == cursor {
			line = styles.Selected.Render(line)
		}
		lines[i] = line
	}
	vp := viewport.New(t.Width(), height)
	vp.SetContent(strings.Join(lines, "\n"))
	t.rendered = title + "\n" + vp.View()
}

// View reuses the rendered page between changes to a fixed selection.
func (t packetTable) View() string {
	if t.fixed != nil {
		return t.rendered
	}
	return t.Model.View()
}
