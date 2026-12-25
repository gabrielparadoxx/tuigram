package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/demo"
)

var saron = chat.SecretID(5)

func TestSecretChatMenu(t *testing.T) {
	m := setup(t)
	open(m, saron)
	m.conv.loading = false
	if s := screen(m); !strings.Contains(s, icons.lock+" Saron") || !strings.Contains(s, "timer 1h") {
		t.Error("not marked as secret\n", s)
	}
	run(m, m.openProfile(saron))
	if m.menu == nil || m.profile != nil {
		t.Fatal("no menu")
	}
	pickLabel(t, m, "messages delete themselves after 1h…")
	pickLabel(t, m, "after 5s")
	run(m, m.reload())
	if c := m.chat(saron); c.Secret.Timer != 5 {
		t.Error("the timer is", c.Secret.Timer)
	}
	run(m, m.openProfile(saron))
	pickLabel(t, m, "end the secret chat…")
	if m.chat(saron).Secret.State != chat.SecretReady {
		t.Fatal("didn't ask")
	}
	if strings.Contains(labels(m.menu.items), "delete chat") {
		t.Error("two ways to do the same")
	}
	pickLabel(t, m, "only for me")
	if m.chat(saron) == nil {
		t.Fatal("asked only once")
	}
	pickLabel(t, m, "yes, only for me")
	run(m, m.reload())
	if m.chat(saron) != nil || m.conv.chat != nil || strings.Contains(screen(m), "Saron") {
		t.Error("it's still there\n", screen(m))
	}
}

// One which they ended stays until we delete it, with its messages.
func TestTheyEndedTheSecretChat(t *testing.T) {
	m := setup(t)
	open(m, saron)
	if err := m.backend.EndSecret(t.Context(), saron); err != nil {
		t.Fatal(err)
	}
	run(m, m.reload())
	if c := m.chat(saron); c == nil || c.CanSend || !strings.Contains(screen(m), "this secret chat has ended") {
		t.Error(screen(m))
	}
	run(m, m.openProfile(saron))
	pickLabel(t, m, "delete chat…")
	pickLabel(t, m, "only for me")
	pickLabel(t, m, "yes, only for me")
	run(m, m.reload())
	if m.chat(saron) != nil {
		t.Error("still there")
	}
}

