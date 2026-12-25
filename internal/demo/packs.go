package demo

import (
	"context"
	"slices"
	"strings"

	"tuigram/internal/chat"
)

var (
	demoEmojis = []string{"😀", "❤️", "🔥", "👍", "😂", "🚀"}
	demoSets   = []chat.StickerSet{
		{Title: "Demo pack", Count: 30, Ref: "demo"}, {Title: "Buna time", Count: 12, Ref: "buna"},
		{Title: "Terminal cats", Count: 24, Ref: "cats"}, {Title: "Gophers", Count: 40, Ref: "gophers"},
	}
)

func (b *Backend) FindStickers(ctx context.Context, q chat.StickerQuery) ([]chat.File, error) {
	var out []chat.File
	for _, s := range demoSets {
		b.mu.Lock()
		mine := b.installed[s.Title]
		b.mu.Unlock()
		if mine != q.Mine {
			continue
		}
		files, _ := b.Stickers(ctx, s)
		for _, f := range files {
			if slices.Contains(q.Emojis, f.Emoji) || strings.Contains(strings.ToLower(s.Title), strings.ToLower(q.Text)) {
				out = append(out, f)
			}
		}
	}
	return out, nil
}

func (b *Backend) FindSets(_ context.Context, query string) ([]chat.StickerSet, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.StickerSet
	for _, s := range demoSets {
		if strings.Contains(strings.ToLower(s.Title), strings.ToLower(query)) {
			s.Installed = b.installed[s.Title]
			out = append(out, s)
		}
	}
	return out, nil
}

func (b *Backend) SetOf(_ context.Context, f chat.File) (chat.StickerSet, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range demoSets {
		if strings.HasPrefix(f.Key, s.Title) {
			s.Installed = b.installed[s.Title]
			return s, nil
		}
	}
	return demoSets[0], nil
}

func (b *Backend) InstallSet(_ context.Context, set chat.StickerSet, add bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.installed[set.Title] = add
	return nil
}

func (b *Backend) KeepSticker(context.Context, chat.File, bool) error { return nil }
func (b *Backend) KeepGIF(_ context.Context, f chat.File, keep bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gifs = slices.DeleteFunc(b.savedGIFs(), func(g chat.File) bool { return g.Key == f.Key })
	if keep {
		b.gifs = slices.Insert(b.gifs, 0, f)
	}
	return nil
}
