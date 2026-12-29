package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
)

// packetTable keeps Bubbles navigation while caching complete, fixed snapshot lines.
type packetTable struct {
	*table.Model
	fixed    []table.Row
	top      int
	rendered string
}

// edit detaches the large Bubbles value before a group of in-place changes.
// Ordinary packet arrivals and ticks share the existing table.
func (t *packetTable) edit() {
	current := *t.Model
	t.Model = &current
}

// process keeps Bubbles' value semantics for a single message.
func (t *packetTable) process(msg tea.Msg) tea.Cmd {
	next, cmd := t.Update(msg)
	t.Model = &next
	return cmd
}

// beginSnapshot gives Bubbles empty rows for cursor movement. Only the page renderer sees packet text.
func (t *packetTable) beginSnapshot(size int) {
	t.edit()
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

// showPage discards the previous scroll offset before moving to a page-relative row.
// WithRows installs the cells without drawing at the old cursor. MoveDown scrolls
// the viewport to reveal the selection, which SetCursor alone does not do.
func (t *packetTable) showPage(rows []table.Row, cursor int) {
	t.SetRows(nil)
	table.WithRows(rows)(t.Model)
	t.MoveDown(cursor - t.Cursor())
}

// resizePage sets the live or offline dimensions before redrawing the selection.
func (t *packetTable) resizePage(width, height int) {
	table.WithColumns(tableColumns(addrWidthFor(width)))(t.Model)
	table.WithWidth(width)(t.Model)
	table.WithHeight(height)(t.Model)
	// Clearing an empty table would move its initial cursor from zero to -1.
	if len(t.Rows()) != 0 {
		t.showPage(t.Rows(), t.Cursor())
	}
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
	if pad, ok := t.pagePadding(visible); ok {
		t.rendered = title + "\n" + strings.Join(lines, pad+"\n") + pad
		return
	}
	vp := viewport.New(t.Width(), height)
	vp.SetContent(strings.Join(lines, "\n"))
	t.rendered = title + "\n" + vp.View()
}

// pagePadding avoids measuring a complete fixed-width page again on each key.
// Bubbles still handles clipping, vertical padding and nontrivial terminal widths.
func (t *packetTable) pagePadding(rows []table.Row) (string, bool) {
	if len(rows) == 0 || len(rows) != t.Height() {
		return "", false
	}
	width := t.Columns()[0].Width
	for _, row := range rows {
		// Prepared rows already have the column's display width. Wide characters
		// and escape sequences take more bytes than the cells they occupy.
		if len(row[0]) != width {
			return "", false
		}
	}
	if t.Width() == 0 {
		return "", true
	}
	const outerSpaces = 2
	extra := t.Width() - width - outerSpaces
	if extra < 0 {
		return "", false
	}
	return strings.Repeat(" ", extra), true
}

// View reuses the rendered page between changes to a fixed selection.
func (t packetTable) View() string {
	if t.fixed != nil {
		return t.rendered
	}
	return t.Model.View()
}
