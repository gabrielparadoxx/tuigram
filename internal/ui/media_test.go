package ui

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// loadPictures runs fetches until everything on screen is there.
func loadPictures(t *testing.T, m *Model) {
	t.Helper()
	for range 50 {
		done := true
		for _, p := range m.placements() {
			if m.pictures[p.key] == nil {
				done = false
				raw, err := p.load(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				img, err := decode(raw, p.w*m.cell.w, p.h*m.cell.h, p.round)
				m.fetching++
				m.pictures[p.key] = &picture{}
				m.gotPicture(pictureMsg{p.key, img, err})
			}
		}
		if done {
			return
		}
	}
}

func TestPicturesStayInsideTheirArea(t *testing.T) {
	m := setup(t)
	m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 9, CellHeight: 19})
	open(m, meron)
	for _, size := range [][2]int{{110, 36}, {70, 18}, {50, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, view := range []string{"chat", "profile", "viewer"} {
			m.profile, m.viewer = nil, nil
			m.setFocus(onMessages)
			switch view {
			case "profile":
				m.profile = &profileView{id: meron, data: chat.Profile{PhotoID: 1}}
			case "viewer":
				m.viewer = &m.conv.msgs[3]
			}
			m.resize()
			for range 12 {
				loadPictures(t, m)
				checkSize(t, m)
				screen := image.Rect(0, 0, m.width, m.height-1)
				for _, p := range m.images() {
					if !p.Clip.In(screen) || p.Width < 1 || p.Height < 1 {
						t.Errorf("%v %s: %+v", size, view, p)
					}
				}
				m.conv.scroll(-2)
			}
			m.conv.bottom()
		}
	}
}

func TestPictureRowsMatchTheLayout(t *testing.T) {
	m := setup(t)
	open(m, meron)
	p := m.conv.pics[0]
	for i := range p.rows {
		if l := strings.TrimSpace(m.conv.lines[p.line+i]); l != "" {
			t.Errorf("text under the picture: %q", l)
		}
	}
}

func TestThemeFollowsTheTerminal(t *testing.T) {
	defer palette{}.apply()
	m := setup(t)
	m.opts.Settings.Accent = AccentTerminal
	purple := color.RGBA{0xcb, 0xa6, 0xf7, 255}
	m.Update(tea.CursorColorMsg{Color: purple})
	if cAccent != color.Color(purple) {
		t.Error("accent isn't the cursor color")
	}
	m.Update(tea.CursorColorMsg{Color: color.RGBA{200, 200, 205, 255}})
	if cAccent == color.Color(color.RGBA{200, 200, 205, 255}) {
		t.Error("a gray cursor isn't an accent")
	}
	m.Update(tea.BackgroundColorMsg{Color: color.White})
	m.Update(tea.ForegroundColorMsg{Color: color.Black})
	if r, _, _, _ := cRow.RGBA(); r < 0xc000 {
		t.Error("highlight should be light in a light theme")
	}
}

func TestSavedNamesAreSafe(t *testing.T) {
	dir := t.TempDir()
	for in, want := range map[string]string{
		"cat.jpg": "cat.jpg", "../../.bashrc": "bashrc", "/etc/passwd": "passwd", "..": "file",
		"-rf": "rf", strings.Repeat("ሰ", 300) + ".txt": strings.Repeat("ሰ", 65) + ".txt",
	} {
		path, err := saveTo(dir, in, func(f *os.File) error { _, err := f.WriteString("x"); return err })
		if err != nil || path != filepath.Join(dir, want) {
			t.Errorf("%q saved as %q (%v)", in, path, err)
		}
	}
	path, _ := saveTo(dir, "cat.jpg", func(*os.File) error { return nil })
	if filepath.Base(path) != "cat (1).jpg" {
		t.Error("replaced a file:", path)
	}
	if path, err := saveTo(dir, "bad", func(*os.File) error { return os.ErrClosed }); err == nil || path != "" {
		t.Error("failure not reported")
	}
	if _, err := os.Stat(filepath.Join(dir, "bad")); err == nil {
		t.Error("left half a file behind")
	}
}

func TestFailedUploadKeepsTheFile(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.attachments[meron] = []chat.Upload{{Path: "/x/pic.png"}}
	m.composer.SetValue("caption")
	m.send()
	if _, ok := m.attached(); ok || len(m.outbox) != 1 {
		t.Fatal("not sent")
	}
	m.Update(sentMsg{err: os.ErrDeadlineExceeded})
	if up, ok := m.attached(); !ok || up[0].Path != "/x/pic.png" || m.composer.Value() != "caption" {
		t.Error("file or caption lost")
	}
}

func TestComplete(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"photo-1.png", "photo-2.png", "other"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o600)
	}
	os.Mkdir(filepath.Join(dir, "sub"), 0o700)
	for in, want := range map[string]string{"ph": "photo-", "o": "other", "s": "sub/", "zzz": "zzz", "": ""} {
		if got := complete(dir + "/" + in); got != dir+"/"+want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestBrowse(t *testing.T) {
	bin := t.TempDir()
	file := filepath.Join(bin, "my photo.png")
	os.WriteFile(file, []byte("x"), 0o600)
	fake := func(script string) {
		os.WriteFile(filepath.Join(bin, "zenity"), []byte("#!/bin/sh\n"+script+"\n"), 0o700)
	}
	t.Setenv("PATH", bin)
	m := setup(t)
	open(m, meron)

	fake("exit 1")
	m.setFocus(onPath)
	m.Update(m.browse()())
	if _, ok := m.attached(); ok || m.notice != "" || m.browsing {
		t.Error("closing the window should do nothing")
	}

	fake("echo '" + file + "'")
	pick := m.browse()
	open(m, nerds) // moved on while the window was open
	m.Update(pick())
	if _, ok := m.attached(); ok {
		t.Error("attached to the wrong chat")
	}
	open(m, meron)
	if up, _ := m.attached(); up[0].Path != file {
		t.Errorf("got %q", up[0].Path)
	}
}
