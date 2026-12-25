package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// patience is how long run waits for a command. Those which take longer count as
// timers. Tests which decode pictures need more, as the race detector is slow.
var patience = 150 * time.Millisecond

// run applies the messages a command produces, except for timers.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				run(m, c)
			}
		} else if msg != nil {
			_, next := m.Update(msg)
			if _, done := msg.(doneMsg); done { // what follows an action
				run(m, next)
			}
		}
	case <-time.After(patience):
	}
}

// clickOn clicks the first place where the text is shown.
func clickOn(t *testing.T, m *Model, text string, button tea.MouseButton) {
	t.Helper()
	for y, line := range strings.Split(screen(m), "\n") {
		if i := strings.Index(line, text); i >= 0 {
			run(m, m.click(tea.Mouse{X: ansi.StringWidth(line[:i]), Y: y, Button: button}))
			m.resize()
			return
		}
	}
	t.Fatalf("%q isn't on screen:\n%s", text, screen(m))
}

func TestNewViewsFillTheWindow(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	for _, size := range [][2]int{{120, 40}, {80, 24}, {64, 18}, {40, 20}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for name, show := range map[string]func(){
			"members":  func() { run(m, m.openMembers(nerds)) },
			"menu":     func() { m.conv.choose(m.conv.msgs[len(m.conv.msgs)-1].ID); m.messageMenu() },
			"rights":   func() { m.rightsMenu(m.chat(nerds), chat.Member{Name: "X"}) },
			"prompt":   func() { m.ask("title", "note", "value", 16, nil) },
			"emoji":    func() { m.openPicker(emojiTab) },
			"stickers": func() { run(m, m.openPicker(stickerTab)); run(m, m.loadFilesIfOpen()) },
			"gifs":     func() { run(m, m.openPicker(gifTab)) },
			"folded":   func() { m.toggleFolders() },
			"editing":  func() { m.editing = 1; m.composer.SetValue("a\nb\nc") },
		} {
			m.setFocus(onMessages)
			show()
			m.resize()
			t.Run(name, func(t *testing.T) { checkSize(t, m) })
			for range 30 {
				if m.menu != nil {
					m.keyMenu(tea.KeyPressMsg{Code: 'j', Text: "j"})
				} else if m.pick != nil {
					m.movePick(7)
				}
			}
			checkSize(t, m)
			m.uncover()
			m.pick, m.editing = nil, 0
			m.composer.Reset()
		}
	}
}

func (m *Model) loadFilesIfOpen() tea.Cmd {
	if m.pick == nil {
		return nil
	}
	return m.loadFiles()
}

func TestCaptionSentWhileThePictureIsStillPasting(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	m.pasting = meron
	m.composer.SetValue("look at this")
	press(m, tea.KeyEnter)
	if len(m.outbox) != 0 || m.composer.Value() != "look at this" {
		t.Fatal("the text left without its picture")
	}
	pic := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(pic, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.Update(pastedMsg{chatID: meron, path: pic})
	if len(m.outbox) != 1 || len(m.outbox[0].files) != 1 || m.outbox[0].text != "look at this" {
		t.Fatalf("%+v", m.outbox)
	}
}

func TestMediaStandsApart(t *testing.T) {
	m := setup(t)
	open(m, meron)
	msgs := m.conv.msgs
	for i := 1; i < len(msgs); i++ {
		if msgs[i].Media == "" && msgs[i-1].Media == "" {
			continue
		}
		if from := m.conv.spans[msgs[i].ID].from; m.conv.lines[from-1] != "" {
			t.Errorf("%q is glued to the message before it", msgs[i].Summary())
		}
	}
}

func TestDeleteNeedsConfirmation(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onMessages)
	n := len(m.conv.msgs)
	press(m, 'k')
	press(m, 'd')
	run(m, press(m, tea.KeyEnter)) // the cursor is on cancel
	if m.menu != nil || len(m.conv.msgs) != n {
		t.Fatal("enter alone deleted something")
	}
	press(m, 'd')
	press(m, 'j')
	run(m, press(m, tea.KeyEnter))
	if len(m.conv.msgs) != n-1 {
		t.Error("not deleted")
	}
}

func TestEditKeepsTheDraft(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.composer.SetValue("my draft")
	m.setFocus(onMessages)
	for _, x := range m.conv.msgs {
		if x.Out {
			m.conv.choose(x.ID)
		}
	}
	id := m.conv.selected
	press(m, 'e')
	if m.editing != id || m.composer.Value() != "ha, love it" {
		t.Fatalf("editing %d: %q", m.editing, m.composer.Value())
	}
	m.composer.SetValue("changed")
	run(m, press(m, tea.KeyEnter))
	i, _ := m.conv.find(id)
	if m.conv.msgs[i].Text != "changed" || m.composer.Value() != "my draft" || len(m.outbox) != 0 {
		t.Errorf("%+v, draft %q", m.conv.msgs[i], m.composer.Value())
	}
}

