package telegram

import (
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func page() *tg.WebPage {
	return &tg.WebPage{ID: 77, URL: "https://www.example.com/a", Type: "article", Title: "A\x1b[31m title",
		Description: "First line\nsecond line", Photo: &tg.Photo{ID: 5, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: 800, H: 400}}}}
}

func TestWebPage(t *testing.T) {
	w := webPage(page(), &tg.MessageMediaWebPage{}, false, 9, 3)
	if w == nil || w.Site != "example.com" || w.Title != "A title" || w.Text != "First line\nsecond line" || w.Large {
		t.Fatalf("%+v", w)
	}
	if f := w.Photo; f == nil || f.W != 800 || f.Key != "p5" || f.Ref.(fileRef).msgID != 3 {
		t.Errorf("photo: %+v", f)
	}

	big := page()
	big.HasLargeMedia = true
	if w := webPage(big, &tg.MessageMediaWebPage{}, true, 9, 3); !w.Large || !w.Above {
		t.Error("large and above:", w)
	}
	if w := webPage(big, &tg.MessageMediaWebPage{ForceSmallMedia: true}, false, 9, 3); w.Large {
		t.Error("the sender asked for a small picture")
	}
	video := page()
	video.Type, video.Duration = "video", 754
	if w := webPage(video, &tg.MessageMediaWebPage{}, false, 9, 3); w.Duration != 754 {
		t.Error("duration:", w.Duration)
	}
	if w := webPage(&tg.WebPage{URL: "https://example.com"}, &tg.MessageMediaWebPage{}, false, 9, 3); w != nil {
		t.Error("a preview with nothing in it:", w)
	}

	// The picture is the preview's, not a file of the message.
	media := &tg.MessageMediaWebPage{Webpage: page()}
	if f := file(media, 9, 3); f != nil {
		t.Error("a file:", f)
	}
	if ref, ok := refOf(media, 9, 3); !ok || ref.photo.ID != 5 {
		t.Error("the picture can't be fetched again:", ref)
	}
}

func TestPendingWebPage(t *testing.T) {
	ready := &tg.Message{ID: 3, PeerID: &tg.PeerUser{UserID: 5}, Message: "see https://example.com/a",
		Media: &tg.MessageMediaWebPage{Webpage: page()}}
	asked := 0
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		if _, ok := req.(*tg.MessagesGetMessagesRequest); ok {
			asked++
		}
		return &tg.MessagesMessages{Messages: []tg.MessageClass{ready}}, nil
	})
	c.remember(tg.Entities{Users: map[int64]*tg.User{5: {ID: 5, AccessHash: 1, FirstName: "Hana"}}})

	waiting := *ready
	waiting.Media = &tg.MessageMediaWebPage{Webpage: &tg.WebPagePending{ID: 77, URL: "https://example.com/a"}}
	if m, _ := c.message(&waiting); m.Web != nil || len(c.waiting[77]) != 1 {
		t.Fatal("pending:", m.Web, c.waiting)
	}
	c.message(&waiting) // seen again, in another list
	if len(c.waiting[77]) != 1 {
		t.Error("noted twice")
	}

	c.webPageReady(&tg.WebPage{ID: 1}) // someone else's
	c.webPageReady(page())
	select {
	case e := <-c.events:
		edit, ok := e.(chat.EditedMessage)
		if !ok || edit.Message.Web == nil || edit.Message.Web.Title != "A title" || edit.Message.ID != 3 {
			t.Errorf("%#v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message wasn't updated")
	}
	if asked != 1 || len(c.waiting) != 0 {
		t.Error("asked", asked, "still waiting", c.waiting)
	}
}

func TestWaitingIsBounded(t *testing.T) {
	c := client(nil)
	for i := range maxWaiting * 3 {
		c.wait(int64(i), msgAt{1, i})
	}
	if len(c.waiting) > maxWaiting {
		t.Error(len(c.waiting))
	}
}

func TestRoundVideoKinds(t *testing.T) {
	doc := func(attrs ...tg.DocumentAttributeClass) *tg.Document {
		return &tg.Document{ID: 4, MimeType: "video/mp4", Size: 1000, Attributes: attrs,
			Thumbs: []tg.PhotoSizeClass{&tg.PhotoStrippedSize{Type: "i", Bytes: []byte{1, 2, 3}}}}
	}
	cases := map[string]*tg.MessageMediaDocument{
		// Only a stripped thumbnail, which used to mean no picture at all.
		"old marker": {Document: doc(&tg.DocumentAttributeVideo{RoundMessage: true, Duration: 12, W: 400, H: 400})},
		// The flag on the media, and nothing in the attributes.
		"new flag": {Round: true, Video: true, Document: doc(&tg.DocumentAttributeVideo{Duration: 12, W: 400, H: 400})},
		// Not even the size.
		"bare": {Round: true, Document: doc(&tg.DocumentAttributeFilename{FileName: "video.mp4"})},
	}
	for name, media := range cases {
		f := file(media, 5, 1)
		if f == nil || f.Kind != chat.Video || !f.Round || !f.HasPreview || f.W <= 0 || f.W != f.H || f.Container != "mp4" {
			t.Errorf("%s: %+v", name, f)
		}
		if label := mediaLabel(media); label != "video message 0:12" && !(name == "bare" && label == "video message 0:00") {
			t.Errorf("%s: %q", name, label)
		}
	}
	// No real thumbnail: no picture from the server, instead of the whole video.
	c := client(func(bin.Encoder) (bin.Encoder, error) {
		t.Error("asked the server")
		return &tg.BoolTrue{}, nil
	})
	msg := chat.Message{File: file(cases["new flag"], 5, 1)}
	if _, err := c.Image(t.Context(), msg, false); err == nil {
		t.Error("got a picture")
	}
}
