package ui

import (
	"context"
	"fmt"
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

const sharedPage = 60

// sharedView lists what was shared in a chat: pictures as a grid, the rest as
// rows.
type sharedView struct {
	id          int64
	name        string
	kind        chat.SharedKind
	list        []chat.Message // newest first
	cursor, top int
	loading     bool
	end         bool
	err         error
}

type sharedMsg struct {
	view *sharedView
	list []chat.Message
	err  error
}

func (m *Model) openShared(id int64, name string, kind chat.SharedKind) tea.Cmd {
	m.shared = &sharedView{id: id, name: name, kind: kind}
	return m.loadShared()
}

func (m *Model) loadShared() tea.Cmd {
	v := m.shared
	if v.loading || v.end {
		return nil
	}
	v.loading = true
	before := 0
	if n := len(v.list); n > 0 {
		before = v.list[n-1].ID
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		list, err := m.backend.Shared(ctx, v.id, v.kind, before, sharedPage)
		return sharedMsg{v, list, err}
	}
}

func (m *Model) gotShared(msg sharedMsg) {
	v := msg.view
	v.loading, v.err = false, msg.err
	if msg.err == nil {
		v.list = append(v.list, msg.list...)
		v.end = len(msg.list) == 0
	}
}

func (v *sharedView) pictures() bool {
	return v.kind == chat.Photos || v.kind == chat.Videos || v.kind == chat.GIFs
}

// sharedGrid returns the size of an entry and how many fit.
func (m *Model) sharedGrid() (w, h, cols, rows int) {
	inner := m.inner()
	width, height := max(1, inner.Dx()-2), max(1, inner.Dy())
	w, h = width, 1
	if m.shared.pictures() {
		w, h = min(20, width), min(8, height)
	}
	return w, h, max(1, width/w), max(1, height/h)
}

func (m *Model) moveShared(by int) tea.Cmd {
	v := m.shared
	v.cursor = min(max(0, v.cursor+by), max(0, len(v.list)-1))
	if v.cursor >= len(v.list)-20 {
		return m.loadShared()
	}
	return nil
}

func (m *Model) keyShared(k tea.KeyPressMsg) tea.Cmd {
	v := m.shared
	_, _, cols, rows := m.sharedGrid()
	switch k.String() {
	case "esc", "q":
		m.shared = nil
	case "h", "left":
		if cols == 1 {
			m.shared = nil
			return nil
		}
		return m.moveShared(-1)
	case "l", "right":
		if cols > 1 {
			return m.moveShared(1)
		}
	case "j", "down":
		return m.moveShared(cols)
	case "k", "up":
		return m.moveShared(-cols)
	case "pgdown", "ctrl+d":
		return m.moveShared(cols * rows)
	case "pgup", "ctrl+u":
		return m.moveShared(-cols * rows)
	case "g", "home":
		return m.moveShared(-len(v.list))
	case "G", "end":
		return m.moveShared(len(v.list))
	case "enter", "o":
		return m.takeShared(v.cursor)
	case "s":
		if v.cursor < len(v.list) {
			return m.save(v.list[v.cursor])
		}
	case "y":
		if v.cursor < len(v.list) {
			text := v.list[v.cursor].Link
			if text == "" {
				text = v.list[v.cursor].Text
			}
			if text != "" {
				return tea.Batch(tea.SetClipboard(text), m.say(tr("Copied"), false))
			}
		}
	}
	return nil
}

// takeShared opens an entry: a picture, a sound, a link or a text.
func (m *Model) takeShared(i int) tea.Cmd {
	v := m.shared
	if i < 0 || i >= len(v.list) {
		return nil
	}
	v.cursor = i
	msg := v.list[i]
	switch {
	case msg.Link != "":
		return m.askLink(msg.Link)
	case msg.File != nil:
		return m.openFile(msg)
	}
	return m.showMenu(msg.Sender, msg.Text,
		menuItem{label: tr("copy text"), run: func() tea.Cmd { return tea.Batch(tea.SetClipboard(msg.Text), m.say(tr("Copied"), false)) }},
		menuItem{label: tr("close")})
}

// nextShared shows the neighbor of an enlarged picture.
func (m *Model) nextShared(by int) tea.Cmd {
	v := m.shared
	for i := v.cursor + by; i >= 0 && i < len(v.list); i += by {
		if f := v.list[i].File; f != nil && enlarges(f) {
			cmd := m.moveShared(i - v.cursor)
			m.viewer = &v.list[i]
			return cmd
		}
	}
	return nil
}

func (m *Model) sharedPane(width, height int) []string {
	v := m.shared
	w, h, cols, visible := m.sharedGrid()
	row := v.cursor / cols
	v.top = max(min(v.top, row), row-visible+1)
	x := m.sidebarWidth() + 2
	m.paneBar("shared", 1, visible*h, rowsOf(len(v.list), cols), visible, v.top, func(top int) tea.Cmd {
		v.top, v.cursor = top, within(v.cursor, top, cols, visible, len(v.list))
		return m.moveShared(0) // loads more near the end
	})

	var rows []string
	for r := v.top; r < v.top+visible && r*cols < len(v.list); r++ {
		lines := make([]string, h)
		for c := 0; c < cols && r*cols+c < len(v.list); c++ {
			i := r*cols + c
			msg := v.list[i]
			style := lipgloss.NewStyle()
			if i == v.cursor {
				style = style.Background(cRow)
			}
			for l := range h {
				text := ""
				switch {
				case !v.pictures():
					text = m.sharedRow(msg, w-2)
				case l == h-1:
					text = sDim.Render(fit(pictureLabel(msg), w-1))
				case l == 0 && !msg.File.HasPicture():
					text = sDim.Render(shown(tr("no preview")))
				}
				lines[l] += style.Render(pad(cut(" "+text, w), w))
				m.zone(x+c*w, 1+(r-v.top)*h+l, w, func() tea.Cmd { return m.takeShared(i) })
			}
		}
		rows = append(rows, lines...)
	}
	switch {
	case v.err != nil:
		rows = append(rows, sRed.Render(" "+fit(chat.CleanLine(tr(v.err.Error())), width-5)))
	case v.loading && len(v.list) == 0:
		rows = append(rows, sDim.Render(shownAfter(tr(" loading…"))))
	case len(v.list) == 0:
		rows = append(rows, sDim.Render(shownAfter(tr(" nothing here"))))
	}
	title := kindTitle(v.kind)
	m.closeZone(width, func() tea.Cmd { m.shared = nil; return nil })
	return box(rows[:min(len(rows), max(0, height-2))], v.name+" · "+title, tr("esc: back"), width, height, cAccent)
}

// closeZone makes the note in the top right corner clickable.
func (m *Model) closeZone(width int, act func() tea.Cmd) {
	m.zone(m.sidebarWidth()+width-14, 0, 14, act)
}

func pictureLabel(msg chat.Message) string {
	label := lang.Date(msg.Date, "2 Jan 2006")
	if msg.File != nil && msg.File.Duration > 0 && msg.File.Motion == "" {
		label = "▶ " + clock(msg.File.Duration) + "  " + label
	}
	return label
}

func (m *Model) sharedRow(msg chat.Message, width int) string {
	text := msg.Summary()
	switch {
	case msg.Link != "":
		text = msg.Link
	case m.shared.kind == chat.Voices:
		text = msg.Sender + "  " + msg.Media
	case msg.File != nil && msg.File.Name != "":
		text = msg.File.Name
	}
	mark := ""
	if p := m.play; p != nil && p.msgID == msg.ID && p.chatID == msg.ChatID {
		mark = sAccent.Render("♪ ")
	}
	date := sDim.Render(fit(lang.Date(msg.Date, "2 Jan 2006"), width))
	if msg.File != nil && msg.File.Size > 0 && m.shared.kind == chat.Files {
		date = sDim.Render(fileSize(msg.File.Size)+"  ") + date
	}
	room := width - 1 - lipgloss.Width(date) - lipgloss.Width(mark)
	return between(mark+sText.Render(fit(chat.CleanLine(text), room)), date, width)
}

func fileSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d kB", (n+1023)/1024)
}

// sharedPlacements lists the pictures in the grid.
func (m *Model) sharedPlacements() []placement {
	v := m.shared
	if !v.pictures() {
		return nil
	}
	w, h, cols, rows := m.sharedGrid()
	if h < 3 {
		return nil
	}
	inner := m.inner()
	row := v.cursor / cols
	top := max(min(v.top, row), row-rows+1)
	var out []placement
	for i := top * cols; i < len(v.list) && i < (top+rows)*cols; i++ {
		msg := v.list[i]
		if !msg.File.HasPicture() {
			continue
		}
		pw, ph := m.cell.fit(msg.File.W, msg.File.H, w-2, h-2)
		if pw == 0 {
			continue
		}
		out = append(out, placement{
			key:  fmt.Sprintf("small:%s:%dx%d", msg.File.Key, pw, ph),
			load: func(ctx context.Context) ([]byte, error) { return m.backend.Image(ctx, msg, false) },
			x:    inner.Min.X + 2 + (i%cols)*w, y: inner.Min.Y + (i/cols-top)*h, w: pw, h: ph,
			clip: image.Rect(inner.Min.X, inner.Min.Y, inner.Max.X, inner.Max.Y),
		})
	}
	return out
}
