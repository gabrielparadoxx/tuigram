package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/audio"
	"tuigram/internal/chat"
)

// songs opens the shared music of a chat and plays the first song, without
// letting it start.
func songs(t *testing.T) (*Model, []chat.Message) {
	m := setup(t)
	open(m, meron)
	cmd := m.openShared(m.conv.chat.ID, "Meron", chat.Music)
	m.Update(cmd())
	list := m.shared.list
	if len(list) != 5 {
		t.Fatalf("%d songs", len(list))
	}
	m.takeShared(0)
	if m.play == nil || m.play.msgID != list[0].ID {
		t.Fatal("not playing")
	}
	return m, list
}

func TestNextSong(t *testing.T) {
	m, list := songs(t)
	m.skipTrack(1)
	if m.play.msgID != list[1].ID || m.shared.cursor != 1 {
		t.Fatalf("playing %d, cursor %d", m.play.msgID, m.shared.cursor)
	}
	m.skipTrack(1)
	m.skipTrack(-1) // just started, so the one before
	if m.play.msgID != list[1].ID {
		t.Errorf("previous: playing %d", m.play.msgID)
	}
	m.play.sound = audio.NewClock(100, 30, audio.Settings{Speed: 1})
	m.play.state.Pos = 30 // well into it, so it starts over
	m.skipTrack(-1)
	if m.play.msgID != list[1].ID || m.play.state.Pos != 0 {
		t.Errorf("didn't start over: %d at %v", m.play.msgID, m.play.state.Pos)
	}
	for range 5 {
		m.skipTrack(1)
	}
	if m.play.msgID != list[4].ID {
		t.Errorf("went past the end: %d", m.play.msgID)
	}
}

func TestSongEnds(t *testing.T) {
	m, list := songs(t)
	ended := m.play
	m.stopSound()
	m.playNext(ended)
	if m.play == nil || m.play.msgID != list[1].ID {
		t.Fatal("didn't go on to the next song")
	}
	voice := &playing{kind: chat.Voice, list: ended.list, msgID: list[0].ID, chatID: list[0].ChatID}
	m.stopSound()
	if m.playNext(voice); m.play != nil {
		t.Error("voice messages shouldn't go on")
	}
}

func TestPlayerKeys(t *testing.T) {
	m, list := songs(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	click(m, 30, m.bodyHeight()) // beside the buttons
	if !m.playerOn {
		t.Fatal("a click didn't give the player the keys")
	}
	if s := screen(m); !strings.Contains(s, "previous, next song") {
		t.Errorf("no hints:\n%s", s)
	}
	m.key(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.play.msgID != list[1].ID || !m.playerOn {
		t.Fatalf("→ didn't go to the next song: %d", m.play.msgID)
	}
	m.key(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.sound.Volume <= 100 {
		t.Errorf("volume %d", m.sound.Volume)
	}
	m.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.playerOn || m.shared == nil {
		t.Error("esc should only leave the player")
	}
	m.focusPlayer()
	click(m, 5, 5)
	if m.playerOn {
		t.Error("a click elsewhere should take the keys back")
	}
}

func click(m *Model, x, y int) {
	screen(m) // zones come from drawing
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// clickText clicks on text in a row of the screen.
func clickText(t *testing.T, m *Model, y int, text string) {
	t.Helper()
	row := strings.Split(screen(m), "\n")[y]
	i := strings.Index(row, text)
	if i < 0 {
		t.Fatalf("no %q in %q", text, row)
	}
	m.Update(tea.MouseClickMsg{X: ansi.StringWidth(row[:i]), Y: y, Button: tea.MouseLeft})
}

func TestTitleTogglesPlayer(t *testing.T) {
	m, list := songs(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	name := list[0].File.Name
	clickText(t, m, m.bodyHeight(), name)
	if !m.playerOn {
		t.Fatal("a click on the title didn't give the player the keys")
	}
	clickText(t, m, m.bodyHeight(), name)
	if m.playerOn {
		t.Fatal("a second click didn't give them back")
	}

	// Every hint of the player works with a click, and keeps it in the player.
	m.togglePlayer()
	clickText(t, m, m.height-1, "next song")
	if m.play.msgID != list[1].ID || !m.playerOn {
		t.Errorf("→ hint: playing %d, keys %v", m.play.msgID, m.playerOn)
	}
	before := m.sound.Volume
	clickText(t, m, m.height-1, "volume")
	if m.sound.Volume == before {
		t.Error("volume hint did nothing")
	}
	clickText(t, m, m.height-1, "speed")
	if m.sound.Speed == 1 {
		t.Error("speed hint did nothing")
	}
	clickText(t, m, m.height-1, "leave")
	if m.playerOn {
		t.Error("esc hint didn't leave")
	}
}
