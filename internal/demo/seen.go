package demo

import (
	"context"
	"slices"
	"time"

	"tuigram/internal/chat"
)

func (b *Backend) NextMention(_ context.Context, chatID int64, after int) (chat.Message, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, m := range b.msgs[chatID] {
		if m.Mention && m.ID > after {
			return m, true, nil
		}
	}
	return chat.Message{}, false, nil
}

func (b *Backend) ReadMentions(_ context.Context, chatID int64, ids []int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.msgs[chatID] {
		if m := &b.msgs[chatID][i]; m.Mention && slices.Contains(ids, m.ID) {
			m.Mention = false
			for j := range b.chats {
				if b.chats[j].ID == chatID {
					b.chats[j].Mentions--
				}
			}
		}
	}
	return nil
}

// sawAll makes the others see our messages.
func (b *Backend) sawAll(chatID int64, maxID int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.chats {
		if b.chats[i].ID == chatID {
			b.chats[i].ReadOutbox = maxID
		}
	}
}

func (b *Backend) Readers(_ context.Context, chatID int64, id int) ([]chat.Reader, error) {
	time.Sleep(60 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.chats, func(c chat.Chat) bool { return c.ID == chatID })
	at := slices.IndexFunc(b.msgs[chatID], func(m chat.Message) bool { return m.ID == id })
	if i < 0 || at < 0 || id > b.chats[i].ReadOutbox {
		return nil, nil
	}
	c, sent := b.chats[i], b.msgs[chatID][at].Date
	if c.Kind == chat.User {
		return []chat.Reader{{ID: c.ID, Name: c.Name, PhotoID: c.PhotoID, When: sent.Add(20 * time.Second)}}, nil
	}
	return []chat.Reader{{ID: 22, Name: "Lia", When: sent.Add(50 * time.Second)}, {ID: 21, Name: "Dawit", PhotoID: 21, When: sent.Add(30 * time.Second)},
		{ID: 20, Name: "Hana", When: sent.Add(5 * time.Second)}}, nil
}
