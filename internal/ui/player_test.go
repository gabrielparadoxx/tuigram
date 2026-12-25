package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/audio"
)

func playing3(m *Model) *playing {
	p := &playing{msgID: 1, chatID: meron, name: "Meron", sound: audio.NewClock(100, 20, audio.Settings{Speed: 1}), state: audio.State{Pos: 20, Duration: 100}}
	m.setPlay(p)
	m.resize()
	return p
}

// hit clicks on text in the player.
func hit(t *testing.T, m *Model, text string) {
	t.Helper()
	row := strings.Split(screen(m), "\n")[m.bodyHeight()]
	i := strings.Index(row, text)
	if i < 0 {
		t.Fatalf("no %q in %q", text, row)
	}
	m.Update(tea.MouseClickMsg{X: ansi.StringWidth(row[:i]), Y: m.bodyHeight(), Button: tea.MouseLeft})
}

func TestPlayerFitsEverywhere(t *testing.T) {
	m := setup(t)
	open(m, meron)
	p := playing3(m)
	for _, name := range []string{"Meron", "", strings.Repeat("ሰላም", 30)} {
		p.name = name
		for _, d := range []float64{0, 3, 100, 36000} {
			p.state.Duration = d
			for w := minWidth; w < 130; w += 3 {
				for _, h := range []int{12, 15, 30} {
					m.Update(tea.WindowSizeMsg{Width: w, Height: h})
					checkSize(t, m)
					if row := strings.Split(screen(m), "\n")[m.bodyHeight()]; h >= 15 && !strings.Contains(row, icons.cancel) {
						t.Fatalf("%d wide: no way to stop: %q", w, row)
					}
				}
			}
		}
	}
}

func TestPlayerButtons(t *testing.T) {
	m := setup(t)
	open(m, meron)
	p := playing3(m)
	hit(t, m, icons.pause)
	if !p.state.Paused {
		t.Error("not paused")
	}
	hit(t, m, icons.play)
	if p.state.Paused {
		t.Error("still paused")
	}
	m.Update(tea.KeyPressMsg{Code: '.', Mod: tea.ModAlt})
	if p.state.Pos != 25 {
		t.Error("forward", p.state.Pos)
	}
	m.Update(tea.KeyPressMsg{Code: ',', Mod: tea.ModAlt})
	if p.state.Pos != 20 {
		t.Error("back", p.state.Pos)
	}
	hit(t, m, icons.previous) // well into it, so it starts over
	if p.state.Pos != 0 {
		t.Error("previous", p.state.Pos)
	}
	p.state.Pos = 20
	hit(t, m, "━")
	if p.state.Pos != 0 {
		t.Error("click on the progress", p.state.Pos)
	}
	hit(t, m, "1x")
	hit(t, m, "- 100%")
	if m.sound != (audio.Settings{Speed: 1.5, Volume: 90}) {
		t.Errorf("%+v", m.sound)
	}
	m.Update(tea.MouseWheelMsg{X: 5, Y: m.bodyHeight(), Button: tea.MouseWheelUp})
	if m.sound.Volume != 100 {
		t.Error("wheel", m.sound.Volume)
	}
	// An answer from before a change doesn't undo it.
	m.Update(playStateMsg{play: p, state: audio.State{Pos: 77, Duration: 100}, changes: p.changes - 1})
	if p.state.Pos != 0 {
		t.Error("old state applied")
	}
}

func TestPlayerKeysWhileWriting(t *testing.T) {
	m := setup(t)
	open(m, meron)
	p := playing3(m)
	m.setFocus(onComposer)
	m.composer.SetValue("hi")
	alt := func(r rune) { m.Update(tea.KeyPressMsg{Code: r, Mod: tea.ModAlt}) }
	alt('p')
	alt('.')
	alt('s')
	alt('-')
	if !p.state.Paused || p.state.Pos != 25 || m.sound.Speed != 1.5 || m.sound.Volume != 90 || m.composer.Value() != "hi" {
		t.Errorf("%+v %+v %q", p.state, m.sound, m.composer.Value())
	}
}
