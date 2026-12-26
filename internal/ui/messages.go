package ui

import (
	"charm.land/lipgloss/v2"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
	"tuigram/internal/rtl"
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
	faces []face
	sharp bool // real pictures, not blocks
	// previews is how links are shown, one of the Previews settings.
	previews string
	spans    map[int]span
	// owners are the photos of albums in a line, which are chosen one by one.
	owners map[int][]int
	// post is shown on top of its comments, and back is where they were opened.
	post, back *chat.Message
	// grid is the album the message being drawn stands for.
	grid []*chat.Message

	loading   bool
	exhausted bool // there is nothing older to load
	// gap is set after jumping to an old message: the newest ones aren't here.
	gap  bool
	goTo int // select this message once it's loaded

	topic     int // in a forum, 0 for all of it
	topicName string
	closed    bool // nobody can write in the topic
	readTo    int  // the newest we told the server we saw in the topic

	// Where to start reading: a line stands above the first message after
	// newAfter. landing is set until the conversation was scrolled there, and
	// seenTo is how far it was read since.
	hasNew   bool
	landing  bool
	newAfter int
	newLine  int
	seenTo   int
	// keepMark is set after marking the open chat as unread, which looking at
	// it would undo at once.
	keepMark bool
	pins     []chat.Message // newest first

	marked   map[int]bool // picked to forward or delete together
	revealed map[int]bool // hidden parts are shown
	spots    []spot
	texts    []textPart
	part     selectedPart // highlighted with the mouse
}

// pic is space left for the picture of a message. web is set for the one in
// the preview of a link.
type pic struct {
	id, line, col, cols, rows int
	web                       bool
}

// face is the small profile picture next to the name of a sender in a group.
type face struct {
	line       int
	who, photo int64
}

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
		if m.ID >= firstPendingID {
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
	case !found && !c.follow:
		i = c.onScreen(by < 0)
	case !found:
		i = len(c.msgs) - 1
	default:
		i = min(max(0, i+by), len(c.msgs)-1)
	}
	c.choose(c.msgs[i].ID)
}

func (c *conversation) choose(id int) {
	c.selected = id // view marks it, so nothing has to be drawn again
	s := c.spans[id]
	if s.to-c.offset > c.height {
		c.offset = s.to - c.height
	}
	if top := s.from - c.barRows(); top < c.offset {
		c.offset = max(0, top)
	}
	if id == c.msgs[0].ID {
		c.offset = 0
	}
	c.scroll(0)
}

