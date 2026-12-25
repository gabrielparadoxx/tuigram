package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/demo"
)

const meron, nerds = int64(10), int64(-1_000_000_000_007)

func setup(t *testing.T) *Model { return setupTB(t) }

func setupTB(t testing.TB) *Model {
	t.Helper()
	b := demo.New()
	b.Reply = false
	m := New(t.Context(), b)
	t.Cleanup(m.cleanup)
	if !m.hideFolders {
		t.Error("the folders should start folded away")
	}
	m.hideFolders = false
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(m.reload()())
	return m
}

func open(m *Model, id int64) {
	m.openChat(id)
	m.conv.loading = false
	m.menu = nil // the topics
	m.Update(m.history(chat.HistoryQuery{})())
}

func press(m *Model, code rune) tea.Cmd {
	k := tea.KeyPressMsg{Code: code}
	if code >= ' ' && code < 0x7f {
		k.Text = string(code)
	}
	_, cmd := m.Update(k)
	return cmd
}

func screen(m *Model) string { return ansi.Strip(m.View().Content) }

func checkSize(t *testing.T, m *Model) {
	t.Helper()
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) != m.height {
		t.Errorf("%dx%d: got %d lines", m.width, m.height, len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != m.width {
			t.Errorf("%dx%d: line %d is %d wide: %q", m.width, m.height, i, w, ansi.Strip(l))
		}
	}
}

func TestFillsTheWindow(t *testing.T) {
	m := setup(t)
	for _, id := range []int64{0, meron, nerds, 11} {
		if id != 0 {
			open(m, id)
		}
		for _, size := range [][2]int{{100, 30}, {200, 60}, {64, 20}, {50, 16}, {30, 12}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, f := range []focus{onSidebar, onMessages, onComposer} {
				m.setFocus(f)
				m.resize()
				checkSize(t, m)
			}
		}
	}
}

func TestTinyWindowDoesNotPanic(t *testing.T) {
	m := setup(t)
	open(m, meron)
	for w := 1; w < 70; w += 3 {
		for h := 1; h < 14; h++ {
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			for f := onSidebar; f <= onComposer; f++ {
				m.setFocus(f)
				m.resize()
				m.View()
			}
			m.help = true
			m.View()
			m.help = false
		}
	}
}

func TestFailedSendGivesTheTextBack(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.composer.SetValue("important")
	press(m, tea.KeyEnter)
	if m.composer.Value() != "" || !strings.Contains(screen(m), "important …") {
		t.Fatal("message should show as pending")
	}
	open(m, nerds) // the answer arrives while looking at another chat
	m.composer.SetValue("other draft")
	m.Update(sentMsg{err: errors.New("no network")})
	if m.composer.Value() != "other draft" {
		t.Errorf("touched another chat's draft: %q", m.composer.Value())
	}
	open(m, meron)
	if m.composer.Value() != "important" {
		t.Errorf("draft = %q", m.composer.Value())
	}
	if strings.Contains(screen(m), "important …") {
		t.Error("failed message still shown as pending")
	}
}

func TestMessagesGoToTheChatTheyWereWrittenIn(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.composer.SetValue("one")
	m.send()
	m.composer.SetValue("two")
	if m.send() != nil {
		t.Error("the second message should wait for the first")
	}
	open(m, nerds)
	for range 2 {
		m.Update(m.sendNext()())
	}
	got, _ := m.backend.History(context.Background(), chat.HistoryQuery{Chat: meron, Limit: 2})
	if got[0].Text != "one" || got[1].Text != "two" || len(m.outbox) != 0 {
		t.Errorf("got %q, %q", got[0].Text, got[1].Text)
	}
}

func TestLateHistoryIsIgnored(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.conv.loading = false
	late := m.history(chat.HistoryQuery{})
	open(m, nerds)
	m.Update(late())
	for _, x := range m.conv.msgs {
		if x.ChatID != nerds {
			t.Fatal("messages of another chat are shown")
		}
	}
}

