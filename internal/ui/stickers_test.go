package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// settle runs the searches, which wait for a pause in typing.
func (m *Model) settle(t *testing.T) {
	t.Helper()
	if m.pick != nil && m.pick.loading {
		run(m, m.searchNow(m.pick))
	}
	if m.hint != nil && m.hint.files == nil {
		run(m, m.findSuggestions(m.hint))
	}
	m.resize()
}

func TestToolbarHasNoEmojis(t *testing.T) {
	m := setup(t)
	open(m, meron)
	s := screen(m)
	for _, e := range []string{"📎", "😀", "🎤"} {
		if strings.Contains(s, e) {
			t.Errorf("%s is still there", e)
		}
	}
	for _, i := range []string{icons.attach, icons.smile, icons.mic} {
		if !strings.Contains(s, i+" ") || ansi.StringWidth(i) != 1 {
			t.Errorf("icon %q", i)
		}
	}
	saved := icons
	defer func() { icons = saved }()
	PlainIcons()
	m.conv.layout()
	for _, r := range screen(m) {
		if r >= 0xE000 && r <= 0xF8FF {
			t.Fatalf("%U needs a Nerd Font", r)
		}
	}
	checkSize(t, m)
}

func TestPickerRemembersTheTab(t *testing.T) {
	m := setup(t)
	open(m, meron)
	run(m, m.openPicker(stickerTab))
	m.closePicker()
	clickOn(t, m, icons.smile, tea.MouseLeft)
	if m.pick == nil || m.pick.tab != stickerTab {
		t.Error("should open where it was closed")
	}
}

func TestStickerSearch(t *testing.T) {
	m := setup(t)
	open(m, meron)
	run(m, m.openPicker(stickerTab))
	for _, r := range "cats" { // a pack we don't have
		press(m, r)
	}
	m.settle(t)
	if m.pick.query != "cats" || len(m.pick.files) != 24 {
		t.Fatalf("%q found %d", m.pick.query, len(m.pick.files))
	}
	checkSize(t, m)
	press(m, tea.KeyEscape)
	if m.pick == nil || m.pick.query != "" {
		t.Fatal("esc should clear the search first")
	}
	for _, r := range "rocket" {
		press(m, r)
	}
	m.settle(t)
	if len(m.pick.files) == 0 || m.pick.files[0].Emoji != "🚀" || !strings.HasPrefix(m.pick.files[0].Key, "Demo pack") {
		t.Fatalf("our own stickers come first: %+v", m.pick.files[:1])
	}
	run(m, press(m, tea.KeyEnter))
	if m.pick != nil || !m.conv.msgs[len(m.conv.msgs)-1].Out {
		t.Error("not sent")
	}
}

func TestLateSearchResultsAreDropped(t *testing.T) {
	m := setup(t)
	open(m, meron)
	run(m, m.openPicker(stickerTab))
	press(m, 'c')
	old := m.pick
	press(m, 'a')
	m.Update(foundMsg{view: old, files: []chat.File{{Key: "stale"}}})
	if len(m.pick.files) != 0 {
		t.Error("shows results for something else")
	}
}

func TestEmojiSuggestsStickers(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	m.composer.SetValue("🔥")
	m.Update(clearNoticeMsg(0))
	m.settle(t)
	if m.suggestHeight() == 0 || !strings.Contains(screen(m), "stickers for 🔥") {
		t.Fatalf("no suggestions:\n%s", screen(m))
	}
	for _, f := range m.hint.files {
		if f.Emoji != "🔥" {
			t.Errorf("suggests %s", f.Emoji)
		}
	}
	checkSize(t, m)
	n := len(m.conv.msgs)
	press(m, tea.KeyUp)
	press(m, tea.KeyRight)
	run(m, press(m, tea.KeyEnter))
	if len(m.conv.msgs) != n+1 || m.composer.Value() != "" || m.suggestHeight() != 0 {
		t.Error("the sticker should replace the emoji")
	}

	// Enter alone still sends the emoji itself.
	m.composer.SetValue("🔥")
	m.Update(clearNoticeMsg(0))
	m.settle(t)
	press(m, tea.KeyEnter)
	if o := m.outbox[len(m.outbox)-1]; o.text != "🔥" || o.resend != nil {
		t.Errorf("%+v", o)
	}

	m.composer.SetValue("🔥 nice")
	m.Update(clearNoticeMsg(0))
	if m.hint != nil {
		t.Error("only for an emoji alone")
	}
	// With the emoji picker open too.
	m.composer.Reset()
	m.openPicker(emojiTab)
	for _, r := range "rocket" {
		press(m, r)
	}
	press(m, tea.KeyEnter)
	m.settle(t)
	if m.suggestHeight() == 0 {
		t.Error("no suggestions next to the picker")
	}
	checkSize(t, m)
	for _, size := range [][2]int{{120, 40}, {80, 24}, {64, 18}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkSize(t, m)
		for _, p := range m.pickerPlacements() {
			if p.y+p.h > m.height-3 {
				t.Errorf("%v: picture over the text field: %+v", size, p)
			}
		}
	}
}

func TestPacks(t *testing.T) {
	m := setup(t)
	open(m, meron)
	run(m, m.openPicker(stickerTab))
	clickOn(t, m, icons.packs+" packs", tea.MouseLeft)
	if m.packs == nil || len(m.packs.sets) != 2 {
		t.Fatalf("%+v", m.packs)
	}
	run(m, press(m, '2'))
	if len(m.packs.sets) != 4 {
		t.Fatal("no trending packs")
	}
	m.packs.cursor = 2
	run(m, press(m, 'a'))
	if !m.packs.sets[2].Installed {
		t.Error("not added")
	}
	press(m, 'a')
	if m.menu == nil || m.menu.items[m.menu.cursor].label != "cancel" {
		t.Fatal("removing should ask")
	}
	pickLabel(t, m, "remove")
	if m.packs.sets[2].Installed {
		t.Error("not removed")
	}
	run(m, press(m, tea.KeyEnter))
	if m.packs.open == nil || len(m.packs.open.files) != 24 {
		t.Fatal("pack not shown")
	}
	for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkSize(t, m)
		inner := m.inner()
		for _, p := range m.placements() {
			if p.x >= inner.Min.X && (p.x+p.w > inner.Max.X || p.y+p.h > inner.Max.Y) {
				t.Errorf("%v: %+v is outside", size, p)
			}
		}
		for range 30 {
			press(m, 'j')
		}
		checkSize(t, m)
	}
	n := len(m.conv.msgs)
	run(m, press(m, tea.KeyEnter))
	if m.packs != nil || len(m.conv.msgs) != n+1 {
		t.Error("enter should send the sticker")
	}

	// From a sticker in the chat to its pack.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.setFocus(onMessages)
	m.conv.choose(m.conv.msgs[len(m.conv.msgs)-1].ID)
	m.messageMenu()
	pickLabel(t, m, "show its pack")
	if m.packs == nil || m.packs.open.set.Title != "Terminal cats" {
		t.Error("wrong pack")
	}
	press(m, tea.KeyEscape)
	if m.packs != nil {
		t.Error("esc should go back to the chat")
	}
}
