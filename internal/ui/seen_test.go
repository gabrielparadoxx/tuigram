package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

func TestJumpToMentions(t *testing.T) {
	m := setup(t)
	c := m.chat(nerds)
	if !strings.Contains(screen(m), "@ 3") {
		t.Error("no @ in the list", screen(m))
	}
	open(m, nerds)
	if c.Mentions != 2 {
		t.Fatal("they are further up, not seen yet")
	}
	m.setFocus(onMessages)
	at := func(want string, left int) {
		t.Helper()
		if sel := m.selected(); sel == nil || !strings.Contains(sel.Text, want) || c.Mentions != left || !strings.Contains(screen(m), want) {
			t.Fatalf("%+v, %d left\n%s", sel, c.Mentions, screen(m))
		}
	}
	run(m, press(m, '@'))
	at("book the room", 1)
	clickOn(t, m, "@1", tea.MouseLeft)
	at("6 pm", 0)
	if msg, ok, _ := m.backend.NextMention(t.Context(), nerds, 0); ok { // what run leaves out
		run(m, m.tellMentions(nerds, []int{msg.ID, m.selected().ID}))
	}
	run(m, press(m, '@'))
	if !strings.Contains(m.notice, "No new mentions") || strings.Contains(screen(m), "@0") {
		t.Error(m.notice)
	}
}

func TestMentionsArriveAndGo(t *testing.T) {
	m := setup(t)
	c := m.chat(nerds)
	c.Mentions = 0
	open(m, meron)
	mention := chat.Message{ID: 100000, ChatID: nerds, Sender: "Hana", SenderID: 20, Text: "@you", Mention: true}
	m.Update(eventMsg{chat.NewMessage{Message: mention}})
	m.Update(eventMsg{chat.NewMessage{Message: mention}})
	if c.Mentions != 1 {
		t.Error("counted", c.Mentions)
	}
	if cmd := m.gotMentionsRead(chat.MentionsRead{IDs: []int{100000}}); cmd != nil {
		t.Error("a channel doesn't share IDs with the others")
	}
	if cmd := m.gotMentionsRead(chat.MentionsRead{ChatID: nerds, IDs: []int{100000}}); cmd == nil {
		t.Error("should ask for the new number")
	}

	// In the open chat, one in the window is seen, but not in the background.
	m.reloading = false
	open(m, nerds)
	c.Mentions = 0
	m.termFocused = false
	mention.ID++
	m.Update(eventMsg{chat.NewMessage{Message: mention}})
	if c.Mentions != 1 {
		t.Error("nobody saw it", c.Mentions)
	}
	m.Update(tea.FocusMsg{})
	if c.Mentions != 0 {
		t.Error("seen now", c.Mentions)
	}

	// One in a voice message waits until it's played.
	voice := mention
	voice.ID++
	voice.Media, voice.File = "voice 0:03", &chat.File{Kind: chat.Voice, Key: "v1", Duration: 3}
	m.Update(eventMsg{chat.NewMessage{Message: voice}})
	if c.Mentions != 1 {
		t.Error("not heard yet", c.Mentions)
	}
	if m.played(voice) == nil || c.Mentions != 0 || m.played(voice) != nil {
		t.Error("heard once", c.Mentions)
	}

	// Another device showed one, or it was deleted.
	m.termFocused = false
	for _, e := range []chat.Event{chat.MentionsRead{ChatID: nerds, IDs: []int{200000}}, chat.Deleted{ChatID: nerds, IDs: []int{200001}}} {
		mention.ID = max(200000, mention.ID+1)
		m.Update(eventMsg{chat.NewMessage{Message: mention}})
		was := c.Mentions
		m.Update(eventMsg{e})
		if was != 1 || c.Mentions != 0 {
			t.Errorf("%T: %d, then %d", e, was, c.Mentions)
		}
	}
}

func TestWhoHasSeenIt(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.setFocus(onMessages)
	i := slices.IndexFunc(m.conv.msgs, func(x chat.Message) bool { return x.Text == "I can" })
	m.conv.choose(m.conv.msgs[i].ID)
	run(m, press(m, 'S'))
	if m.menu == nil || m.menu.title != "seen by 3" || !strings.Contains(screen(m), " at ") || !strings.Contains(screen(m), "Dawit") {
		t.Fatal(screen(m))
	}
	checkSize(t, m)
	run(m, press(m, tea.KeyEnter))
	if m.profile == nil || m.profile.data.ID != 22 {
		t.Fatal("enter shows the person")
	}
	press(m, tea.KeyEscape)
	if m.menu == nil || m.menu.title != "seen by 3" {
		t.Error("esc leads back to the list")
	}
	press(m, tea.KeyEscape)

	clickOn(t, m, "✓✓", tea.MouseLeft)
	if m.menu == nil || m.menu.title != "seen by 3" {
		t.Error("a click on the ticks shows it too")
	}
	m.menu = nil

	m.conv.choose(m.conv.msgs[i+1].ID)
	run(m, press(m, 'S'))
	if m.menu != nil || !strings.Contains(m.notice, "your own") {
		t.Error("not ours", m.notice)
	}

	open(m, meron)
	m.setFocus(onMessages)
	clickOn(t, m, "✓✓", tea.MouseLeft)
	if m.menu == nil || m.menu.title != "seen" || len(m.menu.items) != 1 {
		t.Error("one person")
	}
	m.menu = nil
	m.chat(meron).ReadOutbox = 0
	m.conv.layout()
	for _, s := range m.conv.spots {
		if s.kind == onTicks && !strings.HasPrefix(strings.TrimSpace(cutLeft(m.conv.lines[s.line], s.col)), "✓") {
			t.Errorf("%+v isn't on the tick", s)
		}
	}

	open(m, 1)
	m.conv.choose(m.conv.msgs[0].ID)
	run(m, m.showReaders(m.selected()))
	if m.menu != nil {
		t.Error("Saved Messages have no readers")
	}
}

func cutLeft(s string, n int) string { return ansi.Strip(ansi.TruncateLeft(s, n, "")) }
