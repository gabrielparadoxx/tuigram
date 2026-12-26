package ui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/rtl"
)

// Selecting text with the mouse, in messages and in the text being written.

// maxQuote is how much of a message Telegram quotes in a reply.
const maxQuote = 1024

// textPart is where a part of the text of a message was drawn. Its lines are
// as they were before anything was put around them.
type textPart struct {
	id, line, col int
	lines         []string
	drawn         []rtl.Line // the same, in the order they are shown
	from, to      int        // bytes of the text of the message
}

// textRow is a line of a message with the place of each letter in its text.
type textRow struct {
	line, col int
	cells     []textCell // in the order of the text
	from, to  int
	fromRight bool // it's read from right to left
}

type textCell struct{ x, w, from, to int }

// rows finds the letters on screen in the text they come from. Wrapping drops
// spaces, tabs become spaces, and code is filled up with them.
func (p textPart) rows(text string) []textRow {
	src, at := text[:p.to], p.from
	var out []textRow
	for i, l := range p.lines {
		if i > 0 { // either the text has a new line here, or it was wrapped
			if rest := strings.TrimLeft(src[at:], " \t"); strings.HasPrefix(rest, "\n") {
				at = len(src) - len(rest) + 1
			}
		}
		row := textRow{line: p.line + i, col: p.col, from: -1}
		var slots []rtl.Slot
		if i < len(p.drawn) {
			slots, row.fromRight = p.drawn[i].Slots, p.drawn[i].FromRight
		}
		x, n, tabs := 0, 0, 0
		for s := ansi.Strip(l); s != ""; {
			letter, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
			if letter == "" {
				break
			}
			s = s[len(letter):]
			from, to := at, at
			switch {
			case tabs > 0 && letter == " ":
				tabs--
				from = at - 1
			case strings.HasPrefix(src[at:], letter):
				to, tabs = at+len(letter), 0
			case letter == " ":
				if strings.HasPrefix(src[at:], "\t") {
					to, tabs = at+1, len(tab)-1
				}
			default:
				tabs = 0
				from = len(src) - len(strings.TrimLeftFunc(src[at:], unicode.IsSpace))
				next, _ := ansi.FirstGraphemeCluster(src[from:], ansi.GraphemeWidth)
				to = from + len(next)
			}
			at = to
			cell := textCell{x, w, from, to}
			if n < len(slots) {
				cell.x, cell.w = slots[n].X, slots[n].W
			}
			n++
			if last := len(row.cells) - 1; from < to && slots != nil && last >= 0 && row.cells[last].x == cell.x {
				row.cells[last].to = to // two letters drawn as one
			} else if from < to {
				row.cells = append(row.cells, cell)
				if row.from < 0 {
					row.from = from
				}
			}
			x += w
		}
		if row.from < 0 {
			row.from = at
		}
		row.to = at
		out = append(out, row)
	}
	return out
}

// textRows are the lines with the text of a message.
func (c *conversation) textRows(id int) []textRow {
	i, ok := c.find(id)
	if !ok {
		return nil
	}
	var out []textRow
	for _, p := range c.texts {
		if p.id == id && p.to <= len(c.msgs[i].Text) {
			out = append(out, p.rows(c.msgs[i].Text)...)
		}
	}
	return out
}

// letterAt returns the letter at a place, or the nearest end of a line.
func letterAt(rows []textRow, line, col int) (from, to int) {
	i := slices.IndexFunc(rows, func(r textRow) bool { return r.line >= line })
	if i < 0 {
		end := rows[len(rows)-1].to
		return end, end
	}
	r := rows[i]
	if r.line > line {
		return r.from, r.from
	}
	left, right := r.from, r.to
	if r.fromRight {
		left, right = r.to, r.from
	}
	if col < r.col {
		return left, left
	}
	for _, c := range r.cells {
		if x := col - r.col; x >= c.x && x < c.x+c.w {
			return c.from, c.to
		}
	}
	return right, right
}

