package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

var weekly = chat.ChannelID(8)

func TestComments(t *testing.T) {
	m := setup(t)
	open(m, weekly)
	if !strings.Contains(screen(m), icons.comment+" 2 comments") {
		t.Fatal("no comments under the post")
	}
	run(m, clickRun(t, m, icons.comment+" 2 comments"))
	c := &m.conv
	if c.post == nil || c.back == nil || c.chat == nil || c.chat.ID == weekly {
		t.Fatalf("not in the comments: %+v", c.chat)
	}
	run(m, m.history(chat.HistoryQuery{}))
	s := screen(m)
	for _, want := range []string{"comments · Go Weekly", "┃ **This week**", "the bubbletea part was great", "agreed", "Hana: the bubbletea", "write a comment"} {
		if !strings.Contains(s, strings.ReplaceAll(want, "**", "")) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "╭─  comments") {
		t.Error("the comments should have lines on the sides only")
	}
	if strings.Contains(s, "a secret") {
		t.Error("the quote shows the hidden text")
	}
	if strings.Contains(s, "an earlier message") {
		t.Error("comments on the post shouldn't quote it")
	}
	for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkSize(t, m)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	for _, ch := range m.listed() {
		if ch.ID == c.chat.ID {
			t.Error("the group of the comments is in the list")
		}
	}

	// A comment arrives, and one in another thread doesn't show.
	group, root := c.chat.ID, c.post.ID
	m.Update(eventMsg{chat.NewMessage{Message: chat.Message{ID: 9000, ChatID: group, Thread: root, ReplyTo: root, Sender: "Lia", Text: "late but hi"}}})
	m.Update(eventMsg{chat.NewMessage{Message: chat.Message{ID: 9001, ChatID: group, Thread: 3, Sender: "Lia", Text: "elsewhere"}}})
	if s := screen(m); !strings.Contains(s, "late but hi") || strings.Contains(s, "elsewhere") {
		t.Error(s)
	}

	// Writing goes into the thread.
	m.setFocus(onComposer)
	write(m, "nice post")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	run(m, m.history(chat.HistoryQuery{}))
	if !strings.Contains(screen(m), "nice post") {
		t.Error("the comment isn't there")
	}

	// esc goes back to the post.
	m.setFocus(onMessages)
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	run(m, cmd)
	if m.conv.chat == nil || m.conv.chat.ID != weekly || m.conv.post != nil {
		t.Fatal("not back in the channel")
	}
	if msg := m.selected(); msg == nil || !msg.CanComment {
		t.Error("the post isn't selected")
	}
	if _, cmd = m.Update(tea.KeyPressMsg{Code: 'c'}); cmd == nil {
		t.Error("c should open the comments")
	}
}

func TestForwardsAndQuotesFromOtherChannels(t *testing.T) {
	m := setup(t)
	open(m, weekly)
	s := screen(m)
	if !strings.Contains(s, "↪ forwarded from Addis Tech News") || !strings.Contains(s, "┃ Addis Tech News: Free GPUs") {
		t.Fatal(s)
	}
	run(m, clickRun(t, m, "Addis Tech News: Free GPUs"))
	if m.conv.chat == nil || m.conv.chat.ID != chat.ChannelID(30) {
		t.Fatal("the quote should open the other channel")
	}
	run(m, m.history(chat.HistoryQuery{}))
	if msg := m.selected(); msg == nil || !strings.Contains(msg.Text, "GPUs") {
		t.Errorf("not at the post: %+v", msg)
	}
	open(m, weekly)
	run(m, clickRun(t, m, "forwarded from Addis"))
	if msg := m.selected(); m.conv.chat.ID != chat.ChannelID(30) || msg == nil || !strings.Contains(msg.Text, "meetup") {
		t.Errorf("the forward should open the original: %+v", msg)
	}
}

// clickRun clicks on a text and returns what that does.
func clickRun(t *testing.T, m *Model, text string) tea.Cmd {
	t.Helper()
	for y, line := range strings.Split(screen(m), "\n") {
		if i := strings.Index(line, text); i >= 0 {
			x := len([]rune(line[:i])) + 1
			_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			return cmd
		}
	}
	t.Fatalf("no %q on the screen:\n%s", text, screen(m))
	return nil
}