func TestSecretKeyPicture(t *testing.T) {
	v := &keyView{key: append([]byte{0b11100100, 0, 0, 0b01}, make([]byte, 32)...)}
	for x, want := range keyColors { // the lowest bits come first
		if got := v.pixel(x, 0); got != want {
			t.Errorf("%d is %s, not %s", x, got, want)
		}
	}
	if v.pixel(0, 1) != keyColors[1] { // 12 to a row
		t.Error("wrong rows")
	}
	if n := v.numbers(); len(n) != 4 || n[0] != "E4 00 00 01 00 00 00 00" {
		t.Error(n)
	}

	m := setup(t)
	open(m, saron)
	run(m, m.openProfile(saron))
	pickLabel(t, m, "compare the key…")
	if m.keyShown == nil || len(m.keyShown.key) != 36 {
		t.Fatal("no key")
	}
	for _, size := range [][2]int{{120, 40}, {80, 24}, {64, 18}, {40, 20}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkSize(t, m)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if !strings.Contains(screen(m), m.keyShown.numbers()[3]) {
		t.Error(screen(m))
	}
	press(m, tea.KeyEscape)
	if m.keyShown != nil {
		t.Error("still open")
	}
}

func TestSecretChatRequest(t *testing.T) {
	for _, accept := range []bool{true, false} {
		m := setup(t)
		id := m.backend.(*demo.Backend).AskForSecret(meron).ID
		run(m, m.reload())
		run(m, m.openChat(id))
		if m.menu == nil || !strings.Contains(labels(m.menu.items), "accept|decline") {
			t.Fatal("should ask when it's opened")
		}
		asking := m.menu
		m.menu, m.conv.loading = nil, false
		s := screen(m)
		m.menu = asking
		if !strings.Contains(s, "wants to talk") || !strings.Contains(s, "click here to accept or decline") {
			t.Error(s)
		}
		if accept {
			pickLabel(t, m, "accept")
			run(m, m.reload())
			if x := m.chat(id); x == nil || !x.CanSend {
				t.Errorf("%+v", x)
			}
			continue
		}
		pickLabel(t, m, "decline")
		run(m, m.reload())
		if m.chat(id) != nil {
			t.Error("still in the list")
		}
	}
}

func TestStartSecretChat(t *testing.T) {
	m := setup(t)
	run(m, m.openProfile(meron))
	pickItem(t, m, "start a secret chat…")
	if m.menu == nil {
		t.Fatal("no explanation")
	}
	pickLabel(t, m, "start a secret chat")
	m.conv.loading = false
	if s := screen(m); !strings.Contains(s, "waiting for an answer") || !strings.Contains(s, "they have to accept") {
		t.Error(s)
	}
	if c := m.conv.chat; c == nil || c.Secret == nil || c.Secret.User != meron || c.Name != "Meron" {
		t.Errorf("%+v", c)
	}
}

// Nothing in a secret chat may lead to a way out of it.
func TestSecretMessagesStay(t *testing.T) {
	m := setup(t)
	open(m, saron)
	m.setFocus(onMessages)
	mine := m.conv.msgs[len(m.conv.msgs)-1]
	m.conv.choose(mine.ID)
	m.messageMenu()
	all := labels(m.menu.items)
	for _, bad := range []string{"forward", "edit", "pin", "react", "seen", "only for me"} {
		if strings.Contains(all, bad) {
			t.Errorf("%q in %s", bad, all)
		}
	}
	if !strings.Contains(all, "reply") {
		t.Error(all)
	}
	m.menu = nil
	run(m, m.forward())
	if m.menu != nil || !strings.Contains(m.notice, "can't be forwarded") {
		t.Error(m.notice)
	}
	if strings.Contains(screen(m), "f forward") || strings.Contains(screen(m), "+ react") {
		t.Error("the hints offer what can't work")
	}
	if canEdit(&mine) || canReact(&mine) || canSeeReaders(&mine, m.conv.chat) {
		t.Error("offers what can't work")
	}
	run(m, m.openPicker(stickerTab))
	if m.pick == nil || m.pick.tab != emojiTab {
		t.Error("only emojis work")
	}
	m.pick = nil
	m.compose()
	for _, text := range []string{"@me", "@gif cats", "😀", "/start"} {
		m.composer.SetValue(text)
		if m.suggest() != nil || m.updateAssist() != nil || m.assist != nil || m.hint != nil && len(m.hint.files) > 0 {
			t.Errorf("%q asks someone", text)
		}
	}
	if _, ok := m.unsaved(saron); ok {
		t.Error("the draft would go to the server")
	}
	open(m, meron) // forwarding to a secret chat would be in the open
	m.chooseChat("to", "", func(*chat.Chat) tea.Cmd { return nil })
	if strings.Contains(labels(m.menu.items), "Saron") {
		t.Error("offers the secret chat")
	}
}

func TestPrivateFilesAreGone(t *testing.T) {
	if _, err := os.Stat(privateRoot); err != nil {
		t.Skip(err)
	}
	m := setup(t)
	path, err := m.tempFor(&chat.File{Private: true}, "save")
	if err != nil || !strings.HasPrefix(path, privateRoot+"/tuigram-") {
		t.Fatal(path, err)
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Error(info.Mode(), err)
	}
	if other, _ := m.tempFor(&chat.File{}, "save"); filepath.Dir(other) == filepath.Dir(path) {
		t.Error("mixed up")
	}
	open(m, saron)
	if here, _ := m.tempHere("voice.ogg"); filepath.Dir(here) != filepath.Dir(path) {
		t.Error("a recording for a secret chat is on the disk:", here)
	}
	m.cleanup()
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Error("still there")
	}
}

func TestSweepPrivate(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	keep := []string{fmt.Sprintf("tuigram-%d-1", os.Getpid()), "tuigram-x-1", "other-1-1", "tuigram-"}
	old := fmt.Sprintf("tuigram-%d-77", gone.Process.Pid)
	for _, d := range append(keep, old) {
		if err := os.Mkdir(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sweepPrivate(root)
	list, _ := os.ReadDir(root)
	if len(list) != len(keep) || slices.ContainsFunc(list, func(e os.DirEntry) bool { return e.Name() == old }) {
		t.Error(list)
	}
}

func TestNoticeIsShown(t *testing.T) {
	m := setup(t)
	m.Update(eventMsg{chat.Notice{Text: "Your secret chats are closed: x"}})
	if !strings.Contains(m.notice, "are closed") {
		t.Error(m.notice)
	}
}

// A secret message which couldn't go out yet is replaced once it did.
func TestSecretMessageOnItsWay(t *testing.T) {
	m := setup(t)
	open(m, saron)
	n := len(m.conv.msgs)
	msg := chat.Message{ID: 7000, ChatID: saron, Out: true, Text: "slow", Pending: true}
	m.outbox = []outgoing{{id: firstPendingID, chatID: saron, typed: "slow"}}
	m.conv.put(m.outbox[0].message())
	m.gotSent(sentMsg{msgs: []chat.Message{msg}})
	if len(m.conv.msgs) != n+1 || !m.conv.msgs[n].Pending {
		t.Fatal("not waiting")
	}
	msg.Pending = false
	m.Update(eventMsg{chat.EditedMessage{Message: msg}})
	if len(m.conv.msgs) != n+1 || m.conv.msgs[n].Pending {
		t.Error("still waiting")
	}
}
