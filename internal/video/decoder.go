package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Source is a video from internal/stream.
type Source struct {
	URL string
	// Container is "mp4" or "webm" (which also stands for mkv).
	Container string
}

var formats = map[string]string{"mp4": "mov", "webm": "matroska"}

// input are the arguments for ffmpeg and ffprobe to open the source. The
// container is forced and only our own server can be reached, as in Frames.
func (s Source) input() ([]string, error) {
	format, ok := formats[s.Container]
	if !ok || !strings.HasPrefix(s.URL, "http://127.0.0.1:") {
		return nil, errors.New("can't play this kind of video")
	}
	return []string{"-protocol_whitelist", "http,tcp", "-f", format, "-i", s.URL}, nil
}

// direct is the environment without a proxy, which couldn't reach us.
func direct() []string { return append(os.Environ(), "http_proxy=", "no_proxy=127.0.0.1") }

type frame struct {
	at  float64 // seconds
	img *image.RGBA
}

// Decoder turns a video into pictures, a little ahead of time.
type Decoder struct {
	cancel context.CancelFunc
	frames chan frame
	next   *frame
	ended  bool
}

// Decode starts at a position in seconds, with pictures of w by h pixels.
func Decode(ctx context.Context, src Source, from float64, w, h, fps int) (*Decoder, error) {
	in, err := src.input()
	if err != nil {
		return nil, err
	}
	if w < 1 || h < 1 || fps < 1 || w*h > 4<<20 {
		return nil, errors.New("wrong size")
	}
	ctx, cancel := context.WithCancel(ctx)
	args := append([]string{"-v", "error", "-nostdin", "-threads", "2", "-ss", fmt.Sprintf("%.3f", max(0, from))}, in...)
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-vf", fmt.Sprintf("fps=%d,scale=%d:%d", fps, w, h),
		"-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Env = direct()
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		if errors.Is(err, exec.ErrNotFound) {
			err = errors.New("ffmpeg isn't installed")
		}
		return nil, err
	}
	d := &Decoder{cancel: cancel, frames: make(chan frame, 8)}
	go func() {
		defer cmd.Wait()
		defer cancel()
		defer close(d.frames)
		for i := 0; ; i++ {
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			if _, err := io.ReadFull(out, img.Pix); err != nil {
				return
			}
			select {
			case d.frames <- frame{max(0, from) + float64(i)/float64(fps), img}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return d, nil
}

// Take returns the picture for a position, or nil if the last one still holds
// or the next one isn't ready. It never waits. Positions must not go back.
func (d *Decoder) Take(pos float64) *image.RGBA {
	var got *image.RGBA
	for {
		if d.next == nil {
			select {
			case f, ok := <-d.frames:
				if !ok {
					d.ended = true
					return got
				}
				d.next = &f
			default:
				return got
			}
		}
		if d.next.at > pos {
			return got
		}
		got, d.next = d.next.img, nil
	}
}

// Ended reports whether all pictures were taken.
func (d *Decoder) Ended() bool { return d.ended }

// Stop ends decoding.
func (d *Decoder) Stop() { d.cancel() }

// First returns the first picture of a video, w by h pixels.
func First(ctx context.Context, src Source, w, h int) (*image.RGBA, error) {
	in, err := src.input()
	if err != nil {
		return nil, err
	}
	if w < 1 || h < 1 || w*h > 4<<20 {
		return nil, errors.New("wrong size")
	}
	args := append([]string{"-v", "error", "-nostdin", "-threads", "1"}, in...)
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:%d:flags=lanczos", w, h),
		"-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Env = direct()
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("ffmpeg isn't installed")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if len(out) < len(img.Pix) {
		if err == nil {
			err = errors.New("ffmpeg found no picture")
		}
		return nil, err
	}
	copy(img.Pix, out)
	return img, nil
}
