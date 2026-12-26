package ui

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// Pinned messages.

// maxPins is how many pinned messages are listed.
const maxPins = 100

type pinsMsg struct {
	open int
	list []chat.Message
	err  error
}

// loadPins asks for the pinned messages of the open chat.
func (m *Model) loadPins() tea.Cmd {
	c := m.conv.chat
	if c == nil || c.Secret != nil || m.conv.topic != 0 && !c.Forum { // comments have none
		return nil
	}
	id, topic, open := c.ID, m.conv.topic, m.open
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		list, err := m.backend.Pinned(ctx, id, topic, maxPins)
		return pinsMsg{open, list, err}
	}
}

// gotPins says nothing about errors: the chat works without the bar.
func (m *Model) gotPins(msg pinsMsg) {
	if msg.open == m.open && msg.err == nil {
		m.conv.pins = msg.list
		m.conv.layout()
	}
}

func (m *Model) gotPinsChanged(e chat.PinsChanged) tea.Cmd {
	c := &m.conv
	if c.chat == nil || c.chat.ID != e.ChatID {
		return nil
	}
	for i := range c.msgs {
		if slices.Contains(e.IDs, c.msgs[i].ID) {
			c.msgs[i].Pinned = e.Pinned
		}
	}
	c.layout()
	return m.loadPins()
}

// barRows is how many rows the bar with the pinned message covers. It lies over
// the messages, which have an empty line for it at the very top.
func (c *conversation) barRows() int {
	if len(c.pins) == 0 || c.post != nil || c.height < 4 {
		return 0
	}
	return 1
}

func (m *Model) pinBar() string {
	c := &m.conv
	count := ""
	if n := len(c.pins); n > 1 {
		count = " " + shown(trf("%d pinned", n))
	}
	text := cut(chat.CleanLine(c.pins[0].Sender+": "+c.pins[0].Summary()), max(0, c.width-3-ansi.StringWidth(count)))
	return pad(sAccent.Render("⌃ ")+sSubtext.Render(shownAs(text)), c.width-ansi.StringWidth(count)) + sDim.Render(count)
}

// showPins goes to the pinned message, or lists them if there are several.
func (m *Model) showPins() tea.Cmd {
	c := &m.conv
	switch {
	case c.chat == nil:
		return nil
	case len(c.pins) == 0:
		return m.say(tr("Nothing is pinned here"), false)
	case len(c.pins) == 1:
		return m.jumpHere(c.pins[0])
	}
	var items []menuItem
	for _, msg := range c.pins {
		items = append(items, menuItem{label: cut(chat.CleanLine(msg.Summary()), 200), note: msg.Sender + " · " + shortTime(msg.Date, time.Now()),
			run: func() tea.Cmd { return m.jumpHere(msg) }})
	}
	return m.showSearch(tr("pinned messages"), "", items...)
}

// jumpHere stays in the topic, if one is open.
func (m *Model) jumpHere(msg chat.Message) tea.Cmd {
	if m.conv.topic != 0 {
		msg.Topic = m.conv.topic
	}
	return m.jump(msg)
}

// Pinned chats.

func (m *Model) togglePinned(c *chat.Chat) tea.Cmd {
	if c.Secret != nil {
		return m.say(tr("That doesn't work with secret chats"), false)
	}
	id, on, ok := c.ID, !c.Pinned, trf("Unpinned %s", c.Name)
	if on {
		ok = trf("%s is at the top now", c.Name)
		if m.folders[m.folder].from != nil {
			ok = trf("%s is at the top of \"all\" now; this folder has its own pins", c.Name)
		}
	}
	return m.do(tr("That didn't work"), ok, func(ctx context.Context) error { return m.backend.PinChat(ctx, id, on) }, m.reload)
}
