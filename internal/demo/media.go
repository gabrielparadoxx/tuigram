package demo

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tuigram/internal/chat"
)

func picture(w, h int, seed float64) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			c := color.RGBA{uint8(90 + 120*fx), uint8(60 + 90*math.Abs(math.Sin(seed+fy*3))), uint8(140 + 100*(1-fy)), 255}
			if math.Hypot(fx-0.5, (fy-0.45)*float64(h)/float64(w)) < 0.18 {
				c = color.RGBA{250, 220, 150, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func (b *Backend) Image(_ context.Context, m chat.Message, large bool) ([]byte, error) {
	if id := photoID(m); id != 0 {
		return b.portrait(id)
	}
	if m.File != nil && strings.HasPrefix(m.File.Key, "web") {
		return picture(m.File.W/2, m.File.H/2, float64(len(m.File.Key)+int(m.File.Key[3]))), nil
	}
	if m.Album != 0 {
		return picture(m.File.W, m.File.H, float64(m.ID%7)), nil
	}
	return picture(800, 500, 1), nil
}

func (b *Backend) Avatar(_ context.Context, _, photo int64, large bool) ([]byte, error) {
	return b.portrait(photo)
}

func wave() []byte {
	out := make([]byte, 100)
	for i := range out {
		out[i] = byte(16 + 15*math.Sin(float64(i)/4)*math.Cos(float64(i)/11))
	}
	return out
}

// Download writes a small animation, or three seconds of a quiet tone.
func (b *Backend) Download(_ context.Context, m chat.Message, to io.WriterAt) error {
	if m.File != nil && m.File.Motion != "" {
		_, err := to.WriteAt(animation(), 0)
		return err
	}
	const rate, n = 16000, 16000 * 3
	var w bytes.Buffer
	le := binary.LittleEndian
	w.WriteString("RIFF")
	binary.Write(&w, le, uint32(36+2*n))
	w.WriteString("WAVEfmt ")
	binary.Write(&w, le, uint32(16))
	for _, v := range []uint16{1, 1} {
		binary.Write(&w, le, v)
	}
	binary.Write(&w, le, uint32(rate))
	binary.Write(&w, le, uint32(rate*2))
	binary.Write(&w, le, uint16(2))
	binary.Write(&w, le, uint16(16))
	w.WriteString("data")
	binary.Write(&w, le, uint32(2*n))
	for i := range n {
		binary.Write(&w, le, int16(2500*math.Sin(2*math.Pi*330*float64(i)/rate)))
	}
	_, err := to.WriteAt(w.Bytes(), 0)
	return err
}

// Parts gives out pieces of Download, as slowly as a server would.
func (b *Backend) Parts(m chat.Message) (func(context.Context, int64, int) ([]byte, error), error) {
	var data []byte
	var err error
	var once sync.Once
	return func(ctx context.Context, offset int64, limit int) ([]byte, error) {
		once.Do(func() { data, err = film() })
		time.Sleep(60 * time.Millisecond)
		if err != nil || offset >= int64(len(data)) {
			return nil, err
		}
		return data[offset:min(int64(len(data)), offset+int64(limit))], nil
	}, nil
}

// FilmSize is more than film returns; the rest is filled up.
const FilmSize = 6 << 20

// film makes a video of a test picture with a quiet tone.
var film = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "tuigram-demo-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "film.mp4")
	err = exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=24",
		"-f", "lavfi", "-i", "sine=330,volume=0.1", "-t", "20", "-c:v", "mpeg4", "-b:v", "1500k", "-c:a", "aac", path).Run()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > FilmSize-8 {
		return nil, errors.Join(err, errors.New("no demo video"))
	}
	// The size has to be known before; an empty box at the end is allowed.
	out := binary.BigEndian.AppendUint32(data, uint32(FilmSize-len(data)))
	out = append(out, "free"...)
	return append(out, make([]byte, FilmSize-len(out))...), nil
})

func (b *Backend) Profile(_ context.Context, id int64) (chat.Profile, error) {
	time.Sleep(80 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.chats {
		if c.ID == id {
			p := chat.Profile{ID: id, Name: c.Name, Kind: c.Kind, PhotoID: c.PhotoID, Username: "demo_account",
				Bio: "This profile is made up.\nCoffee, terminals and long walks."}
			if c.Kind == chat.User {
				p.Status, p.Birthday, p.Common = "online", "7 March", 2
				p.Phone, p.First, p.Contact, p.Blocked, p.Self = "+000 000 000", c.Name, !b.strangers[id], b.blocked[id], c.Self
			} else {
				p.Members, p.Online = 1280, 34
			}
			if c.Self {
				me := b.me
				me.ID, me.Kind, me.Self, me.PhotoID = id, chat.User, true, c.PhotoID
				me.Name = strings.TrimSpace(me.First + " " + me.Last)
				return me, nil
			}
			return p, nil
		}
	}
	for _, c := range b.strangersList() {
		if c.ID == id {
			return chat.Profile{ID: id, Name: c.Name, Username: c.Username, Kind: c.Kind, PhotoID: c.PhotoID, Status: "last seen recently"}, nil
		}
	}
	if id == saron {
		return chat.Profile{ID: id, Name: "Saron", Status: "online"}, nil
	}
	return chat.Profile{ID: id, Name: "Someone", Username: "someone", Status: "last seen recently"}, nil
}

func (b *Backend) sendFile(up chat.Upload) (chat.Message, error) {
	if _, err := os.Stat(up.Path); err != nil {
		return chat.Message{}, err
	}
	m := chat.Message{Media: "file " + filepath.Base(up.Path)}
	switch strings.ToLower(filepath.Ext(up.Path)) {
	case ".png", ".jpg":
		m.Media, m.File = "photo", &chat.File{Kind: chat.Photo, Key: up.Path, W: 800, H: 500, HasPreview: true, Name: filepath.Base(up.Path)}
	}
	if up.Voice {
		m.Media, m.File = "voice", &chat.File{Kind: chat.Voice, Key: up.Path, Duration: up.Duration, Name: "voice.wav"}
	}
	return m, nil
}
