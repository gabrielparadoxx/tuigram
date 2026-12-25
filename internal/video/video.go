// Package video decodes short clips with ffmpeg.
package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"time"
)

const (
	FPS = 10
	// maxSeconds and the size given to Frames bound the space for a clip.
	maxSeconds = 8
	timeout    = 20 * time.Second
)

// Clip has the decoded pictures of a short clip. They are on disk, and only the
// last one shown is in memory.
type Clip struct {
	Len  int
	file *os.File
	w, h int
	at   int
	last *image.NRGBA
}

// Frame returns a picture, or nil if it can't be read. It is never changed
// afterwards, as it may still be on its way to the screen.
func (c *Clip) Frame(n int) image.Image {
	if c.last == nil || c.at != n {
		// ffmpeg doesn't premultiply alpha, so this is NRGBA.
		f := image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
		if _, err := c.file.ReadAt(f.Pix, int64(n)*int64(len(f.Pix))); err != nil {
			return nil
		}
		c.at, c.last = n, f
	}
	return c.last
}

// Close also frees the space on disk.
func (c *Clip) Close() { c.file.Close() }

// Frames decodes a clip scaled to w by h pixels. The container must be "mp4",
// "webm" or "gif"; it is forced, so that a file from someone else can't make
// ffmpeg treat it as a playlist or open anything besides it. The pictures go to
// a file next to path, which is gone once the clip is closed.
func Frames(ctx context.Context, path, container string, w, h int) (*Clip, error) {
	format, ok := map[string]string{"mp4": "mov", "webm": "matroska", "gif": "gif"}[container]
	if !ok || w < 1 || h < 1 || w*h > 1<<20 {
		return nil, errors.New("can't decode this clip")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"-v", "error", "-nostdin", "-threads", "1", "-protocol_whitelist", "file,pipe"}
	if container == "webm" {
		args = append(args, "-c:v", "libvpx-vp9") // the built-in decoder drops transparency
	}
	args = append(args, "-f", format, "-i", "file:"+path, "-an", "-sn", "-t", fmt.Sprint(maxSeconds),
		"-vf", fmt.Sprintf("fps=%d,scale=%d:%d:flags=lanczos", FPS, w, h), "-frames:v", fmt.Sprint(FPS*maxSeconds),
		"-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	raw := path + ".raw"
	file, err := os.OpenFile(raw, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	os.Remove(raw) // it lives on until it's closed, even if we crash
	cmd.Stdout = file
	err = cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		file.Close()
		return nil, errors.New("ffmpeg isn't installed")
	}
	c := &Clip{file: file, w: w, h: h}
	if info, err := file.Stat(); err == nil {
		c.Len = int(info.Size() / int64(w*h*4)) // a damaged clip may still have some
	}
	if c.Len == 0 {
		file.Close()
		return nil, errors.New("ffmpeg can't decode this clip")
	}
	return c, nil
}
