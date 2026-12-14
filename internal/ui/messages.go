package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// conversation is the scrollable message list of the open chat.
type conversation struct {
	chat *chat.Chat
	msgs []chat.Message // sorted by ID

	width, height int
	offset        int // first visible line
	follow        bool
	selected      int // message ID, 0 for none

	cell  shape
	play  *playing
	lines []string
	pics  []pic
	spans map[int]span

	loading   bool
	exhausted bool // there is nothing older to load
	// gap is set after jumping to an old message: the newest ones aren't here.
	gap  bool
	goTo int // select this message once it's loaded

	topic     int // in a forum, 0 for all of it
	topicName string
	closed    bool // nobody can write in the topic
	readTo    int  // the newest we told the server we saw in the topic

	marked   map[int]bool // picked to forward or delete together
	revealed map[int]bool // hidden parts are shown
	spots    []spot
}

// pic is space left for the picture of a message.
type pic struct{ id, line, col, cols, rows int }

// span is the range of lines [from, to) which a message covers.
type span struct{ from, to int }

func (c *conversation) find(id int) (int, bool) {
	return sort.Find(len(c.msgs), func(i int) int { return id - c.msgs[i].ID })
}

func (c *conversation) put(m chat.Message) {
	i, found := c.find(m.ID)
	if found {
		c.msgs[i] = m
	} else {
		c.msgs = slices.Insert(c.msgs, i, m)
	}
}

func (c *conversation) remove(id int) {
	i, found := c.find(id)
	if !found {
		return
	}
	c.msgs = slices.Delete(c.msgs, i, i+1)
	if c.selected == id {
		c.selected = 0
		if len(c.msgs) > 0 {
			c.selected = c.msgs[min(i, len(c.msgs)-1)].ID
		}
	}
}

// refresh replaces the newest part of the list with what the server has now.
func (c *conversation) refresh(latest []chat.Message) {
	var pending []chat.Message
	keep := 0
	for _, m := range c.msgs {
		if m.Pending {
			pending = append(pending, m)
		} else if len(latest) > 0 && m.ID < latest[0].ID {
			keep++
		}
	}
	// If nothing overlaps there may be a hole, so start over.
	if keep > 0 && keep == len(c.msgs)-len(pending) {
		keep = 0
		c.exhausted = false
	}
	c.msgs = slices.Concat(c.msgs[:keep:keep], latest)
	for _, m := range pending {
		c.put(m)
	}
}

func (c *conversation) maxOffset() int { return max(0, len(c.lines)-c.height) }

func (c *conversation) scroll(by int) {
	c.offset = min(max(0, c.offset+by), c.maxOffset())
	c.follow = c.offset == c.maxOffset()
}

func (c *conversation) bottom() {
	c.follow = true
	c.offset = c.maxOffset()
}

// move selects the next or previous message and keeps it on screen.
func (c *conversation) move(by int) {
	if len(c.msgs) == 0 {
		return
	}
	i, found := c.find(c.selected)
	switch {
	case !found:
		i = len(c.msgs) - 1
	default:
		i = min(max(0, i+by), len(c.msgs)-1)
	}
	c.choose(c.msgs[i].ID)
}

func (c *conversation) choose(id int) {
	c.selected = id
	c.layout()
	s := c.spans[id]
	if s.to-c.offset > c.height {
		c.offset = s.to - c.height
	}
	if s.from < c.offset {
		c.offset = s.from
	}
	if id == c.msgs[0].ID {
		c.offset = 0
	}
	c.scroll(0)
}

func (c *conversation) at(line int) (int, bool) {
	for _, m := range c.msgs {
		if s := c.spans[m.ID]; line >= s.from && line < s.to {
			return m.ID, true
		}
	}
	return 0, false
}

// layout renders all messages. Unless it follows the newest message, the view
// stays on the message it was showing, even if older ones were added above.
func (c *conversation) layout() {
	anchor, delta := 0, 0
	if !c.follow {
		for _, m := range c.msgs {
			if s, ok := c.spans[m.ID]; ok && s.to > c.offset {
				anchor, delta = m.ID, c.offset-s.from
				break
			}
		}
	}

	c.lines, c.pics, c.spots = c.lines[:0], c.pics[:0], c.spots[:0]
	keyboard := 0 // only the newest one counts
	for i := range c.msgs {
		if c.msgs[i].Keyboard || c.msgs[i].EndKeyboard {
			keyboard = c.msgs[i].ID
		}
	}
	c.spans = make(map[int]span, len(c.msgs))
	if c.exhausted && len(c.msgs) > 0 {
		c.lines = append(c.lines, center(sDim.Render("start of the conversation"), c.width))
	}
	var prev *chat.Message
	for i := range c.msgs {
		m := &c.msgs[i]
		newDay := prev == nil || !sameDay(prev.Date, m.Date)
		if newDay {
			if len(c.lines) > 0 {
				c.lines = append(c.lines, "")
			}
			c.lines = append(c.lines, c.rule(dayName(m.Date, time.Now())))
		}
		header := newDay || prev.Service || prev.SenderID != m.SenderID || m.Date.Sub(prev.Date) > 10*time.Minute
		// Pictures, sounds and files stand apart from what is around them.
		apart := prev != nil && (m.Media != "" || prev.Media != "" || len(prev.Buttons) > 0)
		if prev != nil && m.Album != 0 && m.Album == prev.Album {
			apart, header = false, newDay
		}
		if (header || apart) && len(c.lines) > 0 {
			c.lines = append(c.lines, "")
		}
		from := len(c.lines)
		c.lines = append(c.lines, c.message(m, header, m.ID == keyboard)...)
		c.spans[m.ID] = span{from, len(c.lines)}
		prev = m
	}

	if c.follow {
		c.offset = c.maxOffset()
	} else if s, ok := c.spans[anchor]; ok {
		c.offset = min(max(0, s.from+delta), c.maxOffset())
	} else {
		c.offset = min(c.offset, c.maxOffset())
	}
}

