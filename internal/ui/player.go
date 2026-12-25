package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/audio"
)

const (
	seekStep   = 5 // seconds
	volumeStep = 10
)

var speeds = []float64{1, 1.5, 2, 0.5}

// playerRows is the height of the player, which is there while a sound plays,
// whatever else is on screen.
func (m *Model) playerRows() int {
	if m.play == nil || m.height < minHeight+3 {
		return 0
	}
	return 1
}

// bodyHeight is what is left above the player and the hints.
func (m *Model) bodyHeight() int { return m.height - 1 - m.playerRows() }

// player draws the buttons, the progress and the settings of the sound. In a
// narrow window the less important parts are left out.
func (m *Model) player() string {
	p, y := m.play, m.bodyHeight()
	pos := p.now()
	// A click beside the buttons gives the keys to the player.
	m.zone(0, y, m.width, m.focusPlayer)

	var out strings.Builder
	at := 0
	text := func(s string) {
		out.WriteString(s)
		at += ansi.StringWidth(s)
	}
	button := func(s string, act func() tea.Cmd) {
		m.zone(at, y, ansi.StringWidth(s), act)
		text(sAccent.Render(s))
	}

	icon := icons.pause
	if p.sound == nil || p.state.Waiting {
		icon = "…"
	} else if p.state.Paused {
		icon = icons.play
	}
	if m.playerOn {
		text(sAccent.Render("▌"))
	} else {
		text(" ")
	}
	_, after := neighbor(p, 1)
	button(icons.previous+"  ", func() tea.Cmd { return m.skipTrack(-1) }) // or starts it over
	button(icon+"  ", m.toggleSound)
	if after {
		button(icons.next+"  ", func() tea.Cmd { return m.skipTrack(1) })
	} else {
		text(sLine.Render(icons.next) + "  ") // nothing after it
	}

	total := max(p.state.Duration, pos)
	times := [2]string{clock(int(pos)), clock(int(total))}
	speed := trf(" %gx ", m.sound.Speed)
	volume := fmt.Sprintf("%3d%%", m.sound.Volume)
	// left is the room for the progress after everything else.
	left := m.width - at - len(times[0]) - len(times[1]) - 3 - 4
	showSpeed := left-len(speed)-1 >= 6
	if showSpeed {
		left -= len(speed) + 1
	}
	showVolume := left-14 >= 14
	if showVolume {
		left -= 14
	}
	if name := cut(p.name, min(30, left/2)); left >= 24 && name != "" {
		m.zone(at, y, ansi.StringWidth(name), m.togglePlayer)
		left -= ansi.StringWidth(name) + 2
		style := sText
		if m.playerOn {
			style = sAccent.Bold(true)
		}
		text(style.Render(name) + "  ")
	}
	text(sDim.Render(times[0]) + " ")
	if bars := max(0, left); bars > 0 {
		done := 0
		if total > 0 {
			done = min(bars, int(pos/total*float64(bars)+0.5))
		}
		for i := range bars {
			m.zone(at+i, y, 1, func() tea.Cmd { return m.seekTo(total * float64(i) / float64(bars)) })
		}
		text(sAccent.Render(strings.Repeat("━", done)) + sLine.Render(strings.Repeat("━", bars-done)))
	}
	text(" " + sDim.Render(times[1]) + " ")
	if showSpeed {
		button(speed, m.nextSpeed)
		text(" ")
	}
	if showVolume {
		text(sDim.Render(icons.volume + "  "))
		button("- ", func() tea.Cmd { return m.changeVolume(-volumeStep) })
		text(sSubtext.Render(volume))
		button(" + ", func() tea.Cmd { return m.changeVolume(volumeStep) })
		text("  ")
	}
	button(" "+icons.cancel+"  ", func() tea.Cmd { m.stopSound(); return m.leavePlayer() })
	return pad(out.String(), m.width)
}

// keyPlayer handles the keys which work everywhere, also while writing.
func (m *Model) keyPlayer(k tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.play == nil {
		return nil, false
	}
	switch k.String() {
	case "alt+p":
		return m.toggleSound(), true
	case "alt+[":
		return m.skipTrack(-1), true
	case "alt+]":
		return m.skipTrack(1), true
	case "alt+,":
		return m.seekSound(-seekStep), true
	case "alt+.":
		return m.seekSound(seekStep), true
	case "alt+s":
		return m.nextSpeed(), true
	case "alt+-":
		return m.changeVolume(-volumeStep), true
	case "alt+=", "alt++", "alt+shift+=":
		return m.changeVolume(volumeStep), true
	case "alt+x":
		m.stopSound()
		return nil, true
	}
	return nil, false
}

func (m *Model) toggleSound() tea.Cmd {
	if m.play == nil || m.play.sound == nil {
		return nil
	}
	m.holdPosition()
	m.play.state.Paused = !m.play.state.Paused
	return m.control(player.Toggle)
}

func (m *Model) seekSound(by int) tea.Cmd {
	if m.play == nil || m.play.sound == nil {
		return nil
	}
	m.holdPosition()
	s := &m.play.state
	s.Pos = max(0, s.Pos+float64(by))
	if s.Duration > 0 {
		s.Pos = min(s.Pos, s.Duration)
	}
	m.jumped()
	return m.control(func(p player) error { return p.Seek(by) })
}

func (m *Model) seekTo(pos float64) tea.Cmd {
	if m.play == nil || m.play.sound == nil {
		return nil
	}
	m.holdPosition()
	m.play.state.Pos = pos
	m.jumped()
	return m.control(func(p player) error { return p.SeekTo(pos) })
}

func (m *Model) nextSpeed() tea.Cmd {
	next := speeds[0]
	for i, s := range speeds {
		if s == m.sound.Speed {
			next = speeds[(i+1)%len(speeds)]
		}
	}
	m.sound.Speed = next
	return m.tune()
}

func (m *Model) changeVolume(by int) tea.Cmd {
	m.sound.Volume = min(max(0, m.sound.Volume+by), audio.MaxVolume)
	return m.tune()
}

// tune applies the speed and volume, which are kept for the next sounds too.
func (m *Model) tune() tea.Cmd {
	if m.play == nil || m.play.sound == nil {
		return nil // gotSound applies them
	}
	m.holdPosition()
	m.play.speed = m.sound.Speed
	m.play.sound.Set(m.sound)
	return m.control(player.Apply)
}

// control sends something to the player in the background. The change shows
// right away, so answers which were on their way are out of date.
func (m *Model) control(do func(player) error) tea.Cmd {
	m.play.changes++
	m.setPlay(m.play)
	s := m.play.sound
	return func() tea.Msg { do(s); return nil }
}

// holdPosition makes the position of a video exact before it changes.
func (m *Model) holdPosition() {
	if mv := m.play.movie; mv != nil {
		m.play.state.Pos, mv.asOf = m.play.now(), time.Now()
	}
}

// jumped makes a video show the new position.
func (m *Model) jumped() {
	if mv := m.play.movie; mv != nil {
		mv.stale = true
	}
}

// showPlaying goes to the message which is playing.
func (m *Model) showPlaying() tea.Cmd {
	p := m.play
	if p == nil || p.movie != nil && !p.movie.inline { // a video is in view already
		return nil
	}
	cmd := m.openChat(p.chatID)
	if m.conv.chat != nil && m.conv.chat.ID == p.chatID {
		if _, ok := m.conv.find(p.msgID); ok {
			cmd = m.setFocus(onMessages)
			m.conv.choose(p.msgID)
		}
	}
	return cmd
}
