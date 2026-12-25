package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

func pickLabel(t *testing.T, m *Model, label string) {
	t.Helper()
	for i, it := range m.menu.items {
		if it.label == label {
			run(m, m.choose(i))
			return
		}
	}
	t.Fatalf("no %q in %+v", label, m.menu.items)
}

func labels(items []menuItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.label)
	}
	return strings.Join(out, "|")
}

func TestRightClickOpensTheProfile(t *testing.T) {
	m := setup(t)
	clickOn(t, m, "Meron", tea.MouseRight)
	if m.profile == nil || m.profile.id != meron || m.menu != nil {
		t.Fatal("no profile")
	}
	for id, want := range map[int64]string{
		meron:             "open chat|clear chat…|delete chat…",
		1:                 "open chat|clear chat…|delete chat…",
		nerds:             "open chat|members|manage…|clear chat…|leave group…",
		chat.ChannelID(8): "open chat|leave channel…",
		chat.GroupID(9):   "open chat|members|clear chat…|leave group…|delete chat…",
	} {
		run(m, m.openProfile(id))
		got := "|" + labels(m.profileItems()) + "|"
		for _, l := range strings.Split(want, "|") {
			if !strings.Contains(got, "|"+l+"|") {
				t.Errorf("%d lacks %s: %s", id, l, got)
			}
		}
		if strings.Contains(got, "manage…") != (id == nerds) {
			t.Errorf("%d: wrong about managing: %s", id, got)
		}
	}
	m.profile = nil
	m.setFocus(onSidebar)
	press(m, 'm')
	if m.menu != nil {
		t.Error("the menu is still there")
	}
	// Every one of them asks first, with the cursor on cancel.
	for _, id := range []int64{meron, 1, nerds, chat.GroupID(9)} {
		for _, it := range m.removals(m.chat(id)) {
			m.menu = nil
			it.run()
			if m.menu == nil || m.menu.items[m.menu.cursor].label != "cancel" {
				t.Errorf("%q on %d doesn't ask", it.label, id)
			}
			if id != meron && strings.Contains(labels(m.menu.items), "for me and") {
				t.Errorf("%q on %d offers to delete for others", it.label, id)
			}
		}
	}
}

func TestClearDeleteLeave(t *testing.T) {
	m := setup(t)
	open(m, meron)
	run(m, m.openProfile(meron))
	pickItem(t, m, "clear chat…")
	pickLabel(t, m, "cancel")
	if len(m.conv.msgs) == 0 {
		t.Fatal("cancel cleared the chat")
	}
	run(m, m.openProfile(meron))
	pickItem(t, m, "clear chat…")
	pickLabel(t, m, "only for me")
	pickLabel(t, m, "yes, only for me")
	if m.chat(meron) == nil || len(m.conv.msgs) != 0 {
		t.Error("the chat should be there, but empty")
	}
	m.composer.SetValue("half a thought")
	run(m, m.openProfile(meron))
	pickItem(t, m, "delete chat…")
	pickLabel(t, m, "for me and Meron")
	pickLabel(t, m, "yes, for me and Meron")
	if m.chat(meron) != nil || m.conv.chat != nil || m.composer.Value() != "" {
		t.Error("the chat is still here")
	}
	if m.chat(m.cursor) == nil {
		t.Error("the cursor is nowhere")
	}
	checkSize(t, m)
	run(m, m.openProfile(nerds))
	pickItem(t, m, "leave group…")
	pickLabel(t, m, "leave")
	pickLabel(t, m, "yes, leave")
	if m.chat(nerds) != nil {
		t.Error("still in the group")
	}
}

// Slips of the mouse or keyboard don't get past the second question.
func TestAsksTwice(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}} {
		for _, first := range []string{"only for me", "for me and Meron"} {
			m := setup(t)
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			run(m, m.openProfile(meron))
			pickItem(t, m, "delete chat…")
			screen(m)
			at := -1
			for i, it := range m.menu.items {
				if it.label == first {
					at = i
				}
			}
			m.menu.cursor = at
			_, space := m.menuHead(m.width-m.sidebarWidth(), m.height-1)
			row := at - m.menu.top
			run(m, m.choose(at))
			if m.menu == nil || !m.menu.second || m.menu.cursor != 0 || m.chat(meron) == nil {
				t.Fatalf("%v %q: no second question", size, first)
			}
			checkSize(t, m)
			if row < space { // the same spot again
				run(m, m.choose(m.menu.top+row))
			}
			if m.chat(meron) == nil {
				t.Fatalf("%v %q: a double click deleted the chat", size, first)
			}
		}
	}

	m := setup(t)
	run(m, m.openProfile(meron))
	pickItem(t, m, "delete chat…")
	pickLabel(t, m, "only for me")
	run(m, press(m, tea.KeyEnter)) // on cancel
	if m.menu != nil || m.profile == nil || m.chat(meron) == nil {
		t.Fatal("cancel should go back to the profile")
	}
	pickItem(t, m, "delete chat…")
	pickLabel(t, m, "only for me")
	press(m, 'j') // past the gap
	run(m, press(m, tea.KeyEnter))
	if m.chat(meron) != nil {
		t.Error("not deleted after saying yes twice")
	}
}

