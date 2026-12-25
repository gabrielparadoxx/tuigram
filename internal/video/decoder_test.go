package video

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tuigram/internal/stream"
)

func served(t *testing.T, data []byte) string {
	t.Helper()
	f, err := stream.Open(t.Context(), filepath.Join(t.TempDir(), "s"), int64(len(data)), func(_ context.Context, off int64, limit int) ([]byte, error) {
		return data[off:min(int64(len(data)), off+int64(limit))], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f.URL
}

func TestDecodeFromAPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.mp4")
	// Black for two seconds, then white.
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=160x120:r=20:d=4,drawbox=t=fill:c=white:enable='gte(t,2)'",
		"-c:v", "mpeg4", path).CombinedOutput(); err != nil {
		t.Skip(string(out))
	}
	data, _ := os.ReadFile(path)
	t.Setenv("http_proxy", "http://127.0.0.1:9") // must not be used
	src := Source{served(t, data), "mp4"}
	info, err := ProbeSource(t.Context(), src)
	if err != nil || info.W != 160 || info.H != 120 || info.Audio || info.Length < 3.9 || info.Length > 4.1 {
		t.Fatalf("%+v %v", info, err)
	}
	for _, from := range []float64{0, 3} {
		d, err := Decode(t.Context(), src, from, 40, 30, 10)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(700 * time.Millisecond)
		img := d.Take(from)
		if img == nil {
			t.Fatal("no picture at", from)
		}
		if white := img.Pix[0] > 128; white != (from == 3) {
			t.Error("wrong picture at", from)
		}
		if d.Take(from) != nil {
			t.Error("the same picture twice")
		}
		for range 100 {
			d.Take(from + 10)
			if d.Ended() {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !d.Ended() {
			t.Error("never ends")
		}
		d.Stop()
	}
}

func TestSourcesAreLimited(t *testing.T) {
	for _, s := range []Source{{"http://example.com/x", "mp4"}, {"file:/etc/passwd", "mp4"}, {"http://127.0.0.1:1/x", "hls"}} {
		if _, err := s.input(); err == nil {
			t.Errorf("%+v accepted", s)
		}
	}
	src := Source{served(t, []byte("#EXTM3U\n#EXTINF:1,\nhttp://127.0.0.1:9/a\n")), "mp4"}
	if _, err := ProbeSource(t.Context(), src); err == nil {
		t.Error("accepted a playlist")
	}
}

func TestFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.mp4")
	// Red first, then blue.
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:s=96x96:r=10:d=2,drawbox=t=fill:c=blue:enable='gte(t,1)'",
		"-c:v", "mpeg4", path).CombinedOutput(); err != nil {
		t.Skip(string(out))
	}
	data, _ := os.ReadFile(path)
	img, err := First(t.Context(), Source{served(t, data), "mp4"}, 32, 32)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(16, 16); c.R < 200 || c.B > 60 || img.Bounds().Dx() != 32 {
		t.Errorf("%v %v", c, img.Bounds())
	}
	if _, err := First(t.Context(), Source{"file:///etc/passwd", "mp4"}, 32, 32); err == nil {
		t.Error("only our own server may be read")
	}
}
