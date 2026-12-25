package ui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

const (
	// draftPause without typing is when a draft goes to Telegram.
	draftPause = 3 * time.Second
	// lastDrafts is how long quitting waits for that.
	lastDrafts = 3 * time.Second
)

// draftSpot is a topic of a chat. Drafts there stay here.
type draftSpot struct {
	chat  int64
	topic int
}

type written struct {
	chat int64
	text string
}

// draftSync knows what Telegram has. One draft is saved at a time, so that an
// older text never replaces a newer one.
type draftSync struct {
	saved  map[int64]string // what the server has, as far as we know
	listed map[int64]bool   // chats whose draft at the start was seen
	queue  map[int64]string
	busy   bool
	last   written // what a tick is waiting for
}

func newDraftSync() draftSync {
	return draftSync{saved: map[int64]string{}, listed: map[int64]bool{}, queue: map[int64]string{}}
}

type (
	draftTickMsg  written
	draftSavedMsg struct {
		written
		before string
		err    error
	}
)

// keepDraft remembers what was written in a chat or topic we leave.
func (m *Model) keepDraft(chatID int64, topic int, text string) {
	if topic != 0 {
		m.topicDrafts[draftSpot{chatID, topic}] = text
		return
	}
	m.drafts[chatID] = text
}

func (m *Model) draftOf(chatID int64, topic int) string {
	if topic != 0 {
		return m.topicDrafts[draftSpot{chatID, topic}]
	}
	return m.drafts[chatID]
}

// writingIn reports whether the text field has the draft of a chat.
func (m *Model) writingIn(chatID int64) bool {
	return m.conv.chat != nil && m.conv.chat.ID == chatID && m.conv.topic == 0
}

func (m *Model) draftNow(chatID int64) string {
	switch {
	case !m.writingIn(chatID):
		return m.drafts[chatID]
	case m.editing != 0:
		return m.beforeEdit
	}
	return m.composer.Value()
}

// gotDraft takes over a draft from another device, unless we wrote something
// else here since.
func (m *Model) gotDraft(chatID int64, text string) {
	if m.opts.Settings.LocalDrafts || chat.IsSecret(chatID) {
		return
	}
	m.sync.listed[chatID] = true
	mine := m.draftNow(chatID)
	if _, waiting := m.sync.queue[chatID]; waiting || mine != m.sync.saved[chatID] {
		m.sync.saved[chatID] = text
		return
	}
	switch {
	case !m.writingIn(chatID):
		m.drafts[chatID] = text
	case m.editing != 0:
		m.beforeEdit = text
	default:
		m.composer.SetValue(text)
		m.composer.MoveToEnd()
		text = m.composer.Value() // it may have cleaned it
	}
	m.sync.saved[chatID] = text
}

// firstDrafts reads those in the list, once for each chat. Later ones come as
// news: the list also has our own back, a little changed by the server.
func (m *Model) firstDrafts(chats []chat.Chat) {
	for _, c := range chats {
		if !m.sync.listed[c.ID] {
			m.gotDraft(c.ID, c.Draft)
		}
	}
}

// unsaved reports whether Telegram should get what is written in a chat.
func (m *Model) unsaved(chatID int64) (string, bool) {
	c := m.chat(chatID)
	if m.opts.Settings.LocalDrafts || c == nil || !c.CanSend || c.Outside || c.Secret != nil || m.aside[chatID] {
		return "", false
	}
	text := m.draftNow(chatID)
	if c.Kind == chat.Bot && text == "/start" { // we wrote that
		return "", false
	}
	return text, text != m.sync.saved[chatID]
}

// watchDraft saves the text once nothing was typed for a moment, and at once
// when it was sent or deleted.
func (m *Model) watchDraft() tea.Cmd {
	c := m.conv.chat
	if c == nil || m.conv.topic != 0 || m.editing != 0 {
		return nil
	}
	text, ok := m.unsaved(c.ID)
	now := written{c.ID, text}
	if !ok {
		m.sync.last = written{}
		return nil
	}
	if now == m.sync.last {
		return nil
	}
	m.sync.last = now
	if text == "" {
		return m.saveDraft(c.ID)
	}
	return tea.Tick(draftPause, func(time.Time) tea.Msg { return draftTickMsg(now) })
}

func (m *Model) draftTick(msg draftTickMsg) tea.Cmd {
	if m.draftNow(msg.chat) != msg.text {
		return nil // still typing
	}
	return m.saveDraft(msg.chat)
}

func (m *Model) saveDraft(chatID int64) tea.Cmd {
	text, ok := m.unsaved(chatID)
	if !ok {
		return nil
	}
	m.sync.queue[chatID] = text
	return m.nextDraft()
}

func (m *Model) nextDraft() tea.Cmd {
	if m.sync.busy {
		return nil
	}
	for id, text := range m.sync.queue {
		delete(m.sync.queue, id)
		m.sync.busy = true
		before := m.sync.saved[id]
		m.sync.saved[id] = text
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			return draftSavedMsg{written{id, text}, before, m.putDraft(ctx, id, text)}
		}
	}
	return nil
}

func (m *Model) putDraft(ctx context.Context, chatID int64, typed string) error {
	text, ents := chat.ParseMarkdown(chat.Clean(typed))
	if strings.TrimSpace(text) == "" {
		text, ents = "", nil
	}
	return m.backend.SaveDraft(ctx, chatID, text, ents)
}

// draftSaved goes on with the next one. A failed one stays here, and is tried
// again after the next change, when leaving the chat or when quitting.
func (m *Model) draftSaved(msg draftSavedMsg) tea.Cmd {
	m.sync.busy = false
	if msg.err != nil && m.sync.saved[msg.chat] == msg.text {
		m.sync.saved[msg.chat] = msg.before
	}
	return m.nextDraft()
}

// leave quits, after saving the drafts Telegram doesn't have yet.
func (m *Model) leave() tea.Cmd {
	var left []written
	for _, c := range m.chats {
		if text, ok := m.unsaved(c.ID); ok {
			left = append(left, written{c.ID, text})
		}
	}
	if len(left) == 0 {
		return tea.Quit
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, lastDrafts)
		defer cancel()
		for _, d := range left {
			if m.putDraft(ctx, d.chat, d.text) != nil && ctx.Err() != nil {
				break
			}
		}
		return tea.Quit()
	}
}
