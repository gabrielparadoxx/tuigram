package ui

import (
	"bytes"
	"image"
	"image/color"
	_ "image/png"
	"os/exec"
	"testing"

	"tuigram/internal/audio"
	"tuigram/internal/chat"
)

var weekend = chat.ChannelID(21)

func roundMessage(t *testing.T, m *Model) chat.Message {
	t.Helper()
	for _, msg := range m.conv.msgs {
		if isRound(msg.File) {
			return msg
		}
	}
	t.Fatal("no round video message")
	return chat.Message{}
}

func TestRoundedFrame(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := range img.Pix {
		img.Pix[i] = 100
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	old := cAccent
	t.Cleanup(func() { cAccent = old })
	cAccent = color.RGBA{200, 0, 200, 255}
	mv := &movie{}
	out := mv.rounded(img, 0.25)
	if c := out.RGBAAt(0, 0); c.A != 0 {
		t.Error("the corner should be cut away:", c)
	}
	if c := out.RGBAAt(50, 50); c.R != 100 || c.A != 255 {
		t.Error("the middle should stay:", c)
	}
	// On the ring: right of the top is played, left of it isn't yet.
	if c := out.RGBAAt(60, 2); c.R < 150 || c.G > 60 {
		t.Error("played part of the ring:", c)
	}
	if c := out.RGBAAt(40, 2); c.G < 110 || c.R != c.G {
		t.Error("the rest of the ring:", c)
	}
}

func TestRoundPlaysInPlace(t *testing.T) {
	m := setup(t)
	open(m, weekend)
	msg := roundMessage(t, m)
	m.conv.choose(msg.ID)
	m.setFocus(onMessages)
	small := m.roundBoxOf(msg.ID)

	cmd := m.openFile(msg)
	if cmd == nil || m.play == nil || m.play.movie == nil || !m.play.movie.inline || m.viewer != nil {
		t.Fatal("it should play in the chat, not in the viewer")
	}
	if big := m.roundBoxOf(msg.ID); big[0] <= small[0] || big[1] <= small[1] {
		t.Error("the circle should grow while it plays:", small, big)
	}
	var film bool
	for _, p := range m.placements() {
		film = film || p.film
	}
	if !film {
		t.Error("nowhere to show the video")
	}

	// Pressing it again pauses, once it plays.
	m.play.sound = audio.NewClock(20, 0, audio.Settings{Speed: 1})
	m.openFile(msg)
	if !m.play.state.Paused {
		t.Error("not paused")
	}

	// Leaving the chat stops it, and it shrinks back.
	open(m, meron)
	m.project()
	if m.play != nil {
		t.Error("still playing in another chat")
	}
	open(m, weekend)
	if got := m.roundBoxOf(msg.ID); got != small {
		t.Error("should be small again:", got, small)
	}
}

func (m *Model) roundBoxOf(id int) [2]int {
	for _, p := range m.conv.pics {
		if p.id == id {
			return [2]int{p.cols, p.rows}
		}
	}
	return [2]int{}
}

func TestRoundFirstFrame(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	m := setup(t)
	open(m, weekend)
	msg := roundMessage(t, m)
	raw, err := m.loadFirst(t.Context(), msg, 120, 120)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != 120 {
		t.Fatal(err, img.Bounds())
	}
	// Without the video it falls back to the small picture.
	msg.File = &chat.File{Kind: chat.Video, Round: true, Key: "x", W: 384, H: 384, HasPreview: true}
	if raw, err := m.firstFrame(t.Context(), msg, 120, 120); err != nil || len(raw) == 0 {
		t.Error("no fallback:", err)
	}
}