// at finds the message at a place, counted from the left of the messages.
func (c *conversation) at(line, col int) (int, bool) {
	for _, p := range c.pics { // several can be side by side
		if line >= p.line && line < p.line+p.rows && col >= p.col && col < p.col+p.cols {
			return p.id, true
		}
	}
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

	c.lines, c.pics, c.spots, c.faces, c.texts = c.lines[:0], c.pics[:0], c.spots[:0], c.faces[:0], c.texts[:0]
	keyboard := 0 // only the newest one counts
	for i := range c.msgs {
		if c.msgs[i].Keyboard || c.msgs[i].EndKeyboard {
			keyboard = c.msgs[i].ID
		}
	}
	if c.barRows() > 0 {
		c.lines = append(c.lines, "") // so that the bar hides nothing at the very top
	}
	c.newLine = -1
	c.spans, c.owners = make(map[int]span, len(c.msgs)), map[int][]int{}
	if c.post != nil {
		c.drawPost()
	} else if c.exhausted && len(c.msgs) > 0 {
		c.lines = append(c.lines, center(sDim.Render(tr("start of the conversation")), c.width))
	}
	var prev *chat.Message
	for i := 0; i < len(c.msgs); i++ {
		m := &c.msgs[i]
		newDay := prev == nil || !sameDay(prev.Date, m.Date)
		if newDay {
			if len(c.lines) > 0 {
				c.lines = append(c.lines, "")
			}
			c.lines = append(c.lines, c.rule(dayName(m.Date, time.Now())))
		}
		if c.hasNew && c.newLine < 0 && !m.Out && !m.Pending && m.ID > c.newAfter {
			if c.newLine = len(c.lines) - 1; !newDay {
				if len(c.lines) > 0 {
					c.lines = append(c.lines, "")
				}
				c.newLine = len(c.lines)
			}
			c.lines = append(c.lines, sAccent.Render(ansi.Strip(c.rule(tr("new messages")))))
			newDay = true // the sender is named again below it
		}
		header := newDay || prev.Service || prev.SenderID != m.SenderID || m.Date.Sub(prev.Date) > 10*time.Minute
		// Pictures, sounds and files stand apart from what is around them.
		apart := prev != nil && (m.Media != "" || prev.Media != "" || len(prev.Buttons) > 0 || c.carded(m) || c.carded(prev))
		if prev != nil && m.Album != 0 && m.Album == prev.Album {
			apart, header = false, newDay
		}
		if (header || apart) && len(c.lines) > 0 {
			c.lines = append(c.lines, "")
		}
		from := len(c.lines)
		if run := c.albumAt(i); run != nil {
			c.drawAlbum(run, header, keyboard)
			i += len(run) - 1
			prev = run[len(run)-1]
			continue
		}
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

// carded reports whether a message has the preview of a link to show.
func (c *conversation) carded(m *chat.Message) bool {
	return m.Web != nil && c.previews != PreviewsOff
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
	firstSpot, firstText := len(c.spots), len(c.texts)
	// In an album, the lines with photos belong to them.
	var owners map[int][]int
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
		for i := firstText; i < len(c.texts); i++ {
			p := &c.texts[i]
			if p.col = 2; mine {
				p.col = full - widths[p.line]
			}
			p.line += len(c.lines)
		}
		for i, l := range out {
			ids := []int{m.ID}
			if o, ok := owners[i]; ok {
				ids = o
				c.owners[len(c.lines)+i] = o
			}
			bar := noMark
			if slices.ContainsFunc(ids, func(id int) bool { return c.marked[id] }) {
				bar = picked()
			}
			if !mine {
				out[i] = bar + " " + l
				continue
			}
			w := widths[i]
			out[i] = strings.Repeat(" ", max(0, full-w)) + pad(l, w) + " " + bar
		}
		return out
	}

	if m.Service {
		for _, l := range wrapShown(m.Text, width-2) {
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
		photo := ""
		if c.chat.Kind == chat.Group && !mine {
			photo = c.face(m, len(out)) + " "
		}
		add(photo + name.Bold(true).Render(fit(m.Sender, width-len(stamp)-5)) + "  " + sDim.Render(stamp))
	}
	if m.Forward != "" {
		line := sDim.Render(tr("↪ forwarded from ")) + sSubtext.Render(m.Forward)
		if m.ForwardChat != 0 {
			line = sDim.Render(tr("↪ forwarded from ")) + sAccent.Render(m.Forward)
			touch(spot{w: min(width, 17+ansi.StringWidth(m.Forward)), kind: onForward})
		}
		add(fit(line, width))
	}
	// A comment on the post itself has no quote: the post is on top.
	if m.ReplyTo != 0 && (c.post == nil || m.ReplyTo != c.post.ID) {
		quote := tr("an earlier message")
		if m.ReplyChat != 0 || m.ReplyQuote != "" {
			quote = m.ReplyQuote
		} else if i, ok := c.find(m.ReplyTo); ok {
			who := c.msgs[i].Sender
			if c.msgs[i].Forward != "" {
				who = "↪ " + c.msgs[i].Forward
			}
			quote = who + ": " + c.msgs[i].Summary()
			if m.Quoted != "" {
				quote = who + ": “" + m.Quoted + "”"
			}
		} else if m.Quoted != "" {
			quote = "“" + m.Quoted + "”"
		}
		touch(spot{w: min(width, 2+ansi.StringWidth(quote)), kind: onQuote})
		add(sLine.Render("┃ ") + sSubtext.Render(shownAs(cut(quote, width-2))))
	}
	switch {
	case c.grid != nil:
		owners = c.tiles(len(out), width, full, mine)
		for range len(owners) {
			add("")
		}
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
		add(sYellow.Render(fit(label, width)))
		where := fmt.Sprintf("%.5f, %.5f", m.Place.Lat, m.Place.Long)
		if m.Place.Address != "" {
			where = m.Place.Address
		}
		touch(spot{w: min(width, 13+ansi.StringWidth(where)), kind: onPlace})
		add(sDim.Render(shownParts(cut(trf("%s · show a map", where), width))))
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
				maxCols, maxRows = min(width, roundCols), min(roundRows, max(4, c.height/2))
			}
			if c.playsHere(m) {
				maxCols, maxRows = min(width, roundPlayCols), min(roundPlayRows, max(4, c.height*2/3))
			}
			cols, rows := c.cell.fit(m.File.W, m.File.H, maxCols, maxRows)
			col := 2 // after the bar
			if mine {
				col = full - cols
			}
			c.pics = append(c.pics, pic{id: m.ID, line: len(c.lines) + len(out), col: col, cols: cols, rows: rows})
			for range rows {
				add("")
			}
			if m.File.Kind != chat.Photo && m.File.Kind != chat.Sticker {
				add(sYellow.Render(fit("["+m.Media+"]", width)))
			}
			break
		}
		add(sYellow.Render(fit("["+m.Media+"]", width)))
	}

	// The preview of a link goes under the text, unless it was sent above it.
	cardLast := false
	web := func() {
		cd := c.webCard(m.Web, width)
		if cd.lines == nil {
			return
		}
		from := len(out)
		for _, l := range cd.lines {
			touch(spot{w: cd.w, kind: onWeb})
			add(l)
		}
		blocks = append(blocks, [2]int{from, len(out)})
		if p := cd.pic; p != nil {
			p.id, p.line = m.ID, len(c.lines)+from+p.line
			if mine {
				p.col += full - cd.w
			} else {
				p.col += 2
			}
			c.pics = append(c.pics, *p)
		}
		cardLast = true
	}
	if m.Web != nil && m.Web.Above {
		web()
		cardLast = false
	}

	var tail string
	if m.Pinned {
		tail += sDim.Render(shownAfter(tr(" pinned")))
	}
	if m.Edited {
		tail += sDim.Render(shownAfter(tr(" edited")))
	}
	if m.Timer > 0 {
		tail += sDim.Render(" " + chat.Span(m.Timer))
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
			var lines []string // in the order they're read
			var drawn []rtl.Line
			skip := 0
			if p.code >= 0 {
				lines, skip = codeLines(p.text, m.Entities[p.code].Lang, width), 1
				for _, l := range lines {
					drawn = append(drawn, rtl.Lines(direction, []string{l}, rtl.Left)...)
				}
			} else {
				for _, part := range rich(p.text, p.ents, width, !hidden) {
					lines = append(lines, part...)
					drawn = append(drawn, rtl.Lines(direction, part, rtl.Auto)...)
				}
			}
			if !hidden { // else a copy would show it
				start := p.from
				if p.code >= 0 {
					start += len(p.text) - len(strings.TrimLeft(p.text, "\n"))
				}
				c.texts = append(c.texts, textPart{id: m.ID, line: len(out) + skip, lines: lines[skip:], drawn: drawn[skip:], from: start, to: p.from + len(p.text)})
			}
			if p.code >= 0 {
				for _, l := range drawn {
					touch(spot{w: ansi.StringWidth(l.Text), kind: onCode, i: p.code})
					add(l.Text)
				}
				continue
			}
			for _, l := range drawn {
				if hidden && strings.Contains(l.Text, "░") {
					touch(spot{w: ansi.StringWidth(l.Text), kind: onSpoiler})
				}
				if l.Slots != nil { // joined letters may have left some space
					l.Text = strings.TrimRight(l.Text, " ")
				}
				add(l.Text)
			}
		}
		blocks = append(blocks, [2]int{from, len(out)})
	}
	if m.Web != nil && !m.Web.Above {
		web()
	}
	// A click on the ticks at its end shows who saw the message.
	ticks := func(line, col int) {
		if !canSeeReaders(m, c.chat) {
			return
		}
		w := 2
		if m.ID <= c.chat.ReadOutbox {
			w = 3
		}
		from := max(0, col+ansi.StringWidth(tail)-w)
		touch(spot{line: line, col: from, w: col + ansi.StringWidth(tail) - from, kind: onTicks})
	}
	// The status goes after the last line if there is room for it.
	if tail != "" {
		last := len(out) - 1
		onPicture := m.Text == "" && (c.grid != nil || len(c.pics) > 0 && c.pics[len(c.pics)-1].id == m.ID)
		if ansi.StringWidth(out[last])+ansi.StringWidth(tail) <= width && !onPicture && !cardLast {
			ticks(last-len(out), ansi.StringWidth(out[last]))
			out[last] += tail
		} else {
			ticks(0, -1) // without the space in front
			add(strings.Replace(tail, " ", "", 1))
		}
	}
	if len(m.Reactions) > 0 {
		rows, at := reactionRows(m.Reactions, width)
		for i, ch := range at {
			touch(spot{line: ch.row, col: ch.col, w: ch.w, kind: onReaction, i: i})
		}
		blocks = append(blocks, [2]int{len(out), len(out) + len(rows)})
		out = append(out, rows...)
	}
	if m.CanComment && c.post == nil {
		label := icons.comment + " " + plural(m.Comments, "comment")
		if m.Comments == 0 {
			label = trf("%s leave a comment", icons.comment)
		}
		touch(spot{w: ansi.StringWidth(label), kind: onComments})
		add(sAccent.Render(shown(label)))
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
	label = " " + shown(label) + " "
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
	out = append(out, c.lines[min(c.offset, end):end]...)
	shown := out[c.height-min(c.height, len(c.lines)):]
	c.point(shown, c.offset)
	if c.part.id != 0 {
		c.highlight(shown, c.offset)
	}
	return out
}

