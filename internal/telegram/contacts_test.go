package telegram

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/video"
)

func TestDeleteChatRequests(t *testing.T) {
	left := 2 // the server works in steps
	c, asked := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch req.(type) {
		case *tg.MessagesDeleteHistoryRequest:
			left--
			return &tg.MessagesAffectedHistory{Offset: left}, nil
		case *tg.MessagesGetHistoryRequest:
			return &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 88, PeerID: &tg.PeerChannel{ChannelID: 7}}}}, nil
		}
		return &tg.Updates{}, nil
	})
	if err := c.DeleteChat(t.Context(), 5, true); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 2 {
		t.Fatalf("%d requests", len(*asked))
	}
	if r := (*asked)[0].(*tg.MessagesDeleteHistoryRequest); !r.Revoke || r.JustClear {
		t.Errorf("%+v", r)
	}

	*asked = nil
	c.ClearHistory(t.Context(), 5, false)
	if r := (*asked)[0].(*tg.MessagesDeleteHistoryRequest); r.Revoke || !r.JustClear {
		t.Errorf("%+v", r)
	}

	*asked = nil
	c.ClearHistory(t.Context(), chat.ChannelID(7), true)
	if r := (*asked)[1].(*tg.ChannelsDeleteHistoryRequest); r.ForEveryone || r.MaxID != 88 {
		t.Errorf("a group must never be wiped for everyone: %+v", r)
	}

	*asked = nil
	c.DeleteChat(t.Context(), chat.ChannelID(7), true)
	if _, ok := (*asked)[0].(*tg.ChannelsLeaveChannelRequest); !ok || len(*asked) != 1 {
		t.Errorf("%+v", *asked)
	}
}

func TestSharedCountsAndLinks(t *testing.T) {
	msg := &tg.Message{ID: 9, PeerID: &tg.PeerUser{UserID: 5}, Message: "😀 see example.com/a now",
		Entities: []tg.MessageEntityClass{&tg.MessageEntityURL{Offset: 7, Length: 13}}}
	c, _ := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesGetSearchCountersRequest:
			v := &tg.MessagesSearchCounterVector{}
			for i, f := range r.Filters {
				v.Elems = append(v.Elems, tg.MessagesSearchCounter{Filter: f, Count: i + 1})
			}
			return v, nil
		case *tg.MessagesGetSavedHistoryRequest:
			return &tg.MessagesMessagesSlice{Count: 2}, nil
		}
		return &tg.MessagesMessages{Messages: []tg.MessageClass{msg}}, nil
	})
	n, err := c.SharedCounts(t.Context(), 5)
	if err != nil || len(n) != chat.SharedKinds || n[chat.SavedMessages] != 2 {
		t.Error(n, err)
	}
	l, err := c.Shared(t.Context(), 5, chat.Links, 0, 10)
	if err != nil || len(l) != 1 || l[0].Link != "https://example.com/a" {
		t.Errorf("%+v %v", l, err)
	}
	if chat.WebAddress("javascript:alert(1)") != "" || chat.WebAddress("tg://resolve?domain=x") != "" {
		t.Error("not a web address")
	}
}

func TestVideosAreSentAsVideos(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.mp4")
	if err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:d=2", "-c:v", "mpeg4", path).Run(); err != nil {
		t.Skip("ffmpeg isn't available")
	}
	v, err := video.Probe(t.Context(), path)
	if err != nil || v != (video.Info{W: 320, H: 180, Seconds: 2, Length: 2}) {
		t.Fatalf("%+v %v", v, err)
	}
	media := inputMedia(&tg.InputFile{}, chat.Upload{Path: path, W: v.W, H: v.H, Duration: v.Seconds}, 10).(*tg.InputMediaUploadedDocument)
	for _, a := range media.Attributes {
		if a, ok := a.(*tg.DocumentAttributeVideo); ok && a.W == 320 && a.SupportsStreaming && media.MimeType == "video/mp4" {
			return
		}
	}
	t.Errorf("%+v", media)
}
