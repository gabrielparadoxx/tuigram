package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

func TestShortCount(t *testing.T) {
	for n, want := range map[int]string{1: "1", 999: "999", 1000: "1K", 1204: "1.2K", 999_999: "999.9K", 2_500_000: "2.5M"} {
		if got := shortCount(n); got != want {
			t.Errorf("%d: %s", n, got)
		}
	}
}

func TestReactWithKeysAndMouse(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	hero := func() *chat.Message {
		i := slices.IndexFunc(m.conv.msgs, func(x chat.Message) bool { return x.Text == "I can" })
		return &m.conv.msgs[i]
	}
	mine := func() (out string) {
		for _, r := range hero().Reactions {
			if r.Mine {
				out += r.Emoji
			}
		}
		return out
	}
	m.setFocus(onMessages)
	if !strings.Contains(screen(m), "🔥 1.2K") {
		t.Fatal(screen(m))
	}
	clickOn(t, m, "🔥 1.2K", tea.MouseLeft)
	if mine() != "🔥" || !strings.Contains(screen(m), "👍 2") {
		t.Error("one replaces the other", hero().Reactions)
	}
	clickOn(t, m, "🔥 1.2K", tea.MouseLeft)
	if mine() != "" {
		t.Error("not taken back", hero().Reactions)
	}
	clickOn(t, m, chat.SpecialReaction+" 2", tea.MouseLeft)
	if mine() != "" || m.notice == "" {
		t.Error("special ones can't be added")
	}
	m.conv.choose(hero().ID)
	run(m, press(m, '+'))
	if m.menu == nil {
		t.Fatal("no menu")
	}
	for _, r := range "party" {
		press(m, r)
	}
	run(m, press(m, tea.KeyEnter))
	if mine() != "🎉" || m.menu != nil {
		t.Error(hero().Reactions)
	}
	// Used ones are first the next time, after taking ours back.
	run(m, press(m, '+'))
	if l := labels(m.menu.items); !strings.HasPrefix(m.menu.items[0].label, "take back 🎉") || m.menu.items[1].label != "🎉 party popper" {
		t.Error(l)
	}
	run(m, press(m, tea.KeyEnter))
	if mine() != "" {
		t.Error(hero().Reactions)
	}
	// News from others, which may not say what is ours.
	m.conv.msgs[slices.IndexFunc(m.conv.msgs, func(x chat.Message) bool { return x.Text == "I can" })].Reactions = []chat.Reaction{{Emoji: "👍", Count: 1, Mine: true}}
	m.Update(eventMsg{chat.ReactionsChanged{ChatID: nerds, ID: hero().ID, Reactions: []chat.Reaction{{Emoji: "👍", Count: 5}}, Partial: true}})
	if mine() != "👍" || hero().Reactions[0].Count != 5 {
		t.Error(hero().Reactions)
	}
	m.Update(eventMsg{chat.ReactionsChanged{ChatID: nerds, ID: hero().ID}})
	if len(hero().Reactions) != 0 {
		t.Error(hero().Reactions)
	}
	open(m, chat.ChannelID(40))
	m.setFocus(onMessages)
	m.conv.choose(m.conv.msgs[0].ID)
	run(m, press(m, '+'))
	if m.menu != nil || !strings.Contains(m.notice, "off") {
		t.Error("reactions are off there", m.notice)
	}
}

func TestReactionsOnAnAlbum(t *testing.T) {
	m := setup(t)
	open(m, chat.GroupID(9))
	m.setFocus(onMessages)
	i := slices.IndexFunc(m.conv.msgs, func(x chat.Message) bool { return x.Text != "" && x.Album != 0 })
	m.conv.choose(m.conv.msgs[i].ID) // the one with the caption, in the middle
	run(m, press(m, '+'))
	run(m, press(m, tea.KeyEnter))
	if len(m.conv.msgs[i-1].Reactions) != 1 || len(m.conv.msgs[i].Reactions) != 0 {
		t.Error("the first photo has those of the album")
	}
	clickOn(t, m, "👍 1", tea.MouseLeft)
	if len(m.conv.msgs[i-1].Reactions) != 0 {
		t.Error("a click should take it back")
	}
}

func TestReactionsFit(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	var many []chat.Reaction
	for i, e := range []string{"👍", "👎", "❤", "🔥", "🥰", "👏", "😁", "🤔", "🤯", "😱", "❤‍🔥", "👨‍💻", "🕊", "✍"} {
		many = append(many, chat.Reaction{Emoji: e, Count: 7 * (i + 1) * (i + 1) * (i + 1), Mine: i == 2})
	}
	for i := len(m.conv.msgs) - 4; i < len(m.conv.msgs); i++ {
		m.conv.msgs[i].Reactions = many
	}
	for _, size := range [][2]int{{120, 40}, {100, 30}, {64, 20}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.setFocus(onMessages)
		m.resize()
		m.conv.layout()
		checkSize(t, m)
		for _, s := range m.conv.spots {
			if s.kind == onReaction && (s.line >= len(m.conv.lines) || s.col+s.w > m.conv.width) {
				t.Errorf("%v: %+v is outside", size, s)
			}
		}
	}
}
