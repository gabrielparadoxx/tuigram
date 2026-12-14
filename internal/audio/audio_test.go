package audio

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func need(t *testing.T, names ...string) {
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			t.Skip(n, "isn't installed")
		}
	}
}

// silent makes mpv play without a sound card.
func silent(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mpv.conf"), []byte("ao=null\n"), 0o600)
	t.Setenv("MPV_HOME", dir)
}

func TestRecordThenPlay(t *testing.T) {
	need(t, "mpv", "ffmpeg")
	silent(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "voice.ogg")
	r, err := record(t.Context(), file, "-re", "-f", "lavfi", "-i", "sine")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if n, err := r.Finish(); err != nil || n < 2 || n > 4 {
		t.Fatal(n, err)
	}

	p, err := Play(t.Context(), file, filepath.Join(dir, "s"), Settings{1, 100})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	time.Sleep(300 * time.Millisecond)
	if err := p.Toggle(); err != nil {
		t.Fatal(err)
	}
	s, err := p.State()
	if err != nil || !s.Paused || s.Duration < 1 {
		t.Errorf("%+v %v", s, err)
	}
	if err := p.SeekTo(1.5); err != nil {
		t.Error(err)
	}
	time.Sleep(100 * time.Millisecond)
	if s, _ := p.State(); s.Pos < 1.3 || s.Pos > 1.7 {
		t.Error("position", s.Pos)
	}
	p.Set(Settings{2, 50})
	if err := p.Apply(); err != nil {
		t.Error(err)
	}
	for name, want := range map[string]string{"speed": "2.0", "volume": "50.0"} {
		if got, err := p.command("get_property", name); err != nil || !strings.HasPrefix(string(got), want) {
			t.Error(name, string(got), err)
		}
	}
	p.Toggle()
	for range 100 {
		if p.Done() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("never finished")
}

func TestPlaylistIsRefused(t *testing.T) {
	need(t, "mpv")
	silent(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "song.mp3")
	os.WriteFile(file, []byte("#EXTM3U\n#EXTINF:1,\nhttp://127.0.0.1:9/x\n"), 0o600)
	p, err := Play(t.Context(), file, filepath.Join(dir, "s"), Settings{1, 100})
	if err != nil {
		return
	}
	defer p.Stop()
	time.Sleep(time.Second)
	if !p.Done() || p.cmd.ProcessState.Success() {
		t.Error("played a playlist")
	}
}
