package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// draftServer records the drafts it gets.
type draftServer struct {
	chat.Backend
	got  []string
	fail bool
}

func (d *draftServer) SaveDraft(ctx context.Context, id int64, text string, ents []chat.Entity) error {
	if d.fail {
		return errors.New("no connection")
	}
	d.got = append(d.got, text)
	return d.Backend.SaveDraft(ctx, id, text, ents)
}

func withDrafts(t *testing.T) (*Model, *draftServer) {
	m := setup(t)
	d := &draftServer{Backend: m.backend}
	m.backend = d
	return m, d
}

// paused is what happens when nothing was typed for a while.
func paused(m *Model) {
	run(m, m.draftTick(draftTickMsg{m.conv.chat.ID, m.composer.Value()}))
}

func keysFor(m *Model, s string) {
	for _, r := range s {
		press(m, r)
	}
}

func TestDraftsAreSaved(t *testing.T) {
	m, d := withDrafts(t)
	open(m, meron)
	keysFor(m, "hel")
	early := draftTickMsg{meron, "hel"}
	keysFor(m, "lo")
	run(m, m.draftTick(early))
	if len(d.got) != 0 {
		t.Fatal("saved while typing", d.got)
	}
	paused(m)
	paused(m)
	if len(d.got) != 1 || d.got[0] != "hello" {
		t.Fatal(d.got)
	}
	// The list has it too, but what's in the text field is newer.
	keysFor(m, " ")
	m.Update(m.reload()())
	if m.composer.Value() != "hello " {
		t.Errorf("%q", m.composer.Value())
	}
	run(m, press(m, tea.KeyEnter))
	if len(d.got) != 2 || d.got[1] != "" {
		t.Error("the draft stays after sending", d.got)
	}
	// Leaving a chat doesn't wait.
	keysFor(m, "later")
	run(m, m.openChat(nerds))
	if len(d.got) != 3 || d.got[2] != "later" {
		t.Error(d.got)
	}
	// Quitting tries again what failed.
	d.fail = true
	m.setFocus(onComposer)
	keysFor(m, "lost?")
	paused(m)
	d.fail = false
	if _, ok := m.quit()().(tea.QuitMsg); !ok || d.got[len(d.got)-1] != "lost?" {
		t.Error(ok, d.got)
	}
}

func TestDraftsFromElsewhere(t *testing.T) {
	m, d := withDrafts(t)
	news := func(id int64, text string) { m.Update(eventMsg{chat.DraftChanged{ChatID: id, Text: text}}) }
	news(meron, "from my phone")
	if !strings.Contains(screen(m), "draft: from my") {
		t.Error("not in the list")
	}
	open(m, meron)
	if m.composer.Value() != "from my phone" {
		t.Errorf("%q", m.composer.Value())
	}
	news(meron, "from my phone too")
	if m.composer.Value() != "from my phone too" {
		t.Errorf("%q", m.composer.Value())
	}
	keysFor(m, "!")
	news(meron, "something else")
	if m.composer.Value() != "from my phone too!" {
		t.Errorf("our own text is gone: %q", m.composer.Value())
	}
	paused(m)
	if len(d.got) != 1 || d.got[0] != "from my phone too!" {
		t.Error(d.got)
	}
	// Sent from the phone, while we edit another message here.
	i := len(m.conv.msgs) - 1
	for !m.conv.msgs[i].Out {
		i--
	}
	m.startEdit(m.conv.msgs[i])
	editing := m.composer.Value()
	news(meron, "")
	if m.composer.Value() != editing {
		t.Error("changed what is being edited")
	}
	m.stopEdit()
	if m.composer.Value() != "" {
		t.Errorf("%q", m.composer.Value())
	}
}

func TestDraftsWhichStayHere(t *testing.T) {
	m, d := withDrafts(t)
	open(m, 12) // a bot, where /start is written for us
	m.composer.SetValue("/start")
	paused(m)
	c := m.chat(meron)
	run(m, m.show(c, &chat.Topic{ID: 5, Name: "topic"}, 0))
	m.composer.SetValue("in a topic")
	run(m, m.show(c, nil, 0))
	if m.composer.Value() != "" || len(d.got) != 0 {
		t.Errorf("%q %q", m.composer.Value(), d.got)
	}
	run(m, m.show(c, &chat.Topic{ID: 5, Name: "topic"}, 0))
	if m.composer.Value() != "in a topic" {
		t.Errorf("%q", m.composer.Value())
	}
	run(m, m.show(c, nil, 0))
	m.opts.Settings.LocalDrafts = true
	m.composer.SetValue("secret")
	paused(m)
	m.gotDraft(meron, "other")
	if _, ok := m.quit()().(tea.QuitMsg); !ok || len(d.got) != 0 || m.composer.Value() != "secret" {
		t.Error(ok, d.got, m.composer.Value())
	}
}

