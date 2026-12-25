package ui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

const finderPage = 50

// finder lists messages which match a search.
type finder struct {
	chatID      int64 // 0 for everywhere
	topic       int
	name, query string
	list        []chat.Message // newest first
	cursor, top int
	loading     bool
	end         bool
	err         error
}

type finderMsg struct {
	view *finder
	list []chat.Message
	err  error
}

// askSearch asks what to look for in a chat, or everywhere.
func (m *Model) askSearch(id int64) tea.Cmd {
	title, name, topic, was := tr("search all messages"), tr("all chats"), 0, ""
	if c := m.chat(id); c != nil {
		title, name = trf("search in %s", c.Name), c.Name
		if m.conv.chat == c {
			topic = m.conv.topic
		}
	}
	if m.finder != nil && m.finder.chatID == id {
		was = m.finder.query
	}
	return m.ask(title, tr("words in the message"), was, 100, func(q string) tea.Cmd {
		if q == "" {
			return nil
		}
		m.finder = &finder{chatID: id, topic: topic, name: name, query: q}
		return m.loadFinder()
	})
}

func (m *Model) loadFinder() tea.Cmd {
	v := m.finder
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
		list, err := m.backend.Search(ctx, v.chatID, v.topic, v.query, before, finderPage)
		return finderMsg{v, list, err}
	}
}

func (m *Model) gotFinder(msg finderMsg) {
	v := msg.view
	v.loading, v.err = false, msg.err
	v.end = msg.err == nil && (len(msg.list) == 0 || v.chatID == 0)
	v.list = append(v.list, msg.list...)
}

func (m *Model) moveFinder(by int) tea.Cmd {
	v := m.finder
	v.cursor = min(max(0, v.cursor+by), max(0, len(v.list)-1))
	if v.cursor >= len(v.list)-15 && len(v.list) > 0 {
		return m.loadFinder()
	}
	return nil
}

func (m *Model) keyFinder(k tea.KeyPressMsg) tea.Cmd {
	v := m.finder
	switch k.String() {
	case "esc", "q", "h", "left":
		m.finder = nil
	case "j", "down":
		return m.moveFinder(1)
	case "k", "up":
		return m.moveFinder(-1)
	case "pgdown", "ctrl+d":
		return m.moveFinder(8)
	case "pgup", "ctrl+u":
		return m.moveFinder(-8)
	case "g", "home":
		return m.moveFinder(-len(v.list))
	case "G", "end":
		return m.moveFinder(len(v.list))
	case "/", "ctrl+f":
		return m.askSearch(v.chatID)
	case "enter", "l", "right":
		if v.cursor < len(v.list) {
			return m.jump(v.list[v.cursor])
		}
	}
	return nil
}

func (m *Model) finderPane(width, height int) []string {
	v := m.finder
	x, inner := m.sidebarWidth()+2, width-4
	space := max(1, (height-2)/2)
	v.top = scrolled(v.top, v.cursor, 1, space)
	m.paneBar("finder", 1, space*2, len(v.list), space, v.top, func(top int) tea.Cmd {
		v.top, v.cursor = top, within(v.cursor, top, 1, space, len(v.list))
		return m.moveFinder(0)
	})
	var rows []string
	for i := v.top; i < len(v.list) && i < v.top+space; i++ {
		msg := v.list[i]
		who := msg.Sender
		if v.chatID == 0 {
			if c := m.chat(msg.ChatID); c != nil && c.Name != who {
				who += trf(" in %s", c.Name)
			}
		}
		bar := "  "
		if i == v.cursor {
			bar = sAccent.Render("▌ ")
		}
		for y := range 2 {
			m.zone(x, 1+len(rows)+y, inner, func() tea.Cmd { v.cursor = i; return m.jump(msg) })
		}
		rows = append(rows, bar+between(sAccent.Render(who), sDim.Render(lang.Date(msg.Date, "2 Jan 2006, 15:04")), inner-2),
			bar+snippet(msg.Summary(), v.query, inner-2))
	}
	switch {
	case v.err != nil:
		rows = append(rows, sRed.Render(cut("  "+chat.CleanLine(tr(v.err.Error())), inner)))
	case v.loading && len(v.list) == 0:
		rows = append(rows, sDim.Render(tr("  searching…")))
	case len(v.list) == 0:
		rows = append(rows, sDim.Render(tr("  nothing found")))
	}
	m.statusZones(0, tr("/: search again · esc: close"))
	return box(rows[:min(len(rows), max(0, height-2))], trf("“%s” in %s", v.query, v.name), tr("/: search again · esc: close"), width, height, cAccent)
}

// snippet shows the part of a text around what was searched for.
func snippet(text, query string, width int) string {
	at, n := matchAt(text, query)
	if at < 0 {
		return sSubtext.Render(cut(text, width))
	}
	before := text[:at]
	if room := max(0, width/3); ansi.StringWidth(before) > room {
		before = "…" + ansi.TruncateLeft(before, ansi.StringWidth(before)-room, "")
	}
	return cut(sSubtext.Render(before)+sText.Bold(true).Render(text[at:at+n])+sSubtext.Render(text[at+n:]), width)
}

// matchAt finds a text regardless of upper and lower case.
func matchAt(text, query string) (at, length int) {
	for i := range text {
		for j := i; j <= len(text); j++ {
			if j-i > 4*len(query) {
				break
			}
			if (j == len(text) || text[j]&0xC0 != 0x80) && j > i && strings.EqualFold(text[i:j], query) {
				return i, j - i
			}
		}
	}
	return -1, 0
}
