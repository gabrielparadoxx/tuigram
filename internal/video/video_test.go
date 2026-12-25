package video

import (
	"bytes"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFrames(t *testing.T) {
	for container, codec := range map[string][]string{
		"mp4": {"-c:v", "libopenh264", "-pix_fmt", "yuv420p"}, "gif": {}, "webm": {"-c:v", "libvpx-vp9", "-pix_fmt", "yuva420p"},
	} {
		path := filepath.Join(t.TempDir(), "clip")
		args := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc=d=2:s=160x120:r=20"}, codec...)
		if out, err := exec.Command("ffmpeg", append(args, "-f", container, path)...).CombinedOutput(); err != nil {
			t.Logf("can't make a %s clip here: %s", container, out)
			continue
		}
		f, err := Frames(t.Context(), path, container, 80, 60)
		if err != nil {
			t.Errorf("%s: %v", container, err)
			continue
		}
		if f.Len < 18 || f.Len > 22 {
			t.Errorf("%s: %d frames", container, f.Len)
		}
		first, last := f.Frame(0), f.Frame(f.Len-1)
		if first == nil || last == nil || first.Bounds().Dx() != 80 || f.Frame(f.Len) != nil {
			t.Errorf("%s: %v %v", container, first, last)
		} else if bytes.Equal(first.(*image.NRGBA).Pix, last.(*image.NRGBA).Pix) {
			t.Errorf("%s: always the same picture", container)
		}
		f.Close()
		if list, _ := os.ReadDir(filepath.Dir(path)); len(list) != 1 {
			t.Errorf("%s: left %v", container, list)
		}
	}
}

func TestDisguisedFilesAreRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	os.WriteFile(path, []byte("#EXTM3U\n#EXTINF:1,\nhttp://127.0.0.1:9/a\n"), 0o600)
	for _, c := range []string{"mp4", "webm", "gif", "hls"} {
		if _, err := Frames(t.Context(), path, c, 10, 10); err == nil {
			t.Errorf("accepted as %s", c)
		}
	}
}