// selectedPart is the part of a message which is highlighted.
type selectedPart struct{ id, from, to int }

// highlight shows the selected part in the lines from first on.
func (c *conversation) highlight(lines []string, first int) {
	for _, r := range c.textRows(c.part.id) {
		i := r.line - first
		if i < 0 || i >= len(lines) {
			continue
		}
		// Where the direction changes, one part of the text is several here.
		cells := slices.SortedFunc(slices.Values(r.cells), func(a, b textCell) int { return a.x - b.x })
		from, to := -1, 0
		mark := func() {
			if from >= 0 {
				l := lines[i]
				lines[i] = ansi.Truncate(l, from, "") + sText.Reverse(true).Render(ansi.Strip(ansi.Cut(l, from, to))) + ansi.TruncateLeft(l, to, "")
			}
			from = -1
		}
		for _, l := range cells {
			if l.from >= c.part.to || l.to <= c.part.from {
				mark()
				continue
			}
			if from < 0 {
				from = r.col + l.x
			}
			to = r.col + l.x + l.w
		}
		mark()
	}
}

// heldText is the mouse button held down on the text of a message. Until it
// moves it may still become a click.
type heldText struct {
	press    tea.Mouse
	chat     int64
	id       int
	text     string
	from, to int // the letter it started on
	moved    bool
}

// textPlace is a place on the screen, in lines of the conversation.
func (m *Model) textPlace(e tea.Mouse) (line, col int) {
	return e.Y - 1 + m.conv.offset - max(0, m.conv.height-len(m.conv.lines)), e.X - m.sidebarWidth() - 2
}

// hold reports whether a press is on the text of a message. What it does is
// decided when the button is released.
func (m *Model) hold(e tea.Mouse) bool {
	if m.conv.chat == nil || m.covered() || m.record != nil || !m.paneVisible() ||
		e.X <= m.sidebarWidth() || e.X >= m.width-1 || e.Y < 1 || e.Y > m.conv.height {
		return false
	}
	line, col := m.textPlace(e)
	for _, p := range m.conv.texts {
		if line < p.line || line >= p.line+len(p.lines) {
			continue
		}
		i, ok := m.conv.find(p.id)
		if !ok {
			return false
		}
		from, to := letterAt(m.conv.textRows(p.id), line, col)
		m.held = &heldText{press: e, chat: m.conv.chat.ID, id: p.id, text: m.conv.msgs[i].Text, from: from, to: to}
		return true
	}
	return false
}

// stretch selects up to where the mouse is now.
func (m *Model) stretch(e tea.Mouse) tea.Cmd {
	if m.writing != nil {
		m.stretchWriting(e)
		return nil
	}
	h := m.held
	if h == nil || !h.moved && e.X == h.press.X && e.Y == h.press.Y {
		return nil
	}
	if !m.stillHeld() {
		m.letGo()
		return nil
	}
	h.moved = true
	// At the edges it goes on.
	if e.Y < 1 {
		m.conv.scroll(-1)
	} else if e.Y > m.conv.height {
		m.conv.scroll(1)
	}
	e.Y = min(max(1, e.Y), m.conv.height)
	rows := m.conv.textRows(h.id)
	if len(rows) == 0 {
		return nil
	}
	line, col := m.textPlace(e)
	from, to := letterAt(rows, line, col)
	m.conv.part = selectedPart{h.id, min(from, h.from), max(to, h.to)}
	return nil
}

// stillHeld is false once the message changed or is gone.
func (m *Model) stillHeld() bool {
	if m.conv.chat == nil || m.conv.chat.ID != m.held.chat || m.covered() {
		return false
	}
	i, ok := m.conv.find(m.held.id)
	return ok && m.conv.msgs[i].Text == m.held.text
}

func (m *Model) letGo() {
	m.held, m.conv.part = nil, selectedPart{}
}

