package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

func TestOwnMessagesAreOnTheRight(t *testing.T) {
	m := setup(t)
	for _, kind := range []chat.Kind{chat.User, chat.Group, chat.Channel} {
		for _, w := range []int{30, 60, 100} {
			c := conversation{chat: &chat.Chat{Kind: kind, ReadOutbox: 99}, width: w, height: 20, cell: m.cell}
			c.msgs = []chat.Message{
				{ID: 1, Sender: "Hana", Text: "hello"},
				{ID: 2, Sender: "You", Text: "hi", Out: true},
				{ID: 3, Sender: "You", Text: strings.Repeat("long words ", 30), Out: true, ReplyTo: 1, Edited: true},
				{ID: 4, Sender: "You", Text: "picture", Out: true, Media: "photo", File: &chat.File{Kind: chat.Photo, W: 400, H: 300, HasPreview: true}},
				{ID: 5, Sender: "You", Out: true, Media: "voice", File: &chat.File{Kind: chat.Voice, Duration: 3}},
				{ID: 6, Sender: "Hana", Text: "Hana joined", Service: true, Out: true},
			}
			for _, selected := range []int{0, 1, 2, 3, 4, 5} {
				c.selected = selected
				c.layout()
				for _, msg := range c.msgs {
					right := msg.Out && !msg.Service
					reached := false
					for _, l := range c.lines[c.spans[msg.ID].from:c.spans[msg.ID].to] {
						l = ansi.Strip(l)
						if ansi.StringWidth(l) > w {
							t.Fatalf("%d wide: too long: %q", w, l)
						}
						text := strings.TrimRight(strings.TrimRight(l, "▐"), " ")
						if right && ansi.StringWidth(text) == w-2 {
							reached = true
						}
						if !right && !strings.HasPrefix(strings.TrimLeft(l, "▌"), " ") || !right && strings.HasPrefix(l, "    ") {
							t.Errorf("%d wide: not on the left: %q", w, l)
						}
					}
					if right && !reached {
						t.Errorf("%d wide: message %d isn't on the right", w, msg.ID)
					}
				}
				if p := c.pics[0]; p.col+p.cols != w-2 {
					t.Errorf("%d wide: picture ends at %d", w, p.col+p.cols)
				}
			}
		}
	}
}

func TestNoSendButton(t *testing.T) {
	m := setup(t)
	open(m, meron)
	if strings.Contains(screen(m), icons.send) {
		t.Error("the send button is still there")
	}
	m.composer.SetValue("hey")
	press(m, tea.KeyEnter)
	if m.composer.Value() != "" {
		t.Error("enter doesn't send")
	}
}
