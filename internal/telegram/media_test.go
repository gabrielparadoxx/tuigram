package telegram

import (
	"testing"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func TestPick(t *testing.T) {
	sizes := []tg.PhotoSizeClass{
		&tg.PhotoStrippedSize{Type: "i"},
		&tg.PhotoSize{Type: "m", W: 320, H: 200},
		&tg.PhotoSizeProgressive{Type: "y", W: 1280, H: 800},
		&tg.PhotoSize{Type: "x", W: 800, H: 500},
	}
	if s, ok := pick(sizes, 600); !ok || s.kind != "x" {
		t.Error("preview:", s)
	}
	if s, _ := pick(sizes, 0); s.kind != "y" {
		t.Error("large:", s)
	}
	if s, _ := pick(sizes[:2], 600); s.kind != "m" {
		t.Error("only small:", s)
	}
	if _, ok := pick(nil, 600); ok {
		t.Error("picked from nothing")
	}
}

func TestVoiceFile(t *testing.T) {
	m := &tg.MessageMediaDocument{Document: &tg.Document{ID: 9, MimeType: "audio/ogg", Attributes: []tg.DocumentAttributeClass{
		// Samples 31, 0, 31, 0, ... in groups of five bits.
		&tg.DocumentAttributeAudio{Voice: true, Duration: 7, Waveform: []byte{0x1f, 0x7c, 0xf0, 0xc1, 0x07}},
	}}}
	f := file(m, 5, 1)
	if f.Kind != chat.Voice || f.Duration != 7 || len(f.Wave) != 8 || f.Wave[0] != 31 || f.Wave[1] != 0 || f.Wave[2] != 31 {
		t.Errorf("%+v", f)
	}
}

func TestUploadKinds(t *testing.T) {
	for _, up := range []chat.Upload{{Path: "a.jpg"}, {Path: "a.mp3"}, {Path: "a"}, {Path: "v.ogg", Voice: true, Duration: 3}} {
		media := inputMedia(&tg.InputFile{ID: 1, Parts: 1, Name: "a"}, up, 10)
		_, photo := media.(*tg.InputMediaUploadedPhoto)
		if photo != (up.Path == "a.jpg") {
			t.Errorf("%s sent as %T", up.Path, media)
		}
	}
	if _, photo := inputMedia(&tg.InputFile{}, chat.Upload{Path: "big.png"}, maxPhoto+1).(*tg.InputMediaUploadedPhoto); photo {
		t.Error("too big for a photo")
	}
}
