package ui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// restartAfter is how far into a song "previous" starts it over instead, as
// music players do.
const restartAfter = 3 // seconds

// queueFor is the list a sound was started from, in the order it is shown:
// the shared sounds of a profile, or the messages of the chat. The songs
// before and after it there are the previous and next ones.
func (m *Model) queueFor(msg chat.Message) func() []chat.Message {
	if v := m.shared; v != nil && slices.ContainsFunc(v.list, func(o chat.Message) bool { return o.ID == msg.ID }) {
		return func() []chat.Message { return v.list } // more pages come in as it's scrolled
	}
	if m.conv.chat != nil && m.conv.chat.ID == msg.ChatID {
		msgs := slices.Clone(m.conv.msgs)
		return func() []chat.Message { return msgs }
	}
	return nil
}

// neighbor finds the sound of the same kind next to one: by 1 is the next
// one, -1 the one before.
func neighbor(p *playing, by int) (chat.Message, bool) {
	if p == nil || p.list == nil || p.movie != nil {
		return chat.Message{}, false
	}
	list := p.list()
	i := slices.IndexFunc(list, func(o chat.Message) bool { return o.ID == p.msgID && o.ChatID == p.chatID })
	if i < 0 {
		return chat.Message{}, false
	}
	for i += by; i >= 0 && i < len(list); i += by {
		if f := list[i].File; f.Playable() && f.Kind == p.kind {
			return list[i], true
		}
	}
	return chat.Message{}, false
}

// skipTrack goes to the next or previous song. Previous starts the song over
// when it has played a while.
func (m *Model) skipTrack(by int) tea.Cmd {
	p := m.play
	if p == nil {
		return nil
	}
	if by < 0 && p.now() > restartAfter {
		return m.seekTo(0)
	}
	next, ok := neighbor(p, by)
	if !ok {
		if by < 0 {
			return m.seekTo(0)
		}
		return m.say(tr("That was the last one"), false)
	}
	return tea.Batch(m.startSound(next, p.list), m.follow(next))
}

// follow moves the selection to the new song where it's listed, so it's easy
// to see what plays.
func (m *Model) follow(msg chat.Message) tea.Cmd {
	if v := m.shared; v != nil {
		if i := slices.IndexFunc(v.list, func(o chat.Message) bool { return o.ID == msg.ID }); i >= 0 {
			return m.moveShared(i - v.cursor) // which loads more near the end
		}
		return nil
	}
	if m.focus == onMessages && m.conv.chat != nil && m.conv.chat.ID == msg.ChatID {
		if _, ok := m.conv.find(msg.ID); ok {
			m.conv.choose(msg.ID)
		}
	}
	return nil
}

// playNext goes on to the next song when one ends. Voice messages don't, as
// the next one may be from much later.
func (m *Model) playNext(ended *playing) tea.Cmd {
	if ended.kind != chat.Audio {
		return nil
	}
	next, ok := neighbor(ended, 1)
	if !ok {
		return nil
	}
	return tea.Batch(m.startSound(next, ended.list), m.follow(next))
}

// focusPlayer gives the keys to the player, until esc, tab or a click
// elsewhere.
func (m *Model) focusPlayer() tea.Cmd {
	if m.play != nil && m.playerRows() > 0 {
		m.playerOn = true
		m.composer.Blur() // so typing clearly goes elsewhere
	}
	return nil
}

// togglePlayer is a click on the name of the song: it gives the keys to the
// player, and a second click gives them back.
func (m *Model) togglePlayer() tea.Cmd {
	if m.playerOn {
		return m.leavePlayer()
	}
	return m.focusPlayer()
}

// leavePlayer gives the keys back to what had them.
func (m *Model) leavePlayer() tea.Cmd {
	m.playerOn = false
	if m.focus == onComposer {
		return m.composer.Focus()
	}
	return nil
}

// keyPlayerPane handles the keys while the player has them.
func (m *Model) keyPlayerPane(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "left", "h", "p", "b":
		return m.skipTrack(-1)
	case "right", "l", "n":
		return m.skipTrack(1)
	case "space", "enter", "k":
		return m.toggleSound()
	case ",", "shift+left", "[":
		return m.seekSound(-seekStep)
	case ".", "shift+right", "]":
		return m.seekSound(seekStep)
	case "up", "+", "=":
		return m.changeVolume(volumeStep)
	case "down", "-":
		return m.changeVolume(-volumeStep)
	case "s":
		return m.nextSpeed()
	case "0", "home":
		return m.seekTo(0)
	case "x":
		m.stopSound()
		return m.leavePlayer()
	case "o":
		m.leavePlayer()
		return m.showPlaying()
	case "esc", "q":
		return m.leavePlayer()
	case "tab":
		m.playerOn = false
		return m.setFocus(onSidebar)
	}
	return nil
}
