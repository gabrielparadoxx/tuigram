package telegram

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/emoji"
)

const (
	// listAge is how long the list of our packs is trusted. Packs can also be
	// added on other devices.
	listAge    = 10 * time.Minute
	setLoaders = 4
	maxFound   = 120
)

// stickerIndex has the content of our packs, to search in them. Telegram
// leaves that search to the apps. It's filled when first needed.
type stickerIndex struct {
	loading sync.Mutex // held while filling it

	mu     sync.Mutex
	mine   []tg.StickerSet
	listed time.Time
	sets   map[int64]indexedSet
}

type indexedSet struct {
	hash  int
	files []indexedSticker
}

type indexedSticker struct {
	file   chat.File
	emojis []string
	words  []string
}

func (c *Client) fullSet(ctx context.Context, set tg.InputStickerSetClass) (*tg.MessagesStickerSet, error) {
	res, err := c.api.MessagesGetStickerSet(ctx, &tg.MessagesGetStickerSetRequest{Stickerset: set})
	if err != nil {
		return nil, friendly(err)
	}
	full, ok := res.(*tg.MessagesStickerSet)
	if !ok {
		return nil, errors.New("this sticker pack is empty")
	}
	return full, nil
}

func index(full *tg.MessagesStickerSet) indexedSet {
	out := indexedSet{hash: full.Set.Hash}
	emojis, words := map[int64][]string{}, map[int64][]string{}
	for _, p := range full.Packs {
		for _, id := range p.Documents {
			emojis[id] = append(emojis[id], emoji.Base(p.Emoticon))
		}
	}
	for _, k := range full.Keywords {
		for _, w := range k.Keyword {
			words[k.DocumentID] = append(words[k.DocumentID], strings.ToLower(w))
		}
	}
	for _, raw := range full.Documents {
		if f := files([]tg.DocumentClass{raw}); len(f) == 1 {
			id := raw.GetID()
			out.files = append(out.files, indexedSticker{f[0], emojis[id], words[id]})
		}
	}
	return out
}

// fillIndex loads the packs which are new or changed. If time runs out, the
// next search continues.
func (c *Client) fillIndex(ctx context.Context) error {
	x := &c.stickers
	x.loading.Lock()
	defer x.loading.Unlock()
	x.mu.Lock()
	mine, old := x.mine, time.Since(x.listed) > listAge
	x.mu.Unlock()
	if old {
		var err error
		if mine, err = c.mySets(ctx); err != nil {
			return err
		}
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, setLoaders)
	for _, s := range mine {
		x.mu.Lock()
		have, ok := x.sets[s.ID]
		x.mu.Unlock()
		if ok && have.hash == s.Hash {
			continue
		}
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			full, err := c.fullSet(ctx, &tg.InputStickerSetID{ID: s.ID, AccessHash: s.AccessHash})
			if err != nil {
				return // one missing pack shouldn't break the search
			}
			set := index(full)
			set.hash = s.Hash
			x.mu.Lock()
			defer x.mu.Unlock()
			if x.sets == nil {
				x.sets = map[int64]indexedSet{}
			}
			x.sets[s.ID] = set
		})
	}
	wg.Wait()
	return nil
}

// FindStickers searches for single stickers.
func (c *Client) FindStickers(ctx context.Context, q chat.StickerQuery) ([]chat.File, error) {
	if !q.Mine {
		return c.findAnywhere(ctx, q)
	}
	err := c.fillIndex(ctx)
	text := strings.ToLower(strings.TrimSpace(q.Text))
	wanted := map[string]bool{}
	for _, e := range q.Emojis {
		wanted[emoji.Base(e)] = true
	}

	x := &c.stickers
	x.mu.Lock()
	defer x.mu.Unlock()
	var byEmoji, byPack []chat.File
	for _, s := range x.mine {
		pack := text != "" && strings.Contains(strings.ToLower(s.Title), text)
		for _, st := range x.sets[s.ID].files {
			switch {
			case slices.ContainsFunc(st.emojis, func(e string) bool { return wanted[e] }),
				text != "" && slices.ContainsFunc(st.words, func(w string) bool { return strings.HasPrefix(w, text) }):
				byEmoji = append(byEmoji, st.file)
			case pack:
				byPack = append(byPack, st.file)
			}
		}
	}
	out := append(byEmoji, byPack...)
	if len(out) > 0 {
		err = nil
	}
	return out[:min(len(out), maxFound)], err
}