func TestMemberActions(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	run(m, m.openMembers(nerds))
	s := screen(m)
	for _, want := range []string{"owner · founder", "admin · moderator", "Lia"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	lia := m.members.list[3]
	m.memberMenu(nerds, lia)
	clickOn(t, m, "ban…", tea.MouseLeft)
	if m.menu == nil || m.menu.items[m.menu.cursor].label != "cancel" {
		t.Fatal("banning should ask first")
	}
	clickOn(t, m, "ban", tea.MouseLeft) // the title row does nothing
	m.memberMenu(nerds, m.members.list[0])
	for _, it := range m.menu.items {
		if it.danger {
			t.Errorf("offered %q on the owner", it.label)
		}
	}

	// Someone without rights gets no admin actions.
	m.chat(nerds).Owner = false
	m.memberMenu(nerds, lia)
	if len(m.menu.items) != 1 {
		t.Errorf("%+v", m.menu.items)
	}
}

func TestRightsMenuOnlyChangesWhatWeCanGive(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	c := m.chat(nerds)
	c.Owner, c.Rights = false, chat.AddAdmins|chat.PinMessages
	m.rightsMenu(c, chat.Member{ID: 21, Role: chat.Admin, Rights: chat.DeleteMessages | chat.PinMessages})
	if len(m.menu.items) != 4 { // two rights, save, cancel
		t.Fatalf("%+v", m.menu.items)
	}
	m.choose(0) // pin messages off
	run(m, m.choose(2))
	for _, x := range m.memberList(t) {
		if x.ID == 21 && x.Rights != chat.DeleteMessages {
			t.Errorf("rights %b", x.Rights)
		}
	}
}

func (m *Model) memberList(t *testing.T) []chat.Member {
	l, _, err := m.backend.Members(t.Context(), nerds, chat.AllMembers, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestMouseButtons(t *testing.T) {
	m := setup(t)
	open(m, meron)
	clickOn(t, m, "▾ folders", tea.MouseLeft)
	if !m.hideFolders || strings.Contains(screen(m), "○ people") {
		t.Error("folders still shown")
	}
	clickOn(t, m, "▸ folders", tea.MouseLeft)
	clickOn(t, m, "○ groups", tea.MouseLeft)
	if m.folder != 3 {
		t.Error("folder not chosen")
	}
	clickOn(t, m, "Terminal Nerds", tea.MouseLeft)
	if m.conv.chat.ID != nerds {
		t.Error("click opened the wrong chat")
	}
	clickOn(t, m, "«", tea.MouseLeft)
	if m.sidebarWidth() != 0 {
		t.Error("sidebar still shown")
	}
	clickOn(t, m, icons.menu, tea.MouseLeft)
	if m.sidebarWidth() == 0 {
		t.Error("sidebar didn't come back")
	}
	clickOn(t, m, icons.smile, tea.MouseLeft)
	if m.pick == nil {
		t.Fatal("no emoji picker")
	}
	for _, r := range "rocket" {
		press(m, r)
	}
	clickOn(t, m, "🚀", tea.MouseLeft)
	if m.composer.Value() != "🚀" {
		t.Errorf("composer has %q", m.composer.Value())
	}
	m.setFocus(onComposer)
	press(m, tea.KeyEnter)
	if m.composer.Value() != "" {
		t.Error("not sent")
	}
	clickOn(t, m, "who's bringing", tea.MouseRight)
	if m.menu == nil {
		t.Error("right click shows no menu")
	}
}

func TestClipsStop(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg isn't available")
	}
	m := setup(t)
	open(m, nerds)
	clear(m.clips) // open doesn't run what follows, which loads them
	var load func(tea.Msg)
	load = func(msg tea.Msg) { // without the hurry of run
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				load(cmd())
			}
			return
		}
		m.Update(msg)
	}
	load(m.animate()())
	if len(m.clips) != 1 {
		t.Fatal("GIF not loaded")
	}
	for _, c := range m.clips {
		if c.frames == nil || c.frames.Len < 10 {
			t.Fatal("GIF not decoded")
		}
		if _, on := c.frame(c.started.Add(time.Second), false); !on {
			t.Error("should move")
		}
		if n, on := c.frame(c.started.Add(time.Minute), false); on || n != 0 {
			t.Error("should have stopped")
		}
	}
	m.ticking, m.termFocused = false, false
	if m.animate() != nil {
		t.Error("plays in the background")
	}
}
