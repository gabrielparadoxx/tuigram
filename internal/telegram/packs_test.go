package telegram

import (
	"sync/atomic"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

func sticker(id int64, emoji, ref string) *tg.Document {
	return &tg.Document{ID: id, AccessHash: id, FileReference: []byte(ref), MimeType: "image/webp", Attributes: []tg.DocumentAttributeClass{
		&tg.DocumentAttributeSticker{Alt: emoji, Stickerset: &tg.InputStickerSetID{ID: 3, AccessHash: 33}},
		&tg.DocumentAttributeImageSize{W: 512, H: 512}}}
}

func TestFindMyStickers(t *testing.T) {
	var loads atomic.Int32
	hash := 1
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch req.(type) {
		case *tg.MessagesGetAllStickersRequest:
			return &tg.MessagesAllStickers{Sets: []tg.StickerSet{
				{ID: 3, AccessHash: 33, Title: "Cats", Hash: hash}, {ID: 4, Title: "Custom emojis", Emojis: true}}}, nil
		case *tg.MessagesUninstallStickerSetRequest:
			return &tg.BoolTrue{}, nil
		case *tg.MessagesGetStickerSetRequest:
			loads.Add(1)
			return &tg.MessagesStickerSet{Set: tg.StickerSet{ID: 3, Title: "Cats"},
				Packs:     []tg.StickerPack{{Emoticon: "❤", Documents: []int64{1, 2}}, {Emoticon: "👍", Documents: []int64{2}}},
				Keywords:  []tg.StickerKeyword{{DocumentID: 1, Keyword: []string{"Cuddle"}}},
				Documents: []tg.DocumentClass{sticker(1, "❤", "a"), sticker(2, "❤", "a")}}, nil
		}
		return &tg.Updates{}, nil
	})
	find := func(text string, emojis ...string) int {
		t.Helper()
		l, err := c.FindStickers(t.Context(), chat.StickerQuery{Text: text, Emojis: emojis, Mine: true})
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	for _, x := range []struct {
		got, want int
	}{{find("❤️", "❤️"), 2}, {find("👍🏽", "👍🏽"), 1}, {find("cudd"), 1}, {find("cat"), 2}, {find("dog"), 0}} {
		if x.got != x.want {
			t.Errorf("found %d, want %d", x.got, x.want)
		}
	}
	if n := loads.Load(); n != 1 {
		t.Errorf("loaded the pack %d times", n)
	}
	// Changing packs looks at the list again, and reloads what changed.
	hash = 2
	if err := c.InstallSet(t.Context(), chat.StickerSet{Ref: &tg.InputStickerSetID{ID: 9}}, false); err != nil {
		t.Fatal(err)
	}
	if find("cat"); loads.Load() != 2 {
		t.Errorf("loaded %d times after a change", loads.Load())
	}
}

func TestExpiredStickerIsRenewed(t *testing.T) {
	sent := 0
	c, _ := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesSendMediaRequest:
			sent++
			if string(r.Media.(*tg.InputMediaDocument).ID.(*tg.InputDocument).FileReference) != "new" {
				return nil, tgerr.New(400, "FILE_REFERENCE_EXPIRED")
			}
			return &tg.UpdateShortSentMessage{ID: 70}, nil
		case *tg.MessagesGetStickerSetRequest:
			return &tg.MessagesStickerSet{Documents: []tg.DocumentClass{sticker(1, "❤", "new")}}, nil
		}
		return &tg.Updates{}, nil
	})
	m, err := c.Resend(t.Context(), chat.Target{Chat: 5}, files([]tg.DocumentClass{sticker(1, "❤", "old")})[0])
	if err != nil || m.ID != 70 || sent != 2 {
		t.Errorf("%+v %v, sent %d", m, err, sent)
	}
}