// noMark and picked are at the outer edge of each line of a message.
const noMark = " "

func picked() string { return sYellow.Render("◆") }

// point puts a bar next to the chosen message. It's done to the lines on the
// screen, as drawing all messages again for every step is slow in long chats.
func (c *conversation) point(lines []string, first int) {
	i, ok := c.find(c.selected)
	if !ok {
		return
	}
	mine, s := c.mine(&c.msgs[i]), c.spans[c.selected]
	for at := max(s.from, first); at < min(s.to, first+len(lines)); at++ {
		if ids, ok := c.owners[at]; ok && !slices.Contains(ids, c.selected) {
			continue // another photo of the album
		}
		l := &lines[at-first]
		for _, mark := range []string{picked(), noMark} {
			if mine && strings.HasSuffix(*l, mark) {
				*l = strings.TrimSuffix(*l, mark) + sAccent.Render("▐")
				break
			}
			if !mine && strings.HasPrefix(*l, mark) {
				*l = sAccent.Render("▌") + strings.TrimPrefix(*l, mark)
				break
			}
		}
	}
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
		return tr("Today")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return tr("Yesterday")
	case t.Year() == now.Year():
		return lang.Date(t, "Monday, 2 January")
	}
	return lang.Date(t, "2 January 2006")
}

// shortTime is for the chat list.
func shortTime(t, now time.Time) string {
	switch {
	case t.IsZero():
		return ""
	case sameDay(t, now):
		return t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour:
		return lang.Date(t, "Mon")
	case t.Year() == now.Year():
		return lang.Date(t, "2 Jan")
	}
	return fmt.Sprint(t.Year())
}

