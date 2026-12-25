package ui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/emoji"
)

const (
	suggestRows  = 6 // with the border
	suggestDelay = 250 * time.Millisecond
)

// suggestion offers stickers when the text is nothing but an emoji.
type suggestion struct {
	emoji  string
	files  []chat.File
	cursor int // -1 while the text field has the keys
	closed bool
}

type (
	suggestTickMsg struct{ view *suggestion }
	suggestedMsg   struct {
		view  *suggestion
		files []chat.File
	}
)

// suggest keeps the suggestions in step with the text. It runs after every
// update.
func (m *Model) suggest() tea.Cmd {
	text := strings.TrimSpace(m.composer.Value())
	if m.conv.chat == nil || m.secretHere() || !m.conv.chat.CanSend || m.editing != 0 || !emoji.Is(text) {
		m.hint = nil
		return nil
	}
	if _, ok := m.attached(); ok {
		m.hint = nil
		return nil
	}
	if m.hint != nil && m.hint.emoji == text {
		return nil
	}
	s := &suggestion{emoji: text, cursor: -1}
	m.hint = s
	return tea.Tick(suggestDelay, func(time.Time) tea.Msg { return suggestTickMsg{s} })
}

func (m *Model) findSuggestions(s *suggestion) tea.Cmd {
	if s != m.hint {
		return nil // the text has changed since
	}
	return tea.Batch(m.searchStickers(s.emoji, func(files []chat.File, _ error) tea.Msg { return suggestedMsg{s, files} })...)
}

// searchStickers looks for stickers in our packs and in all of Telegram.
func (m *Model) searchStickers(text string, got func([]chat.File, error) tea.Msg) []tea.Cmd {
	q := chat.StickerQuery{Text: text}
	if emoji.Is(text) {
		q.Emojis = []string{text}
	} else {
		for _, e := range emoji.Search(text) {
			if q.Emojis = append(q.Emojis, e.Text); len(q.Emojis) == 30 {
				break
			}
		}
	}
	find := func(mine bool) tea.Cmd {
		q := q
		q.Mine = mine
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			return got(m.backend.FindStickers(ctx, q))
		}
	}
	return []tea.Cmd{find(true), find(false)}
}

// merge adds files which aren't in the list yet.
func merge(list, more []chat.File) []chat.File {
	seen := map[string]bool{}
	for _, f := range list {
		seen[f.Key] = true
	}
	for _, f := range more {
		if !seen[f.Key] {
			seen[f.Key] = true
			list = append(list, f)
		}
	}
	return list
}

// suggestHeight is 0 unless there is something to show and room for it.
func (m *Model) suggestHeight() int {
	if h := m.assistHeight(); h > 0 {
		return h
	}
	s := m.hint
	if s == nil || s.closed || len(s.files) == 0 || m.record != nil || m.focus == onPath {
		return 0
	}
	need := suggestRows + 1 + 2 + m.inputRows() + 3
	if m.pick != nil {
		need += 8
	}
	if m.bodyHeight()+1 < need {
		return 0
	}
	return suggestRows
}

func (m *Model) suggestGrid() grid {
	s := m.hint
	g := grid{files: s.files, x: m.sidebarWidth() + 2, y: m.conv.height + 3 + m.pickerHeight(), w: 10, h: suggestRows - 2,
		rows: 1, cursor: s.cursor, clip: m.inner()}
	g.cols = max(1, m.conv.width/g.w)
	g.top = scrolled(0, max(0, s.cursor), g.cols, 1)
	g.click = func(i int) tea.Cmd {
		f := s.files[i]
		m.hint = nil
		m.composer.Reset()
		return tea.Batch(m.setFocus(onComposer), m.sendSticker(f))
	}
	g.rightClick = func(i int) tea.Cmd { return m.stickerMenu(s.files[i], func() tea.Cmd { return g.click(i) }) }
	return g
}

func (m *Model) suggestBox(width int) []string {
	if m.assistHeight() > 0 {
		return m.assistBox(width)
	}
	status := tr("↑: pick one")
	if m.hint.cursor >= 0 {
		status = tr("enter: send · esc: back")
	}
	return box(m.suggestGrid().lines(m), trf("stickers for %s", m.hint.emoji), status, width, suggestRows, cLine)
}

// keySuggest handles keys for the suggestions, and reports whether it did.
func (m *Model) keySuggest(k tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.assistHeight() > 0 {
		return m.keyAssist(k)
	}
	if m.suggestHeight() == 0 {
		return nil, false
	}
	s := m.hint
	if s.cursor < 0 {
		switch k.String() {
		case "up":
			s.cursor = 0
			return nil, true
		case "esc":
			s.closed = true
			return nil, true
		}
		return nil, false
	}
	g := m.suggestGrid()
	move := func(by int) { s.cursor = min(max(0, s.cursor+by), len(s.files)-1) }
	switch k.String() {
	case "left":
		move(-1)
	case "right", "tab":
		move(1)
	case "up":
		if s.cursor < g.cols {
			s.cursor = -1
		} else {
			move(-g.cols)
		}
	case "down":
		if s.cursor+g.cols >= len(s.files) {
			s.cursor = -1
		} else {
			move(g.cols)
		}
	case "enter":
		return g.click(s.cursor), true
	case "esc":
		s.cursor = -1
	default: // typing goes on
		s.cursor = -1
		return nil, false
	}
	return nil, true
}