func TestOwnMessageSeenTwiceIsShownOnce(t *testing.T) {
	m := setup(t)
	open(m, meron)
	msg := chat.Message{ID: 9000, ChatID: meron, Text: "twice", Out: true, Date: time.Now()}
	m.event(chat.NewMessage{Message: msg})
	m.event(chat.NewMessage{Message: msg})
	if n := strings.Count(strings.Join(m.conv.lines, "\n"), "twice"); n != 1 {
		t.Errorf("shown %d times", n)
	}
}

func TestDeleteOnlyAffectsTheRightChats(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	id, n := m.conv.msgs[0].ID, len(m.conv.msgs)
	// Without a chat this is about private chats, whose IDs can collide.
	m.event(chat.Deleted{IDs: []int{id}})
	if len(m.conv.msgs) != n {
		t.Error("deleted a channel message by a private chat's ID")
	}
	m.event(chat.Deleted{ChatID: nerds, IDs: []int{id}})
	if len(m.conv.msgs) != n-1 {
		t.Error("message not deleted")
	}
}

func TestUnreadCounting(t *testing.T) {
	m := setup(t)
	open(m, meron)
	if m.chat(meron).Unread != 0 {
		t.Error("opening a chat should mark it as read")
	}
	in := func(id int) {
		m.Update(eventMsg{chat.NewMessage{Message: chat.Message{ID: id, ChatID: meron, Text: "hi", Date: time.Now()}}})
	}
	m.Update(tea.BlurMsg{})
	in(9001)
	if m.chat(meron).Unread != 1 {
		t.Error("marked as read while the terminal was in the background")
	}
	m.Update(tea.FocusMsg{})
	if m.chat(meron).Unread != 0 {
		t.Error("not marked as read after coming back")
	}
}

func TestArchivedChatsDoNotReloadForever(t *testing.T) {
	m := setup(t)
	e := chat.NewMessage{Message: chat.Message{ID: 1, ChatID: 555, Text: "x", Date: time.Now()}}
	cmd := m.event(e)
	if cmd == nil {
		t.Fatal("an unknown chat should reload the list")
	}
	m.Update(cmd())
	if m.event(e) != nil {
		t.Error("reloaded again for a chat which isn't listed")
	}
}

func TestLoadingOlderKeepsThePlace(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.setFocus(onMessages)
	m.conv.scroll(-10000)
	first := m.conv.msgs[0].ID
	m.conv.choose(first)
	m.conv.loading = false
	before := m.conv.spans[first].from - m.conv.offset
	m.Update(m.older()())
	if m.conv.msgs[0].ID >= first {
		t.Fatal("nothing older was loaded")
	}
	if after := m.conv.spans[first].from - m.conv.offset; after < before-3 || after > before+3 {
		t.Errorf("view jumped from row %d to %d", before, after)
	}
}

func TestRefreshAfterLongGapDropsOldMessages(t *testing.T) {
	c := conversation{chat: &chat.Chat{}}
	for i := 1; i <= 5; i++ {
		c.put(chat.Message{ID: i})
	}
	c.put(chat.Message{ID: firstPendingID, Pending: true})
	c.refresh([]chat.Message{{ID: 4}, {ID: 6}})
	if len(c.msgs) != 6 { // 1 2 3 4 6 pending
		t.Errorf("overlap: %d messages", len(c.msgs))
	}
	c.refresh([]chat.Message{{ID: 100}, {ID: 101}})
	if len(c.msgs) != 3 || c.msgs[0].ID != 100 {
		t.Errorf("gap: %+v", c.msgs)
	}
}

func TestSearchOpensAMatch(t *testing.T) {
	m := setup(t)
	press(m, '/')
	for _, r := range "nerd" {
		press(m, r)
	}
	press(m, tea.KeyEnter)
	if m.conv.chat == nil || m.conv.chat.ID != nerds {
		t.Error("wrong chat opened")
	}
}

func TestSidebarKeyWorksWhileWriting(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	write(m, "hi")
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if !m.hideSidebar || m.composer.Value() != "hi" || m.focus != onComposer {
		t.Error("ctrl+b should hide the sidebar and leave the text alone")
	}
	checkSize(t, m)
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if m.hideSidebar {
		t.Error("ctrl+b should show it again")
	}
}
