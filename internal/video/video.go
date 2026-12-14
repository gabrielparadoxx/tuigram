// Package video decodes short clips with ffmpeg.
package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os/exec"
	"time"
)

const (
	FPS = 10
	// maxSeconds and the size given to Frames bound the memory for a clip.
	maxSeconds = 8
	timeout    = 20 * time.Second
)

// Frames decodes a clip scaled to w by h pixels. The container must be "mp4",
// "webm" or "gif"; it is forced, so that a file from someone else can't make
// ffmpeg treat it as a playlist or open anything besides it.
func Frames(ctx context.Context, path, container string, w, h int) ([]image.Image, error) {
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
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("ffmpeg isn't installed")
		}
		return nil, err
	}
	var frames []image.Image
	for len(frames) < FPS*maxSeconds {
		// ffmpeg doesn't premultiply alpha, so this is NRGBA.
		f := image.NewNRGBA(image.Rect(0, 0, w, h))
		if _, err := io.ReadFull(out, f.Pix); err != nil {
			break
		}
		frames = append(frames, f)
	}
	cancel()
	cmd.Wait()
	if len(frames) == 0 {
		return nil, errors.New("ffmpeg can't decode this clip")
	}
	return frames, nil
}
