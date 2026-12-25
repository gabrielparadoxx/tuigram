package ui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/stream"
	"tuigram/internal/video"
)

// Round video messages play where they are in the chat, in their circle, with
// a ring around them that fills up.

const (
	// The circle grows while it plays.
	roundCols, roundRows         = 30, 10
	roundPlayCols, roundPlayRows = 44, 16
	// ringParts is how many times the width of the ring fits in the radius.
	ringParts = 16
)

func isRound(f *chat.File) bool { return f != nil && f.Kind == chat.Video && f.Round }

// inPlace reports whether a round video plays in the open chat.
func (m *Model) inPlace() bool {
	p := m.play
	if p == nil || p.movie == nil || !p.movie.inline {
		return false
	}
	c := &m.conv
	if c.chat == nil || c.chat.ID != p.chatID {
		return false
	}
	_, ok := c.find(p.msgID)
	return ok
}

// playsHere reports whether this is the round video playing in the chat.
func (c *conversation) playsHere(m *chat.Message) bool {
	p := c.play
	return p != nil && p.movie != nil && p.movie.inline && p.msgID == m.ID && p.chatID == m.ChatID
}

// openRound plays a round video in its place, or pauses it.
func (m *Model) openRound(msg chat.Message) tea.Cmd {
	if m.conv.playsHere(&msg) {
		if m.play.sound == nil {
			return nil // still loading
		}
		return m.toggleSound()
	}
	if msg.File.Container == "" || msg.File.Size == 0 {
		return m.watch(msg)
	}
	return m.startMovie(msg, true)
}

// roundBox is the size of the round video playing, as laid out in the chat.
func (m *Model) roundBox(mv *movie) (cols, rows int) {
	for _, p := range m.conv.pics {
		if p.id == mv.msg.ID && !p.web {
			return p.cols, p.rows
		}
	}
	return 0, 0
}

// rounded cuts a picture of the video into its circle, and draws the ring
// which shows how much of it was played.
func (mv *movie) rounded(img *image.RGBA, done float64) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if mv.ring == nil || mv.ring.w != w || mv.ring.h != h {
		mv.ring = newRing(w, h)
	}
	r := mv.ring
	accent := color.RGBAModel.Convert(cAccent).(color.RGBA)
	track := color.RGBA{255, 255, 255, 255}
	for i := range w * h {
		px := img.Pix[i*4 : i*4+4 : i*4+4]
		if a := r.ring[i]; a > 0 {
			c, alpha := track, a*0.3
			if r.angle[i] <= float32(done) {
				c, alpha = accent, a
			}
			px[0] = blend(px[0], c.R, alpha)
			px[1] = blend(px[1], c.G, alpha)
			px[2] = blend(px[2], c.B, alpha)
		}
		if a := r.cover[i]; a < 1 {
			for j := range px {
				px[j] = uint8(float32(px[j]) * a)
			}
		}
	}
	return img
}

func blend(dst, src uint8, a float32) uint8 {
	return uint8(float32(dst)*(1-a) + float32(src)*a + 0.5)
}

// ring has, for every pixel, how much of it is inside the circle and on the
// ring, and where on the ring it is, from 0 at the top going clockwise to 1.
type ring struct {
	w, h               int
	cover, ring, angle []float32
}

func newRing(w, h int) *ring {
	r := &ring{w: w, h: h, cover: make([]float32, w*h), ring: make([]float32, w*h), angle: make([]float32, w*h)}
	radius := float64(min(w, h)) / 2
	width := max(2, radius/ringParts)
	cx, cy := float64(w)/2, float64(h)/2
	for y := range h {
		for x := range w {
			i := y*w + x
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			r.cover[i] = float32(min(1, max(0, radius-d+0.5)))
			// The ring sits just inside the edge, with soft sides.
			inner := radius - 1 - width
			r.ring[i] = float32(min(1, max(0, d-inner+0.5), max(0, radius-1-d+0.5)))
			a := math.Atan2(dx, -dy) / (2 * math.Pi)
			if a < 0 {
				a++
			}
			r.angle[i] = float32(a)
		}
	}
	return r
}

// firstFrame is a sharp picture of a round video: its first moment, rather
// than the small picture Telegram sends with it. It falls back to that one.
func (m *Model) firstFrame(ctx context.Context, msg chat.Message, w, h int) ([]byte, error) {
	if raw, err := m.loadFirst(ctx, msg, w, h); err == nil {
		return raw, nil
	}
	return m.backend.Image(ctx, msg, false)
}

// stillOf is the small picture Telegram has of a file. A GIF or video without
// one gets its first moment instead, which takes longer.
func (m *Model) stillOf(ctx context.Context, msg chat.Message, w, h int) ([]byte, error) {
	raw, err := m.backend.Image(ctx, msg, false)
	if err == nil || msg.File.Kind != chat.Video {
		return raw, err
	}
	if first, err := m.loadFirst(ctx, msg, w, h); err == nil {
		return first, nil
	}
	return nil, err
}

func (m *Model) loadFirst(ctx context.Context, msg chat.Message, w, h int) ([]byte, error) {
	if msg.File.Container == "" || msg.File.Size == 0 {
		return nil, os.ErrNotExist
	}
	parts, err := m.backend.Parts(msg) // through the cache, so it's only fetched once
	if err != nil {
		return nil, err
	}
	dir := m.opts.TempDir
	if len(dir) > 60 || dir == "" {
		dir = os.TempDir()
	}
	tmp, err := os.CreateTemp(dir, "first-")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	tmp.Close()
	os.Remove(path) // stream.Open makes it anew
	file, err := stream.Open(ctx, path, msg.File.Size, parts)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	img, err := video.First(ctx, video.Source{URL: file.URL, Container: msg.File.Container}, w, h)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