// albumAt returns the photos and videos sent together from message i on, if
// there are several. They may have one caption.
func (c *conversation) albumAt(i int) []*chat.Message {
	var run []*chat.Message
	texts := 0
	for j := i; j < len(c.msgs); j++ {
		m := &c.msgs[j]
		f := m.File
		if m.Album == 0 || m.Album != c.msgs[i].Album || f == nil || !f.HasPreview || f.Round ||
			f.Kind != chat.Photo && f.Kind != chat.Video {
			break
		}
		if m.Text != "" {
			texts++
		}
		run = append(run, m)
	}
	if len(run) < 2 || texts > 1 {
		return nil
	}
	return run
}

// drawAlbum shows an album as one message, the caption under the photos. The
// message with the caption stands for all of them.
func (c *conversation) drawAlbum(run []*chat.Message, header bool, keyboard int) {
	carrier := *run[0]
	for _, m := range run {
		if m.Text != "" {
			carrier = *m
		}
	}
	if carrier.ReplyTo == 0 {
		carrier.ReplyTo = run[0].ReplyTo
	}
	carrier.Media, carrier.File = "", nil
	carrier.Reactions = withReactions(run).Reactions
	from, firstPic := len(c.lines), len(c.pics)
	c.grid = run
	c.lines = append(c.lines, c.message(&carrier, header, carrier.ID == keyboard)...)
	c.grid = nil
	c.spans[carrier.ID] = span{from, len(c.lines)}
	for _, p := range c.pics[firstPic:] {
		if p.id != carrier.ID {
			c.spans[p.id] = span{p.line, p.line + p.rows}
		}
	}
}

