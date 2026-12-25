package ui

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// scrollbar is drawn over the right border of what it belongs to. Like zones,
// the view records them while drawing.
type scrollbar struct {
	name    string // to find it again while it's dragged
	x, y, h int
	// total, visible and top are in the unit of the list: rows, chats or lines.
	total, visible, top int
	set                 func(top int) tea.Cmd
}

// thumb returns the size and place of the handle.
func (b scrollbar) thumb() (size, at int) {
	size = min(max(1, b.h-1), max(2, b.h*b.visible/b.total)) // two rows are easy to grab
	hidden := b.total - b.visible
	if b.h == size {
		return size, 0
	}
	at = (b.top*(b.h-size) + hidden/2) / hidden
	// Only touch the ends when there's nothing more.
	if b.h-size > 1 {
		if b.top > 0 {
			at = max(at, 1)
		}
		if b.top < hidden {
			at = min(at, b.h-size-1)
		}
	}
	return size, min(max(0, at), b.h-size)
}

// topAt is the first entry to show with the handle at a place.
func (b scrollbar) topAt(at int) int {
	size, _ := b.thumb()
	room := b.h - size
	if room == 0 {
		return 0
	}
	at = min(max(0, at), room)
	return (at*(b.total-b.visible) + room/2) / room
}

// bar adds a scroll bar if there's more than fits.
func (m *Model) bar(b scrollbar) {
	if b.visible > 0 && b.h > 0 && b.total > b.visible {
		m.bars = append(m.bars, b)
	}
}

// paneBar is a bar in the right border of the pane.
func (m *Model) paneBar(name string, y, h, total, visible, top int, set func(int) tea.Cmd) {
	m.bar(scrollbar{name, m.width - 1, y, h, total, visible, top, set})
}

// drawBars puts the bars added since from over the last column of rows.
func (m *Model) drawBars(rows []string, from int) []string {
	for _, b := range m.bars[from:] {
		size, at := b.thumb()
		for i := range b.h {
			if y := b.y + i; y < len(rows) {
				mark := sLine.Render("│")
				if i >= at && i < at+size {
					mark = sAccent.Render("┃")
				}
				rows[y] = ansi.Truncate(rows[y], ansi.StringWidth(rows[y])-1, "") + mark
			}
		}
	}
	return rows
}

// drag is a scroll bar held with the mouse.
type drag struct {
	name string
	grip int // where the handle is held
}

// grab starts dragging if there's a bar. A click beside the handle brings it there.
func (m *Model) grab(x, y int) (tea.Cmd, bool) {
	for _, b := range m.bars {
		// One column is hard to hit, so the one before counts too.
		if x < b.x-1 || x > b.x || y < b.y || y >= b.y+b.h {
			continue
		}
		size, at := b.thumb()
		grip := y - b.y - at
		if grip >= 0 && grip < size {
			m.drag = &drag{b.name, grip}
			return nil, true
		}
		m.drag = &drag{b.name, size / 2}
		return m.dragTo(y), true
	}
	return nil, false
}

func (m *Model) dragTo(y int) tea.Cmd {
	for _, b := range m.bars {
		if m.drag != nil && b.name == m.drag.name {
			if _, at := b.thumb(); y-b.y-m.drag.grip == at {
				return nil // not a whole step yet
			}
			return b.set(b.topAt(y - b.y - m.drag.grip))
		}
	}
	return nil
}

// within moves a cursor as little as needed to be in the rows shown.
func within(cursor, top, cols, rows, count int) int {
	row := min(max(cursor/cols, top), top+rows-1)
	return min(max(0, row*cols+cursor%cols), max(0, count-1))
}

// rowsOf is how many rows a grid needs.
func rowsOf(count, cols int) int { return (count + cols - 1) / cols }

// overText tells if a row belongs to a text being written which is too long
// to be shown whole.
func (m *Model) overText(y int) bool {
	if m.conv.chat == nil || m.record != nil || m.focus == onPath {
		return false
	}
	rows, bottom := m.composer.Height(), m.bodyHeight()-1
	return rows >= m.composer.MaxHeight && y >= bottom-rows && y < bottom
}