func TestProfileActions(t *testing.T) {
	m := setup(t)
	open(m, meron)
	run(m, m.openProfile(meron))
	s := labels(m.profileItems())
	for _, want := range []string{"2 saved messages", "130 photos", "5 audio files", "12 shared links", "3 GIFs",
		"2 groups in common", "share this contact…", "edit contact…", "delete contact…", "block…"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in %s", want, s)
		}
	}
	act := func(label string) {
		t.Helper()
		for _, it := range m.profileItems() {
			if it.label == label {
				run(m, it.run())
				return
			}
		}
		t.Fatalf("no %q in %s", label, labels(m.profileItems()))
	}
	act("block…")
	pickLabel(t, m, "block")
	pickLabel(t, m, "yes, block")
	act("unblock")
	act("delete contact…")
	pickLabel(t, m, "delete contact")
	pickLabel(t, m, "yes, delete contact")
	act("add to contacts…")
	m.prompt.input.SetValue("Meri")
	run(m, press(m, tea.KeyEnter))
	m.prompt.input.SetValue("T")
	run(m, press(m, tea.KeyEnter))
	if c := m.chat(meron); c.Name != "Meri T" {
		t.Errorf("named %q", c.Name)
	}
	act("share this contact…")
	typed(m, "nerds")
	run(m, press(m, tea.KeyEnter))
	if c := m.chat(nerds); !strings.Contains(c.Preview, "contact") {
		t.Errorf("preview %q", c.Preview)
	}
	act("2 groups in common")
	pickLabel(t, m, "Terminal Nerds")
	if m.conv.chat.ID != nerds || m.profile != nil {
		t.Error("didn't go to the group")
	}
}

func TestSharedMedia(t *testing.T) {
	m := setup(t)
	open(m, meron)
	for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		run(m, m.openProfile(meron))
		for range 30 {
			checkSize(t, m)
			press(m, 'j')
		}
		for kind := range chat.SharedKind(chat.SharedKinds) {
			run(m, m.openShared(meron, "Meron", kind))
			checkSize(t, m)
			for range 300 {
				run(m, m.keyShared(tea.KeyPressMsg{Code: 'j', Text: "j"}))
			}
			checkSize(t, m)
			if want := map[chat.SharedKind]int{chat.Photos: 130}[kind]; want != 0 && len(m.shared.list) != want {
				t.Errorf("loaded %d of %d", len(m.shared.list), want)
			}
			if kind == chat.Photos {
				inner := m.inner()
				for _, p := range m.sharedPlacements() {
					if p.x < inner.Min.X || p.x+p.w > inner.Max.X || p.y < inner.Min.Y || p.y+p.h > inner.Max.Y {
						t.Errorf("%dx%d: picture outside: %+v", size[0], size[1], p)
					}
				}
			}
		}
	}
	run(m, m.openShared(meron, "Meron", chat.Photos))
	run(m, m.takeShared(0))
	first := m.viewer.ID
	press(m, tea.KeyRight)
	if m.viewer == nil || m.viewer.ID == first {
		t.Error("right should show the next photo")
	}
	press(m, tea.KeyEscape)
	press(m, tea.KeyEscape)
	if m.viewer != nil || m.shared != nil || m.profile == nil {
		t.Error("esc should go back one step at a time")
	}
}

func TestOnlyWebLinksOpen(t *testing.T) {
	m := setup(t)
	for _, l := range []string{"file:///etc/passwd", "javascript:alert(1)", "--help", "", "https://", "tg://x"} {
		cmd := m.openLink(l)
		if l == "tg://x" { // looked up here, never handed to the browser
			run(m, cmd)
		}
		if !m.noticeIsErr {
			t.Errorf("%q would be opened", l)
		}
		m.noticeIsErr = false
	}
}

func TestGroupProfileFromMessages(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.setFocus(onMessages)
	m.conv.move(-1) // someone else's message
	if msg := m.selected(); msg == nil || msg.Out || msg.SenderID == nerds {
		t.Fatal("pick a message from someone else:", msg)
	}
	cmd := press(m, 'p')
	if m.profile == nil || m.profile.id != nerds {
		t.Fatal("p should open the group, not the sender")
	}
	finish(m, cmd)
	var labels []string
	for _, it := range m.profileItems() {
		labels = append(labels, it.label)
	}
	all := strings.Join(labels, " | ")
	for _, want := range []string{"photos", "videos", "files", "shared links", "voice messages"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in %s", want, all)
		}
	}
}

// finish runs what a command starts, and what that starts.
func finish(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			finish(m, c)
		}
	case nil:
	default:
		m.Update(msg)
	}
}

func TestGroupNameTwice(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	clickName := func() {
		m.View() // lays out what can be clicked
		finish(m, m.click(tea.Mouse{X: m.sidebarWidth() + 12, Y: 0, Button: tea.MouseLeft}))
	}
	clickName()
	if m.members == nil || m.members.chatID != nerds {
		t.Fatal("the first click should list the members")
	}
	clickName()
	if m.members != nil || m.profile == nil || m.profile.id != nerds {
		t.Fatal("the second click should open the group")
	}
	if !strings.Contains(screen(m), "photos") {
		t.Error("no shared photos on the group's page")
	}
}