// mine reports whether a message goes on the right. In Saved Messages Telegram
// doesn't always mark our own.
func (c *conversation) mine(m *chat.Message) bool {
	return !m.Service && (m.Out || c.chat.Self && m.Forward == "")
}

// message draws a message: ours against the right edge, all others on the left.
func (c *conversation) message(m *chat.Message, header, keyboard bool) []string {
	mine := c.mine(m)
	full := max(8, c.width-2)
	width := full
	if mine && full > 40 {
		width = full * 4 / 5 // so that long texts look different too
	}
	var out []string
	add := func(s string) { out = append(out, s) }
	// Some lines move as one block, so that they stay aligned.
	var blocks [][2]int
	blockOf := func(i int) int {
		for _, b := range blocks {
			if i >= b[0] && i < b[1] {
				w := 0
				for _, l := range out[b[0]:b[1]] {
					w = max(w, ansi.StringWidth(l))
				}
				return w
			}
		}
		return ansi.StringWidth(out[i])
	}
	firstSpot := len(c.spots)
	touch := func(s spot) {
		s.line, s.id = s.line+len(out), m.ID
		c.spots = append(c.spots, s)
	}
	finish := func() []string {
		widths := make([]int, len(out))
		for i := range out {
			widths[i] = blockOf(i)
		}
		for i := firstSpot; i < len(c.spots); i++ {
			s := &c.spots[i]
			if mine {
				s.col += full - widths[s.line]
			} else {
				s.col += 2
			}
			s.line += len(c.lines)
		}
		for i, l := range out {
			bar := " "
			if c.marked[m.ID] {
				bar = sYellow.Render("◆")
			}
			if !mine {
				if m.ID == c.selected {
					bar = sAccent.Render("▌")
				}
				out[i] = bar + " " + l
				continue
			}
			if m.ID == c.selected {
				bar = sAccent.Render("▐")
			}
			w := widths[i]
			out[i] = strings.Repeat(" ", max(0, full-w)) + pad(l, w) + " " + bar
		}
		return out
	}

	if m.Service {
		for _, l := range wrap(m.Text, width-2) {
			add(sDim.Italic(true).Render("· " + l))
		}
		return finish()
	}
	if header {
		name := sGreen
		if !m.Out {
			name = sAccent
			if c.chat.Kind == chat.Group {
				name = fg(personColor(m.SenderID))
			}
		}
		stamp := m.Date.Format("15:04")
		add(name.Bold(true).Render(cut(m.Sender, width-len(stamp)-2)) + "  " + sDim.Render(stamp))
	}
	if m.Forward != "" {
		add(sDim.Render(cut("↪ forwarded from "+m.Forward, width)))
	}
	if m.ReplyTo != 0 {
		quote := "an earlier message"
		if i, ok := c.find(m.ReplyTo); ok {
			quote = c.msgs[i].Sender + ": " + c.msgs[i].Summary()
		}
		touch(spot{w: min(width, 2+ansi.StringWidth(quote)), kind: onQuote})
		add(sLine.Render("┃ ") + sSubtext.Render(cut(quote, width-2)))
	}
	switch {
	case m.Poll != nil:
		lines, options := pollLines(m.Poll, width)
		for i, at := range options {
			touch(spot{line: at, w: ansi.StringWidth(lines[at]), kind: onOption, i: i})
		}
		blocks = append(blocks, [2]int{len(out), len(out) + len(lines)})
		out = append(out, lines...)
	case m.Place != nil:
		label := "[" + m.Media + "]"
		touch(spot{w: min(width, ansi.StringWidth(label)), kind: onPlace})
		add(sYellow.Render(cut(label, width)))
		where := fmt.Sprintf("%.5f, %.5f", m.Place.Lat, m.Place.Long)
		if m.Place.Address != "" {
			where = m.Place.Address
		}
		touch(spot{w: min(width, 13+ansi.StringWidth(where)), kind: onPlace})
		add(sDim.Render(cut(where+" · "+"show a map", width)))
	case m.File.Playable():
		add(c.soundLine(m, width))
	case m.Media != "":
		if m.File != nil && m.File.HasPreview {
			maxCols, maxRows := min(width, 44), min(16, max(4, c.height*2/3))
			if m.File.Motion != "" {
				maxCols, maxRows = min(width, 36), min(12, max(4, c.height/2))
			}
			if m.File.Kind == chat.Sticker {
				maxCols, maxRows = min(width, 18), min(8, max(4, c.height/2))
			}
			if m.Album != 0 || m.File.Round {
				maxCols, maxRows = min(width, 30), min(10, max(4, c.height/2))
			}
			cols, rows := c.cell.fit(m.File.W, m.File.H, maxCols, maxRows)
			col := 2 // after the bar
			if mine {
				col = full - cols
			}
			c.pics = append(c.pics, pic{m.ID, len(c.lines) + len(out), col, cols, rows})
			for range rows {
				add("")
			}
			if m.File.Kind != chat.Photo && m.File.Kind != chat.Sticker {
				add(sYellow.Render(cut("["+m.Media+"]", width)))
			}
			break
		}
		add(sYellow.Render(cut("["+m.Media+"]", width)))
	}

	var tail string
	if m.Pinned {
		tail += sDim.Render(" pinned")
	}
	if m.Edited {
		tail += sDim.Render(" edited")
	}
	if m.Out {
		switch {
		case m.Pending:
			tail += sDim.Render(" …")
		case m.ID <= c.chat.ReadOutbox:
			tail += sAccent.Render(" ✓✓")
		default:
			tail += sDim.Render(" ✓")
		}
	}
	if m.Text != "" {
		from := len(out)
		hidden := hidesSomething(m) && !c.revealed[m.ID]
		for _, p := range pieces(m.Text, m.Entities, !hidden) {
			if p.code >= 0 {
				for _, l := range codeLines(p.text, m.Entities[p.code].Lang, width) {
					touch(spot{w: ansi.StringWidth(l), kind: onCode, i: p.code})
					add(l)
				}
				continue
			}
			for _, l := range rich(p.text, p.ents, width, !hidden) {
				if hidden && strings.Contains(l, "░") {
					touch(spot{w: ansi.StringWidth(l), kind: onSpoiler})
				}
				add(l)
			}
		}
		blocks = append(blocks, [2]int{from, len(out)})
	}
	// The status goes after the last line if there is room for it.
	if tail != "" {
		last := len(out) - 1
		onPicture := m.Text == "" && len(c.pics) > 0 && c.pics[len(c.pics)-1].id == m.ID
		if ansi.StringWidth(out[last])+ansi.StringWidth(tail) <= width && !onPicture {
			out[last] += tail
		} else {
			add(strings.Replace(tail, " ", "", 1))
		}
	}
	if len(m.Buttons) > 0 && (!m.Keyboard || keyboard) {
		from := len(out)
		for i, row := range m.Buttons {
			line, at := buttonRow(row, width)
			for j, b := range at {
				touch(spot{col: b[0], w: b[1], kind: onButton, i: i, j: j})
			}
			add(line)
		}
		blocks = append(blocks, [2]int{from, len(out)})
	}
	return finish()
}

