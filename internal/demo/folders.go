package demo

import (
	"context"
	"slices"

	"tuigram/internal/chat"
)

func (b *Backend) Folders(context.Context) ([]chat.Folder, error) {
	return []chat.Folder{
		{ID: 2, Name: "Friends", Pinned: []int64{11}, Include: []int64{10, chat.GroupID(9)}},
		{ID: 3, Name: "News", Channels: true, NoRead: true},
	}, nil
}

func (b *Backend) ChatsOf(_ context.Context, ids []int64) ([]chat.Chat, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Chat
	for _, c := range b.chats {
		if slices.Contains(ids, c.ID) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (b *Backend) SaveDraft(_ context.Context, chatID int64, text string, ents []chat.Entity) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.chats {
		if b.chats[i].ID == chatID {
			b.chats[i].Draft = chat.ToMarkdown(text, ents)
		}
	}
	return nil
}
