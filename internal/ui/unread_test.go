package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/demo"
)

// fill adds incoming messages to a chat of the demo, after what we have read.
func fill(t *testing.T, m *Model, id int64, n int) (first int) {
	t.Helper()
	c := m.chat(id)
	for i := range n {
		msg := m.backend.(*demo.Backend).Receive(chat.Message{ChatID: id, Sender: "Meron", SenderID: id, Text: fmt.Sprintf("fresh %d.", i+1)})
		if i == 0 {
			first = msg.ID
		}
		c.LastID = msg.ID
	}
	c.Unread += n
	return first
}

// openAtNew opens a chat the way a person does, with the query it asks for.
func openAtNew(m *Model, id int64) { run(m, m.openChat(id)) }

func TestOpensAtTheFirstUnread(t *testing.T) {
	for _, n := range []int{20, 80} { // among the newest, and further up
		m := setup(t)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 16})
		fill(t, m, meron, n)
		c := m.chat(meron)
		read, unread := c.ReadInbox, c.Unread
		openAtNew(m, meron)
		s := screen(m)
		if !strings.Contains(s, "new messages") || !strings.Contains(s, "fresh 1.") || strings.Contains(s, fmt.Sprintf("fresh %d.", n)) {
			t.Fatalf("%d: not at the first new one\n%s", n, s)
		}
		checkSize(t, m)
		if m.conv.follow || c.Unread != unread || m.conv.gap != (n == 80) {
			t.Fatalf("%d: follow %t, %d unread, gap %t", n, m.conv.follow, c.Unread, m.conv.gap)
		}

		// Leaving halfway keeps the place.
		openAtNew(m, nerds)
		if c = m.chat(meron); c.Unread == 0 || c.Unread >= unread || c.ReadInbox <= read {
			t.Fatalf("%d: %d of %d left, read up to %d", n, c.Unread, unread, c.ReadInbox)
		}
		openAtNew(m, meron)
		if s := screen(m); strings.Contains(s, "fresh 1.") || !strings.Contains(s, "new messages") {
			t.Errorf("%d: starts over\n%s", n, s)
		}

		// At the end, all is read.
		m.setFocus(onMessages)
		run(m, press(m, 'G'))
		m.Update(nil)
		if c = m.chat(meron); c.Unread != 0 || !strings.Contains(screen(m), fmt.Sprintf("fresh %d.", n)) {
			t.Errorf("%d: %d left at the end\n%s", n, c.Unread, screen(m))
		}
	}
}

func TestUnreadWhichFitsIsRead(t *testing.T) {
	m := setup(t)
	fill(t, m, meron, 2)
	openAtNew(m, meron)
	m.Update(nil)
	if c := m.chat(meron); !m.conv.follow || c.Unread != 0 || !strings.Contains(screen(m), "new messages") {
		t.Errorf("follow %t, %d unread\n%s", m.conv.follow, c.Unread, screen(m))
	}
}

func TestKeysStartOnTheScreen(t *testing.T) {
	m := setup(t)
	fill(t, m, meron, 80)
	openAtNew(m, meron)
	m.setFocus(onMessages)
	at := m.conv.offset
	press(m, 'j')
	if m.selected() == nil || m.conv.offset != at {
		t.Errorf("j went from line %d to %d", at, m.conv.offset)
	}
}

func TestMarkReadAndUnread(t *testing.T) {
	m := setup(t)
	m.setFocus(onSidebar)
	m.cursor = meron
	run(m, press(m, 'R'))
	if c := m.chat(meron); c.New() || !strings.Contains(m.notice, "Marked Meron as read") {
		t.Fatal(c.Unread, m.notice)
	}
	run(m, press(m, 'R'))
	if c := m.chat(meron); !c.Marked || !strings.Contains(screen(m), "●") {
		t.Fatal("not marked", m.notice)
	}
	run(m, m.reload())
	if !m.chat(meron).Marked {
		t.Fatal("the server doesn't know")
	}
	openAtNew(m, meron) // looking at it takes the mark away
	m.Update(nil)
	if m.chat(meron).Marked {
		t.Error("still marked")
	}

	// The open one stays marked until it's opened again.
	m.setFocus(onMessages)
	run(m, press(m, 'R'))
	m.Update(nil)
	if !m.chat(meron).Marked {
		t.Error("unmarked at once")
	}
	m.openChat(meron)
	m.Update(nil)
	if m.chat(meron).Marked {
		t.Error("opened again, but still marked")
	}

	m.setFocus(onSidebar)
	for _, c := range m.chats {
		if c.Secret != nil {
			m.cursor = c.ID
		}
	}
	for _, key := range []rune{'R', 'T'} {
		run(m, press(m, key))
		if !strings.Contains(m.notice, "secret") {
			t.Error(string(key), m.notice)
		}
	}
}

func TestPinChats(t *testing.T) {
	m := setup(t)
	m.setFocus(onSidebar)
	m.cursor = 11
	run(m, press(m, 'T'))
	if c := m.chat(11); !c.Pinned || m.listed()[0].ID != 1 && m.listed()[0].ID != 11 || m.listed()[1].ID != 1 && m.listed()[1].ID != 11 {
		t.Fatal("not on top", m.notice)
	}
	run(m, press(m, 'T'))
	if m.chat(11).Pinned || !strings.Contains(m.notice, "Unpinned") {
		t.Error("still pinned", m.notice)
	}
}

func TestPinnedMessages(t *testing.T) {
	m := setup(t)
	openAtNew(m, nerds)
	if s := screen(m); !strings.Contains(s, "⌃ Hana: the meetup is on Friday") || !strings.Contains(s, "2 pinned") {
		t.Fatal(s)
	}
	checkSize(t, m)
	for _, p := range m.placements() {
		if p.clip.Min.Y < 2 && p.x > m.sidebarWidth() {
			t.Error("a picture may cover the bar", p.key)
		}
	}
	clickOn(t, m, "the meetup is on Friday", tea.MouseLeft)
	if m.menu == nil || len(m.menu.items) != 2 || !strings.Contains(screen(m), "house rules") {
		t.Fatal("no list", screen(m))
	}
	press(m, tea.KeyDown)
	run(m, press(m, tea.KeyEnter))
	if sel := m.selected(); sel == nil || !strings.Contains(sel.Text, "house rules") || !strings.Contains(screen(m), "house rules") {
		t.Fatal("not there", screen(m))
	}
	// The message at the very top isn't under the bar.
	m.conv.choose(m.conv.msgs[0].ID)
	if s := m.conv.spans[m.conv.msgs[0].ID]; s.from-m.conv.offset < 1 {
		t.Error("covered", s, m.conv.offset)
	}

	// One of them goes away, on another device or here.
	run(m, m.pin(m.conv.pins[0]))
	if len(m.conv.pins) != 1 || strings.Contains(screen(m), "2 pinned") {
		t.Fatal(len(m.conv.pins))
	}
	m.backend.Pin(t.Context(), nerds, m.conv.pins[0].ID, false)
	run(m, m.event(chat.PinsChanged{ChatID: nerds, IDs: []int{m.conv.pins[0].ID}}))
	if len(m.conv.pins) != 0 {
		t.Error("the bar stays")
	}
	m.setFocus(onMessages)
	run(m, press(m, 'T'))
	if !strings.Contains(m.notice, "Nothing is pinned") {
		t.Error(m.notice)
	}
}