func (c *conversation) rule(label string) string {
	label = " " + label + " "
	side := max(0, (c.width-ansi.StringWidth(label))/2)
	return sLine.Render(strings.Repeat("─", side)) + sDim.Render(label) +
		sLine.Render(strings.Repeat("─", max(0, c.width-side-ansi.StringWidth(label))))
}

// view returns exactly height lines.
func (c *conversation) view() []string {
	out := make([]string, 0, c.height)
	end := min(len(c.lines), c.offset+c.height)
	if len(c.lines) < c.height { // short conversations sit next to the composer
		out = append(out, make([]string, c.height-len(c.lines))...)
	}
	for _, l := range c.lines[min(c.offset, end):end] {
		out = append(out, l)
	}
	return out
}

func wrap(s string, width int) []string {
	return strings.Split(ansi.Wrap(strings.ReplaceAll(s, "\t", tab), max(1, width), ""), "\n")
}

func cut(s string, width int) string {
	return ansi.Truncate(s, max(0, width), "…")
}

// pad makes s exactly width cells wide.
func pad(s string, width int) string {
	s = cut(s, width)
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func center(s string, width int) string {
	return strings.Repeat(" ", max(0, (width-ansi.StringWidth(s))/2)) + s
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func dayName(t, now time.Time) string {
	switch {
	case sameDay(t, now):
		return "Today"
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "Yesterday"
	case t.Year() == now.Year():
		return t.Format("Monday, 2 January")
	}
	return t.Format("2 January 2006")
}

// shortTime is for the chat list.
func shortTime(t, now time.Time) string {
	switch {
	case t.IsZero():
		return ""
	case sameDay(t, now):
		return t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour:
		return t.Format("Mon")
	case t.Year() == now.Year():
		return t.Format("2 Jan")
	}
	return fmt.Sprint(t.Year())
}
