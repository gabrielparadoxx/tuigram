package demo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color/palette"
	"image/gif"
	"math"
	"slices"
	"strings"
	"time"

	"tuigram/internal/chat"
)

func gifFile(key string) *chat.File {
	return &chat.File{Kind: chat.Video, Key: key, W: 160, H: 100, HasPreview: true, Motion: "gif", Name: "demo.gif"}
}

func animation() []byte {
	const w, h, n = 160, 100, 20
	var g gif.GIF
	for i := range n {
		img := image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9)
		at := 20 + 120*(0.5+0.5*math.Sin(2*math.Pi*float64(i)/n))
		for y := range h {
			for x := range w {
				c := uint8(40 + y/4)
				if math.Hypot(float64(x)-at, float64(y)-50) < 16 {
					c = 250
				}
				img.SetColorIndex(x, y, c)
			}
		}
		g.Image, g.Delay = append(g.Image, img), append(g.Delay, 10)
	}
	var b bytes.Buffer
	gif.EncodeAll(&b, &g)
	return b.Bytes()
}

func people() []chat.Member {
	out := []chat.Member{
		{ID: 1, Name: "You", Role: chat.Owner, Title: "founder", Self: true, Online: true, Status: "online"},
		{ID: 20, Name: "Hana", Username: "hana", Role: chat.Admin, Title: "moderator", Rights: chat.UsualRights, CanEdit: true, Online: true, Status: "online"},
		{ID: 21, Name: "Dawit", Username: "dawit", Role: chat.Admin, Rights: chat.DeleteMessages, CanEdit: true, Status: "last seen recently"},
		{ID: 22, Name: "Lia", Status: "last seen at 11:20"},
	}
	for i := range 160 {
		out = append(out, chat.Member{ID: int64(100 + i), Name: fmt.Sprintf("Member %d", i+1), Status: "last seen recently"})
	}
	return out
}

func (b *Backend) Members(_ context.Context, _ int64, filter chat.MemberFilter, query string, offset int) ([]chat.Member, int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Member
	for _, m := range b.members {
		ok := m.Role != chat.Banned
		switch filter {
		case chat.Admins:
			ok = m.Role == chat.Admin || m.Role == chat.Owner
		case chat.MutedMembers:
			ok = m.Role == chat.Muted
		case chat.BannedMembers:
			ok = m.Role == chat.Banned
		}
		if ok && strings.Contains(strings.ToLower(m.Name), strings.ToLower(query)) {
			out = append(out, m)
		}
	}
	total := len(out)
	return slices.Clone(out[min(offset, total):min(offset+100, total)]), total, nil
}

func (b *Backend) change(id int64, f func(*chat.Member)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.members {
		if b.members[i].ID == id {
			f(&b.members[i])
			return nil
		}
	}
	return errors.New("they aren't in this group")
}

func (b *Backend) SetAdmin(_ context.Context, _ int64, who chat.Member, rights chat.Right, title string) error {
	return b.change(who.ID, func(m *chat.Member) {
		m.Role, m.Rights, m.Title, m.CanEdit = chat.Admin, rights, title, true
		if rights == 0 {
			m.Role = chat.Regular
		}
	})
}

func (b *Backend) SetTitle(_ context.Context, _ int64, who chat.Member, title string) error {
	return b.change(who.ID, func(m *chat.Member) { m.Title = title })
}

func (b *Backend) Restrict(_ context.Context, _ int64, id int64, what chat.Restriction, _ time.Time) error {
	if what == chat.Kick {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.members = slices.DeleteFunc(b.members, func(m chat.Member) bool { return m.ID == id })
		return nil
	}
	return b.change(id, func(m *chat.Member) {
		m.Role = map[chat.Restriction]chat.Role{chat.Lift: chat.Regular, chat.Mute: chat.Muted, chat.Ban: chat.Banned}[what]
	})
}

func (b *Backend) InviteLink(context.Context, int64) (string, error) {
	return "https://t.me/+demo", nil
}
func (b *Backend) SetAbout(context.Context, int64, string) error { return nil }
func (b *Backend) SetSlowMode(context.Context, int64, int) error { return nil }

func (b *Backend) Rename(_ context.Context, id int64, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.chats {
		if b.chats[i].ID == id {
			b.chats[i].Name = name
		}
	}
	return nil
}

func (b *Backend) Edit(_ context.Context, id int64, msg int, text string, ents []chat.Entity) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.msgs[id] {
		if m := &b.msgs[id][i]; m.ID == msg {
			m.Text, m.Entities, m.Edited = text, ents, true
			return nil
		}
	}
	return errors.New("no such message")
}

func (b *Backend) Delete(_ context.Context, id int64, ids []int, _ bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.msgs[id] = slices.DeleteFunc(b.msgs[id], func(m chat.Message) bool { return slices.Contains(ids, m.ID) })
	return nil
}

func (b *Backend) Pin(_ context.Context, chatID int64, id int, pin bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.msgs[chatID] {
		if m := &b.msgs[chatID][i]; m.ID == id {
			m.Pinned = pin
		}
	}
	return nil
}

func (b *Backend) Pinned(_ context.Context, chatID int64, topic, limit int) ([]chat.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Message
	for _, m := range slices.Backward(b.msgs[chatID]) {
		if m.Pinned && (topic == 0 || m.Topic == topic) && len(out) < limit {
			out = append(out, m)
		}
	}
	return out, nil
}

func (b *Backend) StickerSets(context.Context) ([]chat.StickerSet, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []chat.StickerSet{{Title: "recent", List: true, Ref: "recent"}}
	for _, s := range demoSets {
		if s.Installed = b.installed[s.Title]; s.Installed {
			out = append(out, s)
		}
	}
	return out, nil
}

func (b *Backend) Stickers(_ context.Context, set chat.StickerSet) ([]chat.File, error) {
	var out []chat.File
	for i := range max(5, set.Count) {
		out = append(out, chat.File{Kind: chat.Sticker, Key: fmt.Sprint(set.Title, i), W: 512, H: 512, HasPreview: true, Emoji: demoEmojis[i%len(demoEmojis)]})
	}
	return out, nil
}

func (b *Backend) SavedGIFs(context.Context) ([]chat.File, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.savedGIFs(), nil
}

// savedGIFs needs the lock.
func (b *Backend) savedGIFs() []chat.File {
	if b.gifs == nil {
		b.gifs = []chat.File{*gifFile("g2"), *gifFile("g3")}
	}
	return slices.Clone(b.gifs)
}

func (b *Backend) Resend(_ context.Context, to chat.Target, f chat.File) (chat.Message, error) {
	return b.put(to, chat.Message{Media: "sticker", File: &f}), nil
}