// tiles leaves room for the photos of an album, a few side by side, from line
// first of the message on. It returns which of them are in each line.
func (c *conversation) tiles(first, width, full int, mine bool) map[int][]int {
	run := c.grid
	perRow := min(3, len(run))
	if len(run) == 4 {
		perRow = 2
	}
	space := min(width, 60)
	owners := map[int][]int{}
	y := first
	for start := 0; start < len(run); start += perRow {
		row := run[start:min(start+perRow, len(run))]
		box := max(4, (space-len(row)+1)/len(row))
		maxRows := min(10, max(4, c.height/2))
		var sizes [][2]int
		total, height := 0, 0
		for _, m := range row {
			cols, rows := c.cell.fit(m.File.W, m.File.H, box, maxRows)
			sizes = append(sizes, [2]int{cols, rows})
			total += cols
			height = max(height, rows)
		}
		total += len(row) - 1
		x := 2 // after the bar
		if mine {
			x = full - total
		}
		for i, m := range row {
			c.pics = append(c.pics, pic{id: m.ID, line: len(c.lines) + y, col: x, cols: sizes[i][0], rows: sizes[i][1]})
			for line := y; line < y+sizes[i][1]; line++ {
				owners[line] = append(owners[line], m.ID)
			}
			x += sizes[i][0] + 1
		}
		for line := y; line < y+height; line++ {
			if _, ok := owners[line]; !ok {
				owners[line] = nil
			}
		}
		y += height
	}
	return owners
}

// drawPost puts the post on top of its comments, as a quote which leads back.
func (c *conversation) drawPost() {
	p := c.post
	lines := wrap(p.Summary(), c.width-4) // with hidden text hidden
	if len(lines) > 3 {
		lines = append(lines[:3:3], "…")
	}
	for _, l := range ordered(lines) {
		c.spots = append(c.spots, spot{line: len(c.lines), col: 0, w: min(c.width, 2+ansi.StringWidth(l)), kind: onPost})
		c.lines = append(c.lines, sLine.Render("┃ ")+sSubtext.Render(cut(l, c.width-4)))
	}
	c.lines = append(c.lines, "")
}

// face leaves room for the picture of the sender at the start of a line, or
// shows the initial instead.
func (c *conversation) face(m *chat.Message, line int) string {
	if m.SenderPhoto != 0 && c.sharp {
		c.faces = append(c.faces, face{len(c.lines) + line, m.SenderID, m.SenderPhoto})
		return "  "
	}
	letter := firstLetters(m.Sender)
	if r := []rune(letter); len(r) > 1 {
		letter = string(r[:1])
	}
	return lipgloss.NewStyle().Background(personColor(m.SenderID)).Foreground(lipgloss.Color("0")).Bold(true).Render(pad(letter, 2))
}
