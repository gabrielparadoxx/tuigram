package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// noPictures is a backend whose small pictures can't be loaded.
type noPictures struct{ chat.Backend }

func (noPictures) Image(context.Context, chat.Message, bool) ([]byte, error) {
	return nil, errors.New("timeout")
}

func TestPictureIsTriedAgain(t *testing.T) {
	m := setup(t)
	open(m, hackerNews)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	var key string
	for _, p := range m.placements() {
		if strings.HasPrefix(p.key, "web:") {
			key = p.key
			break
		}
	}
	if key == "" {
		t.Fatal("no picture on screen")
	}
	m.fetching = 0
	m.pictures[key] = &picture{failed: true, tries: 1, at: time.Now()}
	m.fetch()
	if p := m.pictures[key]; !p.failed {
		t.Fatal("tried again too soon")
	}
	m.pictures[key].at = time.Now().Add(-retryAfter)
	m.fetch()
	if p := m.pictures[key]; p.failed || p.tries != 2 {
		t.Fatalf("not tried again: %+v", p)
	}
	if cmd := m.gotPicture(pictureMsg{key: key, err: errors.New("again")}); cmd == nil {
		t.Error("no new try is planned")
	}
	m.pictures[key].tries = maxTries
	m.pictures[key].at = time.Now().Add(-retryAfter)
	m.fetch()
	if !m.pictures[key].failed {
		t.Error("tried more than", maxTries, "times")
	}
}

func TestGIFWithoutPicture(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	m := setup(t)
	m.backend = noPictures{m.backend}
	open(m, weekend)
	msg := roundMessage(t, m) // a video the demo can stream
	msg.File.Round = false
	raw, err := m.stillOf(t.Context(), msg, 80, 80)
	if err != nil {
		t.Fatal(err)
	}
	if img, _, err := image.Decode(bytes.NewReader(raw)); err != nil || img.Bounds().Dx() != 80 {
		t.Error(err)
	}
	// A sticker has nothing to fall back on.
	if _, err := m.stillOf(t.Context(), chat.Message{File: &chat.File{Kind: chat.Sticker}}, 80, 80); err == nil {
		t.Error("a picture from nothing")
	}
}
