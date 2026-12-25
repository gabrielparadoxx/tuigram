package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// nextMention goes to the oldest message which mentions or answers us and which
// we haven't seen, then to the one after it.
func (m *Model) nextMention(id int64) tea.Cmd {
	c := m.chat(id)
	if c == nil || c.Outside {
		return nil
	}
	after := 0
	if m.mentionAt.chat == id && m.conv.chat == c {
		after = m.mentionAt.id
	}
	open := m.open
	var msg chat.Message
	var found bool
	return m.do(tr("Couldn't look for mentions"), "", func(ctx context.Context) (err error) {
		msg, found, err = m.backend.NextMention(ctx, id, after)
		if err == nil && !found && after != 0 { // start over
			msg, found, err = m.backend.NextMention(ctx, id, 0)
		}
		return err
	}, func() tea.Cmd {
		if m.open != open || m.covered() {
			return nil // somewhere else by now
		}
		if !found {
			m.mentionAt.id = 0
			if c := m.chat(id); c != nil {
				c.Mentions = 0
			}
			return m.say(tr("No new mentions here"), false)
		}
		m.mentionAt.chat, m.mentionAt.id = id, msg.ID
		return m.jump(msg)
	})
}

// sawMention counts one less in the open chat.
func (m *Model) sawMention(msg *chat.Message) {
	msg.Mention = false
	m.conv.chat.Mentions = max(0, m.conv.chat.Mentions-1)
}

// markMentions tells the server which mentions are on the screen. Those in voice
// and video messages wait until they are played, as their senders are told.
func (m *Model) markMentions() tea.Cmd {
	c := &m.conv
	if c.chat == nil || c.chat.Outside || !m.termFocused || m.covered() || !m.paneVisible() {
		return nil
	}
	var ids []int
	for i := range c.msgs {
		msg := &c.msgs[i]
		if !msg.Mention || msg.Listened() {
			continue
		}
		if s, ok := c.spans[msg.ID]; ok && s.from < c.offset+c.height && s.to > c.offset {
			m.sawMention(msg)
			ids = append(ids, msg.ID)
		}
	}
	return m.tellMentions(c.chat.ID, ids)
}

// played is for a mention in a voice or video message.
func (m *Model) played(msg chat.Message) tea.Cmd {
	c := &m.conv
	if !msg.Mention || !msg.Listened() || c.chat == nil || c.chat.ID != msg.ChatID {
		return nil
	}
	i, ok := c.find(msg.ID)
	if !ok || !c.msgs[i].Mention {
		return nil
	}
	m.sawMention(&c.msgs[i])
	return m.tellMentions(msg.ChatID, []int{msg.ID})
}

func (m *Model) tellMentions(chatID int64, ids []int) tea.Cmd {
	if len(ids) == 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		return readMsg{m.backend.ReadMentions(ctx, chatID, ids)}
	}
}

// gotMentionsRead is about what another device showed.
func (m *Model) gotMentionsRead(e chat.MentionsRead) tea.Cmd {
	affects := func(id int64) bool { return id == e.ChatID || e.ChatID == 0 && !chat.OwnIDSpace(id) }
	left := len(e.IDs)
	if c := &m.conv; c.chat != nil && affects(c.chat.ID) {
		for _, id := range e.IDs {
			if i, ok := c.find(id); ok {
				left--
				if c.msgs[i].Mention {
					m.sawMention(&c.msgs[i])
				}
			}
		}
	}
	for _, c := range m.chats {
		if left > 0 && c.Mentions > 0 && affects(c.ID) {
			return m.reload() // for the right number
		}
	}
	return nil
}

func canSeeReaders(msg *chat.Message, c *chat.Chat) bool {
	return msg.Out && !msg.Pending && !msg.Service && !c.Self && c.Secret == nil && (c.Kind == chat.User || c.Kind == chat.Group)
}

// showReaders lists who saw one of our messages.
func (m *Model) showReaders(msg *chat.Message) tea.Cmd {
	c := m.conv.chat
	switch {
	case msg == nil || !msg.Out || msg.Pending || msg.Service:
		return m.say(tr("Pick one of your own messages to see who read it"), false)
	case c.Kind == chat.Channel:
		return m.say(tr("Telegram doesn't say who saw a post in a channel"), false)
	case c.Secret != nil:
		return m.say(tr("Telegram doesn't say when a secret message was read"), false)
	case !canSeeReaders(msg, c):
		return m.say(tr("There's nobody here to read it"), false)
	}
	id, chatID, open, note := msg.ID, msg.ChatID, m.open, cut(msg.Summary(), 200)
	var list []chat.Reader
	return m.do(tr("Couldn't see who read it"), "", func(ctx context.Context) (err error) {
		list, err = m.backend.Readers(ctx, chatID, id)
		return err
	}, func() tea.Cmd {
		if m.open != open || m.covered() {
			return nil // somewhere else by now
		}
		if len(list) == 0 {
			return m.say(tr("Nobody has seen it yet"), false)
		}
		var items []menuItem
		var mn *menu
		for i, r := range list {
			items = append(items, menuItem{label: r.Name, note: seenWhen(r.When, time.Now()), who: &chat.Chat{ID: r.ID, Name: r.Name, PhotoID: r.PhotoID},
				run: func() tea.Cmd { m.menu = mn; return m.peek(i) }})
		}
		title := tr("seen")
		if c.Kind == chat.Group {
			title = trf("seen by %d", len(list))
		}
		m.showMenu(title, note, items...)
		mn = m.menu
		return nil
	})
}

func seenWhen(t, now time.Time) string { return trf("%s at %s", dayName(t, now), t.Format("15:04")) }