// scrollText scrolls the text being written. The text field always shows its
// cursor, so the cursor stays where it is until it would leave the field.
func (m *Model) scrollText(by int) {
	ta := &m.composer
	there, back := ta.CursorUp, ta.CursorDown
	if by > 0 {
		there, back = back, there
	}
	// Moving from the start of a row is much faster in long paragraphs: from
	// anywhere else, the text field searches the whole paragraph for the column.
	info := ta.LineInfo()
	column := info.ColumnOffset
	ta.SetCursorColumn(info.StartColumn)
	// Push the edge of the field with the cursor, then bring the cursor back.
	from, moved := ta.ScrollYOffset(), 0
	for (ta.ScrollYOffset()-from)*by < by*by {
		line, row := ta.Line(), ta.LineInfo().RowOffset
		there()
		if ta.Line() == line && ta.LineInfo().RowOffset == row {
			break // the first or last line
		}
		moved++
	}
	for range min(moved, ta.Height()-1) {
		back()
	}
	info = ta.LineInfo()
	ta.SetCursorColumn(info.StartColumn + min(column, max(0, info.Width-1)))
}

// Clickable keys.

// keyNamed makes the key press which a hint stands for.
func keyNamed(name string) (tea.KeyPressMsg, bool) {
	var k tea.KeyPressMsg
	if rest, ok := strings.CutPrefix(name, "ctrl+"); ok {
		k.Mod, name = tea.ModCtrl, rest
	} else if rest, ok := strings.CutPrefix(name, "alt+"); ok {
		k.Mod, name = tea.ModAlt, rest
	}
	special := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
		"←": tea.KeyLeft, "→": tea.KeyRight, "↑": tea.KeyUp, "↓": tea.KeyDown}
	if code, ok := special[name]; ok {
		k.Code = code
		if name == "space" {
			k.Text = " "
		}
		return k, true
	}
	if utf8.RuneCountInString(name) != 1 {
		return k, false
	}
	k.Code, _ = utf8.DecodeRuneInString(name)
	if k.Mod == 0 {
		k.Text = name
	}
	return k, true
}

// pressing returns what a click on a key does: the same as the key.
func (m *Model) pressing(name string) func() tea.Cmd {
	k, ok := keyNamed(name)
	if !ok {
		return nil
	}
	return func() tea.Cmd { return m.key(k) }
}

// hintZones makes a key and its description clickable. Some hints are for
// several keys: each works for itself, and the description is the last one.
// label is how the key is shown, which may be another one.
func (m *Model) hintZones(x, y int, key, label, text string, limit int) {
	put := func(x, w int, act func() tea.Cmd) {
		if act != nil && x+w <= limit {
			m.zone(x, y, w, act)
		}
	}
	whole := ansi.StringWidth(label) + 1 + ansi.StringWidth(text)
	if key == "1-9" {
		put(x, whole, func() tea.Cmd { return m.chooseFolder((m.folder + 1) % len(m.folders)) })
		return
	}
	if act := m.pressing(key); act != nil {
		put(x, whole, act)
		return
	}
	at := x
	for _, r := range key {
		w := ansi.StringWidth(string(r))
		if act := m.pressing(string(r)); act != nil && r != '/' {
			put(x, whole, act) // later keys cover earlier ones
		}
		at += w
	}
	at = x
	for _, r := range key {
		w := ansi.StringWidth(string(r))
		if r != '/' {
			put(at, w, m.pressing(string(r)))
		}
		at += w
	}
}

// statusZones makes the notes in a top border clickable, like "esc: close".
func (m *Model) statusZones(y int, status string) {
	width := m.width - m.sidebarWidth()
	if ansi.StringWidth(status) > (width-2)/2 {
		return // cut off
	}
	x := m.width - 3 - ansi.StringWidth(status)
	for part := range strings.SplitSeq(status, " · ") {
		w := ansi.StringWidth(part)
		if key, _, ok := strings.Cut(part, ": "); ok && key != "[ ]" {
			if act := m.pressing(key); act != nil {
				m.zone(x, y, w, act)
			}
		} else if part == "←→" {
			m.zone(x, y, 1, m.pressing("←"))
			m.zone(x+1, y, 1, m.pressing("→"))
		} else if key == "[ ]" {
			m.zone(x, y, 1, m.pressing("["))
			m.zone(x+2, y, w-2, m.pressing("]"))
		}
		x += w + 3
	}
}
