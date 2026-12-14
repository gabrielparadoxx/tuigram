package video

import (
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
		if err != nil || len(f) < 18 || len(f) > 22 || f[0].Bounds().Dx() != 80 {
			t.Errorf("%s: %d frames, %v", container, len(f), err)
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
