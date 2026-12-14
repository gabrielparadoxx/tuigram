package demo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"tuigram/internal/chat"
	"tuigram/internal/photo"
)

// portrait is a profile photo, drawn or chosen while the demo runs.
type portrait struct {
	id  int64
	jpg []byte // nil for a drawn one
}

func portraitOf(chatID, id int64, jpg []byte) chat.Message {
	return chat.Message{ChatID: chatID, Date: time.Now().Add(-time.Duration(1000-id) * time.Hour), Media: "photo", File: &chat.File{
		Kind: chat.Photo, Key: fmt.Sprint("portrait", id), W: 320, H: 320, HasPreview: true,
		Name: fmt.Sprintf("photo_%d.jpg", id), Ref: portrait{id, jpg}}}
}

func albums() map[int64][]chat.Message {
	out := map[int64][]chat.Message{}
	next := int64(1)
	for _, a := range []struct {
		chat int64
		n    int
	}{{1, 3}, {10, 5}, {11, 1}, {chat.ChannelID(7), 2}} {
		for range a.n {
			out[a.chat] = append(out[a.chat], portraitOf(a.chat, next, nil))
			next++
		}
	}
	return out
}

func photoID(m chat.Message) int64 {
	if m.File == nil {
		return 0
	}
	p, _ := m.File.Ref.(portrait)
	return p.id
}

func (b *Backend) portrait(id int64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, list := range b.photos {
		for _, m := range list {
			if p := m.File.Ref.(portrait); p.id == id && p.jpg != nil {
				return p.jpg, nil
			}
		}
	}
	return picture(320, 320, float64(id)), nil
}

func (b *Backend) Self() int64 { return 1 }

func (b *Backend) ProfilePhotos(_ context.Context, id int64) ([]chat.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.photos[id]), nil
}

// album changes the photos of a chat.
func (b *Backend) album(id int64, change func([]chat.Message) []chat.Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.photos[id] = change(slices.Clone(b.photos[id]))
	for i := range b.chats {
		if b.chats[i].ID == id {
			b.chats[i].PhotoID = 0
			if l := b.photos[id]; len(l) > 0 {
				b.chats[i].PhotoID = photoID(l[0])
			}
		}
	}
}

func (b *Backend) SetPhoto(_ context.Context, id int64, path string) error {
	jpg, err := photo.Square(path)
	if err != nil {
		return err
	}
	b.album(id, func(l []chat.Message) []chat.Message {
		b.nextID++
		return slices.Insert(l, 0, portraitOf(id, int64(1000+b.nextID), jpg))
	})
	return nil
}

func (b *Backend) RemovePhoto(_ context.Context, id int64) error {
	b.album(id, func([]chat.Message) []chat.Message { return nil })
	return nil
}

func (b *Backend) UsePhoto(ctx context.Context, m chat.Message) error {
	b.album(1, func(l []chat.Message) []chat.Message {
		l = slices.DeleteFunc(l, func(x chat.Message) bool { return photoID(x) == photoID(m) })
		return slices.Insert(l, 0, m)
	})
	return nil
}

func (b *Backend) DeletePhoto(_ context.Context, m chat.Message) error {
	b.album(1, func(l []chat.Message) []chat.Message {
		return slices.DeleteFunc(l, func(x chat.Message) bool { return photoID(x) == photoID(m) })
	})
	return nil
}

func (b *Backend) edit(f func(*chat.Profile)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	f(&b.me)
	return nil
}

func (b *Backend) SetName(_ context.Context, first, last string) error {
	return b.edit(func(p *chat.Profile) { p.First, p.Last = first, last })
}

func (b *Backend) SetBio(_ context.Context, bio string) error {
	return b.edit(func(p *chat.Profile) { p.Bio = bio })
}

func (b *Backend) SetUsername(_ context.Context, name string) error {
	if name != "" && len(name) < 5 {
		return errors.New("a username needs at least 5 letters")
	}
	return b.edit(func(p *chat.Profile) { p.Username = name })
}

func (b *Backend) SetBirthday(_ context.Context, day, month, year int) error {
	return b.edit(func(p *chat.Profile) {
		p.Birthday = ""
		if day != 0 {
			p.Birthday = fmt.Sprintf("%d %s", day, time.Month(month))
		}
		if year != 0 {
			p.Birthday += fmt.Sprint(" ", year)
		}
	})
}
