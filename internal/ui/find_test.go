package ui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

type directory struct{ chat.Backend }

func (directory) FindChats(context.Context, string) ([]chat.Chat, error) {
	return []chat.Chat{{ID: 1, Name: "Maroon 5", Username: "maroon5", Kind: chat.Channel}, {ID: 2, Name: "Maroon", Kind: chat.Group},
		{ID: 3, Name: "Sam", Username: "Maroon"}}, nil
}

func TestFoundChatsShowTheirUsername(t *testing.T) {
	m := setup(t)
	m.backend = directory{m.backend}
	run(m, m.findChats("@maroon"))
	if m.menu == nil {
		t.Fatal("nothing found")
	}
	if got := labels(m.menu.items); !strings.Contains(got, "Maroon 5  @maroon5  · channel") || !strings.Contains(got, "Maroon  · group") {
		t.Error(got)
	}
	if m.menu.items[0].label != "Sam  @Maroon  · person" {
		t.Error("the exact username should be first:", m.menu.items[0].label)
	}
	if m.menu.find("@maroon5"); len(m.menu.items) != 1 {
		t.Error("typing should find usernames too")
	}
	checkSize(t, m)
}

func TestPhotosOfFoundChats(t *testing.T) {
	m := setup(t)
	m.sharp = true
	run(m, m.findChats("selam"))
	if m.menu == nil || len(m.menu.items) != 1 {
		t.Fatal("not found")
	}
	id := m.menu.items[0].who.ID
	for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}, {100, 30}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		loadPictures(t, m)
		checkSize(t, m)
		// The photo has to be in the row of the name.
		row := -1
		for y, l := range strings.Split(ansi.Strip(screen(m)), "\n") {
			if strings.Contains(l, "Selam") {
				row = y
			}
		}
		found := false
		for _, p := range m.placements() {
			found = found || p.key == avatarKey(id, 1) && p.y == row
		}
		if !found {
			t.Errorf("%v: no photo in row %d", size, row)
		}
	}
	menu := m.menu
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	run(m, cmd)
	if m.profile == nil || m.profile.id != id || m.profile.data.PhotoID == 0 || m.profile.err != nil {
		t.Fatalf("%+v", m.profile)
	}
	checkSize(t, m)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.profile != nil || m.menu != menu {
		t.Error("esc should lead back to the results")
	}
	clickOn(t, m, "Selam", tea.MouseRight)
	if m.profile == nil {
		t.Error("right click should show the profile")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	if m.conv.chat == nil || m.conv.chat.ID != id {
		t.Error("enter should open the chat")
	}
}

func TestLookingFurtherThanOwnChats(t *testing.T) {
	m := setup(t)
	m.backend = directory{m.backend}
	m.setFocus(onSearch)
	m.search.SetValue("meron")
	if len(m.listed()) == 0 || !strings.Contains(screen(m), "tab: look on Telegram") {
		t.Fatal("no offer next to the chats we have")
	}
	checkSize(t, m)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	run(m, cmd)
	if m.menu == nil || len(m.menu.items) != 3 {
		t.Fatal("tab doesn't search")
	}
	m.menu = nil
	clickOn(t, m, "look on Telegram", tea.MouseLeft)
	if m.menu == nil {
		t.Error("click doesn't search")
	}
}

func TestChannelsWeAreNotInStayOutOfTheList(t *testing.T) {
	m := setup(t)
	run(m, m.findChats("addis tech"))
	id := m.menu.items[0].who.ID
	run(m, m.choose(0))
	delete(m.aside, id) // as if Telegram listed it
	run(m, m.reload())
	for _, c := range m.listed() {
		if c.ID == id {
			t.Error("a channel we didn't join is in the list")
		}
	}
	if m.conv.chat == nil || m.conv.chat.ID != id {
		t.Error("it should still be open")
	}
}

func TestLookingDoesntAddToTheList(t *testing.T) {
	m := setup(t)
	inList := func(id int64) bool {
		return slices.ContainsFunc(m.listed(), func(c *chat.Chat) bool { return c.ID == id })
	}
	run(m, m.findChats("selam"))
	selam := m.menu.items[0].who.ID
	run(m, m.choose(0))
	if m.conv.chat == nil || m.conv.chat.ID != selam || inList(selam) {
		t.Fatal("only looking, so not in the list")
	}
	write(m, "hello")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	if !inList(selam) {
		t.Error("we wrote, so it's in the list")
	}

	run(m, m.findChats("addis tech"))
	news := m.menu.items[0].who.ID
	run(m, m.choose(0))
	run(m, m.reload())
	if m.conv.chat == nil || m.conv.chat.ID != news || inList(news) {
		t.Fatal("a channel we only look at isn't in the list")
	}
	if !strings.Contains(screen(m), "click here to join") {
		t.Error("no way to join")
	}
	run(m, m.askJoin(chat.Invite{Chat: m.conv.chat, Name: m.conv.chat.Name, Kind: chat.Channel}))
	pickLabel(t, m, "join")
	if !inList(news) {
		t.Error("joined, so it's in the list")
	}
}