func TestTelegramFolders(t *testing.T) {
	m := setup(t)
	press(m, '7')
	l := m.listed()
	if len(l) != 3 || l[0].ID != 11 || l[1].ID != meron || !m.pinnedHere(l[0]) || !strings.Contains(screen(m), "● Friends") {
		t.Fatal(l, screen(m))
	}
	// News only has unread channels, but the open one stays.
	press(m, 'F')
	pickLabel(t, m, "News (1)")
	if l = m.listed(); len(l) != 1 || l[0].Name != "Go Weekly" {
		t.Fatal(l)
	}
	open(m, l[0].ID)
	l[0].Unread = 0
	if len(m.listed()) != 1 {
		t.Error("gone while reading it")
	}
	// It stays the same folder when others come and go, or all if it's gone.
	m.setFolders([]chat.Folder{{ID: 9, Name: "new"}, {ID: 3, Name: "News!", Channels: true}})
	if m.folders[m.folder].name != "News!" {
		t.Error(m.folders[m.folder].name)
	}
	m.setFolders(nil)
	if m.folder != 0 {
		t.Error(m.folder)
	}
	press(m, '9')
	if m.folder != 0 {
		t.Error("chose one which isn't there")
	}
	var many []chat.Folder
	for i := range 30 {
		many = append(many, chat.Folder{ID: i + 2, Name: strings.Repeat("ሰላም 🌄", 9), Groups: true})
	}
	m.setFolders(many)
	for _, size := range [][2]int{{100, 30}, {64, 20}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, f := range []int{0, 7, 35} {
			m.chooseFolder(f)
			m.setFocus(onSidebar)
			m.resize()
			checkSize(t, m)
			if m.listRows() < 1 {
				t.Error("no room for chats")
			}
		}
	}
}

func TestMovedKeys(t *testing.T) {
	for _, bad := range []map[string]string{{"enter": "x"}, {"j": "esc"}, {"ctrl+c": "x"}, {"x": "ctrl+c"}, {"j": "ctrl+m"}, {"j": ""}, {"": "j"},
		{"j": "x", "k": "x"}, {"f1": "x"}, {"j": "f13"}, {"j": "space"}, {"j": " "}, {"ctrl+k": "ctrl+p", "Ctrl+K": "ctrl+g"}} {
		if _, err := ParseKeys(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	keys, err := ParseKeys(map[string]string{"j": "n", "n": "j", "ctrl+k": "ctrl+g", "?": "f1", ",": "ctrl+x", "alt+p": "alt+o"})
	if err != nil {
		t.Fatal(err)
	}
	m := setup(t)
	m.opts.Keys = keys
	m.setFocus(onSidebar)
	first := m.cursor
	press(m, 'n')
	if m.cursor == first || m.menu != nil {
		t.Error("n should move down")
	}
	press(m, 'j')
	if m.menu == nil {
		t.Error("j should be for a new chat")
	}
	m.uncover()
	press(m, '?')
	if m.help {
		t.Error("? is still there")
	}
	press(m, tea.KeyF1)
	if !m.help || !strings.Contains(screen(m), "ctrl+g") {
		t.Error("no help with the new keys", screen(m))
	}
	m.help = false
	if s := screen(m); !strings.Contains(s, "f1 keys") {
		t.Error("the hints show the old key")
	}
	clickOn(t, m, "f1 keys", tea.MouseLeft)
	if !m.help {
		t.Error("a click on the hint does nothing")
	}
	m.help = false
	// Letters are text in a text field, but keys with ctrl work there.
	open(m, meron)
	keysFor(m, "jn?,")
	ctrl := func(r rune) { m.Update(tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}) }
	ctrl('x')
	ctrl('k')
	if m.composer.Value() != "jn?," || m.focus != onComposer {
		t.Errorf("%q %v", m.composer.Value(), m.focus)
	}
	ctrl('g')
	if m.focus != onSearch {
		t.Error("ctrl+g should jump to a chat")
	}
	keysFor(m, "nj")
	if m.search.Value() != "nj" {
		t.Errorf("%q", m.search.Value())
	}
	m.setFocus(onMessages)
	ctrl('x')
	if m.menu == nil || m.menu.title != "settings" {
		t.Error("ctrl+x should open the settings")
	}
}
