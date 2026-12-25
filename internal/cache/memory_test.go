package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"tuigram/internal/chat"
)

func TestMemoryForgetsTheLeastUsed(t *testing.T) {
	m := NewMemory[string](100)
	for _, k := range []string{"a", "b", "c", "d"} {
		m.Put(k, k, 25)
	}
	m.Get("a")
	m.Put("e", "e", 25) // b is the oldest now
	for k, want := range map[string]bool{"a": true, "b": false, "c": true, "d": true, "e": true} {
		if v, ok := m.Get(k); ok != want || ok && v != k {
			t.Errorf("%s: %q %t", k, v, ok)
		}
	}
	m.Put("e", "new", 5) // takes the place of the old one
	if v, _ := m.Get("e"); v != "new" || m.Size() != 80 {
		t.Error(v, m.Size())
	}
}

func TestMemoryCountsBytes(t *testing.T) {
	m := NewMemory[int](1000)
	for i := range 500 { // many small ones fit
		m.Put(fmt.Sprint(i), i, 2)
	}
	if m.Size() != 1000 || len(m.items) != 500 {
		t.Error(m.Size(), len(m.items))
	}
	for i := range 50 { // few big ones do
		m.Put(fmt.Sprint("big", i), i, 250)
		if m.Size() > 1000 {
			t.Fatal("too big", m.Size())
		}
	}
	if len(m.items) != 4 || m.order.Len() != 4 {
		t.Error(len(m.items), m.order.Len())
	}
	m.Put("huge", 1, 251)
	if _, ok := m.Get("huge"); ok || m.Size() != 1000 {
		t.Error("more than a quarter should be left out")
	}
	m.SetLimit(600)
	if m.Size() != 500 {
		t.Error("after a new limit", m.Size())
	}
	m.Clear()
	if m.Size() != 0 || len(m.items) != 0 {
		t.Error("not cleared")
	}
	m.SetLimit(0)
	m.Put("a", 1, 1)
	if m.Size() != 0 {
		t.Error("should be off")
	}
}

func TestMemoryFromManySides(t *testing.T) {
	m := NewMemory[int](1000)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 500 {
				m.Put(fmt.Sprint(i*j%60), j, int64(j%300))
				m.Get(fmt.Sprint(j % 60))
				m.SetLimit(int64(800 + j))
			}
		})
	}
	wg.Wait()
	if m.Size() > 1299 {
		t.Error(m.Size())
	}
}

// Saved files are never touched, even if they look like ours.
func TestSavedFilesStay(t *testing.T) {
	root := t.TempDir()
	dir, saved := filepath.Join(root, "cache", "media"), filepath.Join(root, "Downloads", "Telegram")
	os.MkdirAll(saved, 0o755)
	os.MkdirAll(dir, 0o700)
	names := []string{"photo.jpg", hash("image a false"), "new-123", "tuigram-123"}
	for _, n := range names {
		os.WriteFile(filepath.Join(saved, n), []byte(strings.Repeat("x", 500)), 0o600)
	}
	// Not even if the cache has a link to them.
	os.Symlink(saved, filepath.Join(dir, "new-7"))
	os.Symlink(filepath.Join(saved, "photo.jpg"), filepath.Join(dir, hash("link")))

	s, err := Open(dir, 250)
	if err != nil {
		t.Fatal(err)
	}
	temp, err := Temp(filepath.Join(root, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	os.Symlink(saved, filepath.Join(temp, "tuigram-9"))
	b := Wrap(&server{}, s)
	for i := range 10 { // evicts
		b.Image(t.Context(), msg(fmt.Sprint(i), chat.Photo), false)
	}
	s.SetLimit(1)
	s.Clear()
	Open(dir, 0)
	Temp(filepath.Join(root, "cache"))
	for _, n := range names {
		if info, err := os.Stat(filepath.Join(saved, n)); err != nil || info.Size() != 500 {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestTempClearsWhatACrashLeft(t *testing.T) {
	root := t.TempDir()
	dir, err := Temp(root)
	if err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(dir, "tuigram-42")
	os.Mkdir(left, 0o700)
	os.WriteFile(filepath.Join(left, "1-video"), []byte("half"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600)
	if _, err := Temp(root); err != nil {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(dir); len(list) != 1 || list[0].Name() != "notes.txt" {
		t.Error(list)
	}
}