// release ends a selection, or does what a click does if there's none.
func (m *Model) release() tea.Cmd {
	if m.writing != nil {
		m.writing = nil
		m.composer.EndSelection()
		return m.copySelected("")
	}
	h, part := m.held, m.conv.part
	if h == nil {
		return nil
	}
	ok := m.stillHeld()
	m.letGo()
	switch {
	case !ok:
		return nil
	case !h.moved:
		return m.click(h.press)
	}
	i, _ := m.conv.find(h.id)
	return m.partMenu(m.conv.msgs[i], part.from, part.to)
}

// partMenu offers what can be done with a part of a message.
func (m *Model) partMenu(msg chat.Message, from, to int) tea.Cmd {
	part := strings.TrimRightFunc(msg.Text[from:to], unicode.IsSpace)
	to = from + len(part)
	part = strings.TrimLeftFunc(part, unicode.IsSpace)
	from = to - len(part)
	if part == "" {
		return nil
	}
	items := []menuItem{{label: tr("copy"), run: func() tea.Cmd {
		return tea.Batch(tea.SetClipboard(part), m.say(tr("Copied"), false))
	}}}
	if m.conv.chat.CanSend && !msg.Pending {
		note := tr("the part is too long to quote")
		if m.secretHere() {
			note = ""
		}
		it := menuItem{label: tr("reply to this part"), run: func() tea.Cmd {
			m.replyTo, m.quote = msg.ID, quoteOf(msg, from, to)
			return m.compose()
		}}
		if units(part) > maxQuote || m.secretHere() {
			it = menuItem{label: tr("reply to the message"), note: note, run: func() tea.Cmd {
				m.replyTo, m.quote = msg.ID, nil
				return m.compose()
			}}
		}
		items = append(items, it)
	}
	return m.showMenu(tr("selected text"), cut(chat.CleanLine(part), 200), items...)
}

func units(s string) int { return len(utf16.Encode([]rune(s))) }

// quoteOf describes a part of a message, with the formatting in it.
func quoteOf(msg chat.Message, from, to int) *chat.Excerpt {
	q := &chat.Excerpt{Text: msg.Text[from:to], At: units(msg.Text[:from])}
	for _, e := range msg.Entities {
		e.From, e.To = max(e.From, from)-from, min(e.To, to)-from
		if e.From < e.To {
			q.Entities = append(q.Entities, e)
		}
	}
	return q
}

// The text being written.

// place is where the mouse was pressed in the text field, in lines of the text.
type place struct{ x, line int }

// holdWriting puts the cursor where the mouse is, and starts selecting there.
func (m *Model) holdWriting(e tea.Mouse) {
	x, y := e.X-m.sidebarWidth()-2, e.Y-(m.bodyHeight()-1-m.composer.Height())
	if y < 0 || y >= m.composer.Height() {
		return
	}
	m.composer.BeginSelection(x, y)
	m.writing = &place{x, y + m.composer.ScrollYOffset()}
}

func (m *Model) stretchWriting(e tea.Mouse) {
	x, y := e.X-m.sidebarWidth()-2, e.Y-(m.bodyHeight()-1-m.composer.Height())
	y = min(max(-1, y), m.composer.Height()) // one line more scrolls
	line := y + m.composer.ScrollYOffset()
	if line > m.writing.line || line == m.writing.line && x > m.writing.x {
		x++ // with the letter under the mouse
	}
	m.composer.ExtendSelection(x, y)
	m.composer, _ = m.composer.Update(nil) // scrolls to the cursor
}

// copySelected copies what is selected in the text field, unless it still is
// what was selected before.
func (m *Model) copySelected(before string) tea.Cmd {
	s := m.composer.SelectedText()
	if s == "" || s == before {
		return nil
	}
	return tea.Batch(tea.SetClipboard(s), m.say(tr("Copied"), false))
}
