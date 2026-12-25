package demo

import (
	"context"
	"fmt"
	"slices"
	"time"

	"tuigram/internal/chat"
)

var sharedCounts = map[chat.SharedKind]int{chat.SavedMessages: 2, chat.Photos: 130, chat.Videos: 9, chat.Files: 4,
	chat.Music: 5, chat.Links: 12, chat.Voices: 25, chat.GIFs: 3}

func (b *Backend) SharedCounts(context.Context, int64) (map[chat.SharedKind]int, error) {
	return sharedCounts, nil
}

func (b *Backend) Shared(_ context.Context, id int64, kind chat.SharedKind, before, limit int) ([]chat.Message, error) {
	var out []chat.Message
	n := sharedCounts[kind]
	if before != 0 {
		n = before - 1
	}
	for ; n > 0 && len(out) < limit; n-- {
		m := chat.Message{ID: n, ChatID: id, Sender: "Someone", SenderID: id, Date: time.Now().Add(-time.Duration(sharedCounts[kind]-n) * 30 * time.Hour)}
		key := fmt.Sprintf("shared%d-%d", kind, n)
		switch kind {
		case chat.Photos:
			m.Media, m.File = "photo", &chat.File{Kind: chat.Photo, Key: key, W: 600 + n%3*200, H: 600, HasPreview: true, Name: key + ".jpg"}
		case chat.Videos:
			m.Media, m.File = "video", &chat.File{Kind: chat.Video, Key: key, W: 800, H: 450, HasPreview: true, Duration: 10 * n, Name: key + ".mp4"}
		case chat.GIFs:
			m.Media, m.File = "GIF", gifFile(key)
		case chat.Files:
			m.Media, m.File = "file", &chat.File{Kind: chat.Document, Key: key, Name: key + ".pdf", Size: int64(n) * 700_000}
		case chat.Music:
			name := fmt.Sprintf("Album %d - Song %d.wav", (n+1)/2, n)
			m.Media, m.File = "audio 0:03", &chat.File{Kind: chat.Audio, Key: key, Duration: 3, Name: name}
		case chat.Voices:
			m.Media, m.File = "voice 0:03", &chat.File{Kind: chat.Voice, Key: key, Duration: 3, Name: key + ".wav", Wave: wave()}
		case chat.Links:
			m.Link = fmt.Sprintf("https://example.com/page/%d", n)
			m.Text = "see " + m.Link
		default:
			m.Text = fmt.Sprintf("saved note %d", n)
		}
		out = append(out, m)
	}
	return out, nil
}

func (b *Backend) CommonChats(context.Context, int64) ([]chat.Chat, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Chat
	for _, c := range b.chats {
		if c.Kind == chat.Group {
			out = append(out, c)
		}
	}
	return out, nil
}

func (b *Backend) SetContact(ctx context.Context, id int64, first, last string) error {
	b.mu.Lock()
	b.strangers[id] = false
	b.mu.Unlock()
	if last != "" {
		first += " " + last
	}
	return b.Rename(ctx, id, first)
}

func (b *Backend) DeleteContact(_ context.Context, id int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.strangers[id] = true
	return nil
}

func (b *Backend) SetBlocked(_ context.Context, id int64, blocked bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.blocked[id] = blocked
	return nil
}

func (b *Backend) ShareContact(_ context.Context, _, to int64) (chat.Message, error) {
	return b.add(chat.Message{ChatID: to, Out: true, Sender: "You", SenderID: 1, Media: "contact"}), nil
}

func (b *Backend) ClearHistory(_ context.Context, id int64, _ bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.msgs, id)
	for i := range b.chats {
		if b.chats[i].ID == id {
			b.chats[i].Preview = ""
		}
	}
	return nil
}

func (b *Backend) DeleteChat(_ context.Context, id int64, _ bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.msgs, id)
	b.chats = slices.DeleteFunc(b.chats, func(c chat.Chat) bool { return c.ID == id })
	return nil
}

func (b *Backend) Leave(ctx context.Context, id int64) error { return b.DeleteChat(ctx, id, false) }