func (c *Client) findAnywhere(ctx context.Context, q chat.StickerQuery) ([]chat.File, error) {
	if len(q.Emojis) == 1 && emoji.Base(q.Text) == emoji.Base(q.Emojis[0]) {
		res, err := c.api.MessagesGetStickers(ctx, &tg.MessagesGetStickersRequest{Emoticon: q.Emojis[0]})
		if err != nil {
			return nil, friendly(err)
		}
		if r, ok := res.(*tg.MessagesStickers); ok {
			found := files(r.Stickers)
			return found[:min(len(found), maxFound)], nil
		}
		return nil, nil
	}
	res, err := c.api.MessagesSearchStickers(ctx, &tg.MessagesSearchStickersRequest{
		Q: q.Text, Emoticon: strings.Join(q.Emojis[:min(len(q.Emojis), 8)], " "), LangCode: []string{"en"}, Limit: 60,
	})
	if err != nil {
		return nil, friendly(err)
	}
	if r, ok := res.(*tg.MessagesFoundStickers); ok {
		return files(r.Stickers), nil
	}
	return nil, nil
}

// FindSets searches for packs. Without a query it returns trending ones.
func (c *Client) FindSets(ctx context.Context, query string) ([]chat.StickerSet, error) {
	var found []tg.StickerSetCoveredClass
	if query == "" {
		res, err := c.api.MessagesGetFeaturedStickers(ctx, 0)
		if err != nil {
			return nil, friendly(err)
		}
		if r, ok := res.(*tg.MessagesFeaturedStickers); ok {
			found = r.Sets
		}
	} else {
		res, err := c.api.MessagesSearchStickerSets(ctx, &tg.MessagesSearchStickerSetsRequest{Q: query})
		if err != nil {
			return nil, friendly(err)
		}
		if r, ok := res.(*tg.MessagesFoundStickerSets); ok {
			found = r.Sets
		}
	}
	var out []chat.StickerSet
	for _, raw := range found {
		if s := raw.GetSet(); !s.Masks && !s.Emojis {
			out = append(out, stickerSet(s, s.InstalledDate != 0 && !s.Archived))
		}
	}
	return out, nil
}

// setOf returns the pack of a sticker, nil if it has none.
func setOf(d *tg.Document) tg.InputStickerSetClass {
	for _, raw := range d.Attributes {
		if a, ok := raw.(*tg.DocumentAttributeSticker); ok {
			switch a.Stickerset.(type) {
			case *tg.InputStickerSetID, *tg.InputStickerSetShortName:
				return a.Stickerset
			}
		}
	}
	return nil
}

// SetOf returns the pack a sticker is from.
func (c *Client) SetOf(ctx context.Context, f chat.File) (chat.StickerSet, error) {
	ref, _ := f.Ref.(fileRef)
	if ref.doc == nil || setOf(ref.doc) == nil {
		return chat.StickerSet{}, errors.New("this sticker isn't from a pack")
	}
	full, err := c.fullSet(ctx, setOf(ref.doc))
	if err != nil {
		return chat.StickerSet{}, err
	}
	return stickerSet(full.Set, full.Set.InstalledDate != 0 && !full.Set.Archived), nil
}

// InstallSet adds a pack, or removes it.
func (c *Client) InstallSet(ctx context.Context, set chat.StickerSet, add bool) error {
	in, ok := set.Ref.(*tg.InputStickerSetID)
	if !ok {
		return errors.New("this isn't a sticker pack")
	}
	var err error
	if add {
		_, err = c.api.MessagesInstallStickerSet(ctx, &tg.MessagesInstallStickerSetRequest{Stickerset: in})
	} else {
		_, err = c.api.MessagesUninstallStickerSet(ctx, in)
	}
	if err != nil {
		return friendly(err)
	}
	c.stickers.mu.Lock()
	c.stickers.listed = time.Time{}
	c.stickers.mu.Unlock()
	return nil
}

// KeepSticker adds a sticker to the favorites, or removes it.
func (c *Client) KeepSticker(ctx context.Context, f chat.File, keep bool) error {
	return c.keep(ctx, f, func(d *tg.InputDocument) error {
		_, err := c.api.MessagesFaveSticker(ctx, &tg.MessagesFaveStickerRequest{ID: d, Unfave: !keep})
		return err
	})
}

// KeepGIF adds a GIF to the saved ones, or removes it.
func (c *Client) KeepGIF(ctx context.Context, f chat.File, keep bool) error {
	return c.keep(ctx, f, func(d *tg.InputDocument) error {
		_, err := c.api.MessagesSaveGif(ctx, &tg.MessagesSaveGifRequest{ID: d, Unsave: !keep})
		return err
	})
}

func (c *Client) keep(ctx context.Context, f chat.File, do func(*tg.InputDocument) error) error {
	ref, _ := f.Ref.(fileRef)
	if ref.doc == nil {
		return errors.New("this file isn't available")
	}
	err := do(document(ref.doc))
	if expired(err) {
		if ref, err = c.refetch(ctx, ref); err == nil {
			err = do(document(ref.doc))
		}
	}
	return friendly(err)
}
