package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// follow runs a command and what the answers to it start, a few steps deep.
func follow(m *Model, cmd tea.Cmd, depth int) {
	if cmd == nil || depth == 0 {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			follow(m, c, depth)
		}
	case nil:
	default:
		_, next := m.Update(msg)
		if _, ok := msg.(searchTickMsg); ok || isFound(msg) {
			follow(m, next, depth-1)
		}
	}
}

func isFound(msg tea.Msg) bool {
	switch msg.(type) {
	case foundMsg, doneMsg:
		return true
	}
	return false
}

func typeIn(m *Model, s string) {
	for _, r := range s {
		follow(m, press(m, r), 3)
	}
}

func TestSearchGIFs(t *testing.T) {
	m := setup(t)
	open(m, meron)
	follow(m, m.openPicker(gifTab), 2)
	saved := len(m.pick.files)
	if saved == 0 || !strings.Contains(screen(m), "type to search all GIFs") {
		t.Fatalf("saved GIFs: %d\n%s", saved, screen(m))
	}

	typeIn(m, "cat")
	p := m.pick
	if p.query != "cat" || len(p.files) != 20 || p.next == "" || !strings.HasPrefix(p.files[0].Key, "found-cat") {
		t.Fatalf("found %d, next %q, query %q", len(p.files), p.next, p.query)
	}
	if !strings.Contains(screen(m), "ctrl+a: save") {
		t.Error("no hint how to save")
	}

	// Going to the end loads more.
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: tea.KeyPgDown}), 2)
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: tea.KeyPgDown}), 2)
	if len(m.pick.files) <= 20 {
		t.Errorf("no more were loaded: %d", len(m.pick.files))
	}

	// Saving one, then esc shows the saved ones with it.
	m.pick.cursor = 3
	want := m.pick.files[3].Key
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}), 1)
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: tea.KeyEscape}), 2)
	if m.pick == nil || m.pick.query != "" || len(m.pick.files) != saved+1 || m.pick.files[0].Key != want {
		t.Fatalf("saved: %+v", m.pick)
	}
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: tea.KeyEscape}), 1)
	if m.pick != nil {
		t.Error("esc again should close")
	}
}

func TestSearchGIFsAndSend(t *testing.T) {
	m := setup(t)
	open(m, meron)
	before := len(m.conv.msgs)
	follow(m, m.openPicker(gifTab), 2)
	typeIn(m, "dog")
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: tea.KeyEnter}), 2)
	if m.pick != nil || len(m.conv.msgs) != before+1 || m.conv.msgs[len(m.conv.msgs)-1].File == nil {
		t.Errorf("not sent: %d messages", len(m.conv.msgs)-before)
	}
}

func TestAddStickerPack(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 40})
	follow(m, m.openPicker(stickerTab), 3)
	if !strings.Contains(screen(m), "type to search all stickers") {
		t.Error("no hint that stickers can be searched")
	}
	sets, _ := m.backend.StickerSets(t.Context())
	// Search for one from a pack which isn't ours.
	typeIn(m, "cats")
	i := -1
	for j, f := range m.pick.files {
		set, _ := m.backend.SetOf(t.Context(), f)
		if !set.Installed {
			i = j
			break
		}
	}
	if i < 0 {
		t.Fatal("no sticker from a pack which isn't ours")
	}
	m.pick.cursor = i
	follow(m, m.keyPicker(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}), 3)
	after, _ := m.backend.StickerSets(t.Context())
	if len(after) <= len(sets) {
		t.Errorf("no pack added: %d → %d", len(sets), len(after))
	}
}
