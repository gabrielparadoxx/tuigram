package telegram

import (
	"context"
	"errors"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

// Special entries in the list of sticker sets.
type (
	recentStickers struct{}
	favedStickers  struct{}
)

// StickerSets returns our recent and favorite stickers and the packs we added.
func (c *Client) StickerSets(ctx context.Context) ([]chat.StickerSet, error) {
	out := []chat.StickerSet{{Title: "recent", List: true, Ref: recentStickers{}}, {Title: "favorites", List: true, Ref: favedStickers{}}}
	sets, err := c.mySets(ctx)
	for _, s := range sets {
		out = append(out, stickerSet(s, true))
	}
	return out, err
}

func stickerSet(s tg.StickerSet, installed bool) chat.StickerSet {
	return chat.StickerSet{Title: title(s.Title), Count: s.Count, Installed: installed,
		Ref: &tg.InputStickerSetID{ID: s.ID, AccessHash: s.AccessHash}}
}

func (c *Client) mySets(ctx context.Context) ([]tg.StickerSet, error) {
	res, err := c.api.MessagesGetAllStickers(ctx, 0)
	if err != nil {
		return nil, err
	}
	var out []tg.StickerSet
	if all, ok := res.(*tg.MessagesAllStickers); ok {
		for _, s := range all.Sets {
			if !s.Archived && !s.Masks && !s.Emojis {
				out = append(out, s)
			}
		}
	}
	c.stickers.mu.Lock()
	c.stickers.mine = out
	c.stickers.listed = time.Now()
	c.stickers.mu.Unlock()
	return out, nil
}

// Stickers returns what is in a pack.
func (c *Client) Stickers(ctx context.Context, set chat.StickerSet) ([]chat.File, error) {
	switch ref := set.Ref.(type) {
	case recentStickers:
		res, err := c.api.MessagesGetRecentStickers(ctx, &tg.MessagesGetRecentStickersRequest{})
		if r, ok := res.(*tg.MessagesRecentStickers); ok {
			return files(r.Stickers), err
		}
		return nil, err
	case favedStickers:
		res, err := c.api.MessagesGetFavedStickers(ctx, 0)
		if r, ok := res.(*tg.MessagesFavedStickers); ok {
			return files(r.Stickers), err
		}
		return nil, err
	case *tg.InputStickerSetID:
		res, err := c.api.MessagesGetStickerSet(ctx, &tg.MessagesGetStickerSetRequest{Stickerset: ref})
		if r, ok := res.(*tg.MessagesStickerSet); ok {
			return files(r.Documents), err
		}
		return nil, err
	}
	return nil, errors.New("unknown sticker set")
}

// SavedGIFs returns the GIFs we saved.
func (c *Client) SavedGIFs(ctx context.Context) ([]chat.File, error) {
	res, err := c.api.MessagesGetSavedGifs(ctx, 0)
	if r, ok := res.(*tg.MessagesSavedGifs); ok {
		return files(r.Gifs), err
	}
	return nil, err
}

func files(docs []tg.DocumentClass) []chat.File {
	var out []chat.File
	for _, d := range docs {
		if f := file(&tg.MessageMediaDocument{Document: d}, 0, 0); f != nil {
			out = append(out, *f)
		}
	}
	return out
}

// Resend sends a file Telegram already has, such as a sticker.
func (c *Client) Resend(ctx context.Context, to chat.Target, f chat.File) (chat.Message, error) {
	ref, ok := f.Ref.(fileRef)
	if !ok || ref.doc == nil {
		return chat.Message{}, errors.New("this can't be sent")
	}
	res, err := c.sendMedia(ctx, to, &tg.InputMediaDocument{ID: document(ref.doc)}, "", nil)
	if expired(err) {
		if ref, err = c.refetch(ctx, ref); err == nil {
			res, err = c.sendMedia(ctx, to, &tg.InputMediaDocument{ID: document(ref.doc)}, "", nil)
		}
	}
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	guess := c.ours(to, "", nil)
	guess.Media, guess.File = documentLabel(ref.doc), &f
	return c.sent(res, guess)
}

func document(d *tg.Document) *tg.InputDocument {
	return &tg.InputDocument{ID: d.ID, AccessHash: d.AccessHash, FileReference: d.FileReference}
}

// refetchSticker renews the link to a sticker or saved GIF, which isn't part
// of a message.
func (c *Client) refetchSticker(ctx context.Context, ref fileRef) (fileRef, error) {
	if ref.doc != nil {
		var docs []tg.DocumentClass
		if set := setOf(ref.doc); set != nil {
			full, err := c.fullSet(ctx, set)
			if err != nil {
				return ref, err
			}
			docs = full.Documents
		} else if res, err := c.api.MessagesGetSavedGifs(ctx, 0); err != nil {
			return ref, err
		} else if r, ok := res.(*tg.MessagesSavedGifs); ok {
			docs = r.Gifs
		}
		for _, raw := range docs {
			if d, ok := raw.(*tg.Document); ok && d.ID == ref.doc.ID {
				ref.doc = d
				return ref, nil
			}
		}
	}
	return ref, errors.New("the file was deleted")
}

// expired reports whether a request failed because the link to a file is old.
func expired(err error) bool {
	return tgerr.Is(err, "FILE_REFERENCE_EXPIRED", "FILE_REFERENCE_INVALID", "FILE_REFERENCE_EMPTY")
}
