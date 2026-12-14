package video

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
)

// Info describes a video as it is shown, after any rotation.
type Info struct {
	W, H, Seconds int
	Length        float64 // seconds
	Audio         bool
}

// Probe reads the size and length of an mp4 file.
func Probe(ctx context.Context, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return probe(ctx, []string{"-protocol_whitelist", "file", "-f", "mov", "-i", "file:" + path})
}

// ProbeSource is Probe for a file which is still on its way.
func ProbeSource(ctx context.Context, src Source) (Info, error) {
	in, err := src.input()
	if err != nil {
		return Info{}, err
	}
	return probe(ctx, in)
}

func probe(ctx context.Context, input []string) (Info, error) {
	cmd := exec.CommandContext(ctx, "ffprobe", append([]string{"-v", "error", "-of", "json",
		"-show_entries", "stream=codec_type,width,height:stream_side_data=rotation:format=duration"}, input...)...)
	cmd.Env = direct()
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return Info{}, errors.New("ffmpeg isn't installed")
	}
	if err != nil {
		return Info{}, err
	}
	var got struct {
		Streams []struct {
			Type          string `json:"codec_type"`
			Width, Height int
			Side          []struct{ Rotation float64 } `json:"side_data_list"`
		}
		Format struct{ Duration string }
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return Info{}, err
	}
	var info Info
	for _, s := range got.Streams {
		if s.Type == "audio" {
			info.Audio = true
		}
		if s.Type != "video" || info.W > 0 || s.Width <= 0 || s.Height <= 0 {
			continue
		}
		info.W, info.H = s.Width, s.Height
		for _, d := range s.Side { // phones store upright videos on their side
			if int(d.Rotation)%180 != 0 {
				info.W, info.H = info.H, info.W
			}
		}
	}
	if info.W == 0 {
		return Info{}, errors.New("no video in this file")
	}
	seconds, _ := strconv.ParseFloat(got.Format.Duration, 64)
	info.Length, info.Seconds = seconds, int(seconds+0.5)
	return info, nil
}
