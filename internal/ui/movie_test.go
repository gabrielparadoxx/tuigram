package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/audio"
	"tuigram/internal/chat"
)

// loop runs commands like the real program until the condition holds.
type loop struct {
	t    *testing.T
	m    *Model
	msgs chan tea.Msg
}

func (l loop) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				l.start(c)
			}
		default:
			select {
			case l.msgs <- msg:
			case <-l.t.Context().Done():
			}
		}
	}()
}

func (l loop) send(msg tea.Msg) {
	_, cmd := l.m.Update(msg)
	l.start(cmd)
}

func (l loop) until(what string, ok func() bool) {
	l.t.Helper()
	deadline := time.After(20 * time.Second)
	for !ok() {
		select {
		case msg := <-l.msgs:
			l.send(msg)
		case <-deadline:
			l.t.Fatalf("never happened: %s (notice %q)", what, l.m.notice)
		}
	}
}

func TestMoviePlaysInTheApp(t *testing.T) {
	for _, name := range []string{"mpv", "ffmpeg"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name, "isn't installed")
		}
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mpv.conf"), []byte("ao=null\n"), 0o600)
	t.Setenv("MPV_HOME", dir)
	m := setup(t)
	defer m.cleanup()
	open(m, 11)
	l := loop{t, m, make(chan tea.Msg)}
	msg := m.conv.msgs[len(m.conv.msgs)-1]
	m.setFocus(onMessages)
	m.conv.choose(msg.ID)
	l.send(tea.KeyPressMsg{Code: 'o', Text: "o"})
	if m.viewer == nil || m.play == nil {
		t.Fatal("the viewer should open at once")
	}
	p := m.play
	l.until("pictures", func() bool { return p.movie.shown > 5 })
	checkSize(t, m)
	if img, ok := m.movieImage(); !ok || img.Image == nil || !strings.HasPrefix(m.images()[len(m.images())-1].Key, "movie:") {
		t.Error("not drawn")
	}
	l.until("a position", func() bool { return p.now() > 1 })

	l.send(tea.KeyPressMsg{Code: tea.KeySpace})
	if !p.state.Paused {
		t.Fatal("not paused")
	}
	was := p.now()
	shown := p.movie.shown
	l.send(tea.KeyPressMsg{Code: tea.KeyRight}) // skipping shows the new picture, even when paused
	if d := p.now() - was; d < 4.9 || d > 5.1 {
		t.Error("skipped", d)
	}
	l.until("a new decoder", func() bool { return p.movie.waiting && !p.movie.stale })
	p.state.Pos -= 0.3 // players don't always go exactly where they should
	l.until("the picture after skipping", func() bool { return p.movie.shown > shown && !p.movie.waiting && !p.movie.stale })
	l.send(tea.KeyPressMsg{Code: tea.KeySpace})

	// A new window size needs pictures of another size.
	l.send(tea.WindowSizeMsg{Width: 70, Height: 20})
	l.until("the new size", func() bool { return !p.movie.stale && !p.movie.waiting })
	if cols, rows := m.movieBox(p.movie); p.movie.img.Rect.Dx() != cols*m.cell.w || p.movie.img.Rect.Dy() != rows*m.cell.h {
		t.Error("wrong size", p.movie.img.Rect, cols, rows)
	}

	l.start(m.seekTo(19))
	l.until("the end", func() bool { return m.play == nil })
	if m.viewer == nil || m.noticeIsErr || !strings.Contains(screen(m), "play again") {
		t.Error("should offer to play it again:", m.notice)
	}
	l.send(tea.KeyPressMsg{Code: tea.KeySpace})
	l.until("playing again", func() bool { return m.play != nil && m.play.movie.shown > 0 })
	l.send(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.play != nil || m.viewer != nil {
		t.Error("closing should stop it")
	}
}

func TestClosingWhileAMovieLoads(t *testing.T) {
	m := setup(t)
	defer m.cleanup()
	open(m, 11)
	load := m.watch(m.conv.msgs[len(m.conv.msgs)-1])
	press(m, tea.KeyEscape)
	if m.play != nil || m.viewer != nil {
		t.Fatal("still there")
	}
	m.Update(load()) // arrives too late
	if m.play != nil || m.noticeIsErr {
		t.Error("came back", m.notice)
	}
}

func TestOldVideosAreStillWhole(t *testing.T) {
	m := setup(t)
	m.watch(chat.Message{File: &chat.File{Kind: chat.Video, Name: "x.avi", Size: 5}})
	if m.viewer != nil || m.play != nil {
		t.Error("can't play this in the app")
	}
}

func TestSilentMovieOutlastsItsSound(t *testing.T) {
	c := audio.NewClock(10, 4, audio.Settings{Speed: 2})
	c.Toggle()
	c.Seek(3)
	if s, _ := c.State(); s.Pos < 7 || s.Pos > 7.1 || !s.Paused || c.Done() {
		t.Errorf("%+v", s)
	}
	c.SeekTo(99)
	if !c.Done() {
		t.Error("should be over")
	}
}
