package audio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tuigram/internal/stream"
)

func TestWatchStream(t *testing.T) {
	need(t, "mpv", "ffmpeg")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mpv.conf"), []byte("ao=null\nvo=null\n"), 0o600)
	t.Setenv("MPV_HOME", dir)
	t.Setenv("http_proxy", "http://127.0.0.1:9") // must not be used
	path := filepath.Join(dir, "v.mp4")
	if err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=160x120:d=4", "-f", "lavfi", "-i", "sine=d=4", "-c:v", "mpeg4", path).Run(); err != nil {
		t.Skip(err)
	}
	data, _ := os.ReadFile(path)
	f, err := stream.Open(t.Context(), filepath.Join(dir, "s"), int64(len(data)), func(_ context.Context, off int64, limit int) ([]byte, error) {
		return data[off:min(int64(len(data)), off+int64(limit))], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Now()
	err = WatchStream(t.Context(), Stream{f.URL, "mp4"}, "Meron", 2)
	if d := time.Since(start); err != nil || d < 1500*time.Millisecond || d > 3500*time.Millisecond {
		t.Error("should play the last two seconds:", d, err)
	}
	if err := WatchStream(t.Context(), Stream{f.URL, "webm"}, "Meron", 0); err == nil {
		t.Error("played with the wrong format")
	}
}
