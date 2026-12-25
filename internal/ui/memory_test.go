package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tuigram/internal/cache"
	"tuigram/internal/chat"
)

// counted counts what comes from the network.
type counted struct {
	chat.Backend
	images *int
	fail   bool
}

func (c counted) Image(ctx context.Context, m chat.Message, large bool) ([]byte, error) {
	*c.images++
	return c.Backend.Image(ctx, m, large)
}

func (c counted) Download(ctx context.Context, m chat.Message, to io.WriterAt) error {
	if c.fail {
		to.WriteAt([]byte("half"), 0)
		return io.ErrUnexpectedEOF
	}
	return c.Backend.Download(ctx, m, to)
}

func TestPicturesComeFromMemoryThenDisk(t *testing.T) {
	was := patience
	patience = 5 * time.Second
	t.Cleanup(func() { patience = was })
	m := setup(t)
	store, err := cache.Open(filepath.Join(t.TempDir(), "c"), 50<<20)
	if err != nil {
		t.Fatal(err)
	}
	images := 0
	m.backend = cache.Wrap(counted{Backend: m.backend, images: &images}, store)
	m.sharp = true
	open(m, meron)
	m.conv.msgs = []chat.Message{{ID: 1, ChatID: meron, Media: "photo", File: &chat.File{Kind: chat.Photo, Key: "one", W: 800, H: 500, HasPreview: true}}}
	m.conv.layout()
	m.fetching, m.pictures = 0, map[string]*picture{}
	key := ""
	for _, p := range m.placements() {
		if p.motion == nil && p.w > avatarCols {
			key = p.key
		}
	}
	see := func() { run(m, m.fetch()); run(m, m.fetch()) }
	hide := func() { m.openHelp(); m.fetch(); m.help = false }
	see()
	if !m.has(key) || images != 1 || m.memory.Size() == 0 {
		t.Fatal("not loaded", key, images, m.memory.Size())
	}
	hide()
	if m.has(key) {
		t.Error("still held by the screen")
	}
	if m.fetch(); !m.has(key) {
		t.Error("should be back at once from memory")
	}
	hide()
	m.memory.Clear()
	if m.fetch(); m.has(key) {
		t.Error("was cleared")
	}
	m.fetching, m.pictures = 0, map[string]*picture{}
	see()
	if _, ok := m.memory.Get(key); !ok || !m.has(key) || images != 1 {
		t.Error("should come from disk and be in memory again", images)
	}
	// Without any memory for it, what is on the screen still shows.
	m.memory.SetLimit(0)
	m.fetch()
	if !m.has(key) || m.memory.Size() != 0 {
		t.Error("gone from the screen")
	}
}

func TestSavingLeavesTheFolderAlone(t *testing.T) {
	m := setup(t)
	root, saved := t.TempDir(), t.TempDir()
	temp, err := cache.Temp(root)
	if err != nil {
		t.Fatal(err)
	}
	store, err := cache.Open(filepath.Join(root, "media"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	images := 0
	good := cache.Wrap(m.backend, store)
	bad := cache.Wrap(counted{m.backend, &images, true}, store)
	m.opts = Options{Cache: store, CacheDir: root, TempDir: temp, Settings: Settings{SaveDir: saved}}
	open(m, meron)
	voice := m.conv.msgs[5]
	theirs := filepath.Join(saved, voice.File.Name)
	os.WriteFile(theirs, []byte("theirs"), 0o600)

	m.backend = bad
	run(m, m.save(voice))
	if list, _ := os.ReadDir(saved); len(list) != 1 || !m.noticeIsErr {
		t.Error("a failed download shouldn't show up there", list)
	}
	m.backend = good
	run(m, m.save(voice))
	list, _ := os.ReadDir(saved)
	if data, _ := os.ReadFile(theirs); len(list) != 2 || string(data) != "theirs" {
		t.Errorf("%v %q", list, data)
	}
	if store.Size() == 0 {
		t.Error("it's a copy, so it should be in the cache too")
	}
	run(m, m.clearCache())
	if list, _ := os.ReadDir(saved); len(list) != 2 || store.Size() != 0 {
		t.Error("clearing the cache deleted saved files", list)
	}
	if left, _ := filepath.Glob(filepath.Join(temp, "*", "*")); len(left) != 0 {
		t.Error("left behind", left)
	}
	for _, dir := range []string{root, filepath.Join(root, "media"), filepath.Join(root, "not", "yet")} {
		if m.noticeIsErr = false; m.saveInto(dir, voice) == nil || !m.noticeIsErr {
			t.Error("saved into the cache", dir)
		}
	}
	if m.inCache(saved) || m.inCache(filepath.Dir(root)) || m.inCache(fmt.Sprint(root, "-other")) {
		t.Error("these aren't in the cache")
	}
}
