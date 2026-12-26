package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// startAtNew makes the open chat start at the first message we haven't read,
// and returns what to load for it.
func (m *Model) startAtNew(topic *chat.Topic) chat.HistoryQuery {
	c := &m.conv
	unread, read := c.chat.Unread, c.chat.ReadInbox
	switch {
	case topic != nil:
		unread, read = topic.Unread, topic.ReadInbox
	case c.chat.Forum: // read topic by topic, so there's no such place
		unread = 0
	}
	if unread == 0 {
		return chat.HistoryQuery{}
	}
	c.hasNew, c.landing, c.newAfter = true, true, read
	if unread <= pageSize/2 { // among the newest
		return chat.HistoryQuery{}
	}
	c.gap, c.follow = true, false
	return chat.HistoryQuery{Around: max(1, read)}
}

// land scrolls to the first new message, or stays at the end if all fit.
func (c *conversation) land() {
	c.landing = false
	if c.newLine >= 0 {
		c.offset = max(0, c.newLine-c.barRows())
	} else {
		c.offset = c.maxOffset()
	}
	c.scroll(0)
	c.layout()
}

// onScreen returns the index of the first or the last message in the window.
func (c *conversation) onScreen(last bool) int {
	at := len(c.msgs) - 1
	for i, msg := range c.msgs {
		s, ok := c.spans[msg.ID]
		if !ok || s.from < c.offset+c.barRows() {
			continue
		}
		if s.to > c.offset+c.height {
			if last {
				return max(0, i-1)
			}
			return i
		}
		if at = i; !last {
			return i
		}
	}
	return at
}

// noteSeen remembers how far the new messages were read, for readSoFar.
func (m *Model) noteSeen() {
	c := &m.conv
	if c.chat == nil || !c.hasNew || c.landing || c.loading || !m.termFocused || m.covered() || !m.paneVisible() {
		return
	}
	for _, msg := range c.msgs {
		if s, ok := c.spans[msg.ID]; ok && !msg.Pending && s.to <= c.offset+c.height {
			c.seenTo = max(c.seenTo, msg.ID)
		}
	}
}

// readSoFar tells the server what we read of a chat we leave before its end, so
// that it starts there the next time.
func (m *Model) readSoFar() tea.Cmd {
	c := m.conv.chat
	if c == nil || c.Outside || c.Forum || m.conv.topic != 0 || c.Unread == 0 || !m.conv.hasNew || m.conv.seenTo <= c.ReadInbox {
		return nil
	}
	id, last := c.ID, m.conv.seenTo
	for _, msg := range m.conv.msgs {
		if !msg.Out && !msg.Pending && msg.ID > c.ReadInbox && msg.ID <= last {
			c.Unread = max(0, c.Unread-1)
		}
	}
	c.ReadInbox = last
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		if m.opts.Notify != nil {
			m.opts.Notify.Clear(id, last)
		}
		return readMsg{m.backend.MarkRead(ctx, id, 0, last)}
	}
}

// toggleRead marks a chat as read without opening it, or as unread.
func (m *Model) toggleRead(c *chat.Chat) tea.Cmd {
	if c.Secret != nil { // reading starts the timers of its messages
		return m.say(tr("That doesn't work with secret chats"), false)
	}
	id, last, unread, marked, forum := c.ID, c.LastID, c.Unread > 0, c.Marked, c.Forum
	if !c.New() {
		return m.do(tr("That didn't work"), trf("Marked %s as unread", c.Name), func(ctx context.Context) error { return m.backend.MarkUnread(ctx, id, true) },
			func() tea.Cmd { return m.event(chat.MarkChanged{ChatID: id, Marked: true}) })
	}
	return m.do(tr("That didn't work"), trf("Marked %s as read", c.Name), func(ctx context.Context) error {
		if marked {
			if err := m.backend.MarkUnread(ctx, id, false); err != nil {
				return err
			}
		}
		if !unread {
			return nil
		}
		if forum { // each topic is read on its own
			topics, err := m.backend.Topics(ctx, id)
			if err != nil {
				return err
			}
			for _, t := range topics {
				if t.Unread > 0 {
					if err := m.backend.MarkRead(ctx, id, t.ID, t.LastID); err != nil {
						return err
					}
				}
			}
		}
		return m.backend.MarkRead(ctx, id, 0, last)
	}, func() tea.Cmd {
		m.event(chat.MarkChanged{ChatID: id})
		if c := m.chat(id); c != nil && c.LastID > last { // more came meanwhile
			return m.reload()
		}
		return m.event(chat.ReadInbox{ChatID: id, MaxID: last})
	})
}
