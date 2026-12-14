package cache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tuigram/internal/chat"
)

// server counts what is really downloaded.
type server struct {
	chat.Backend
	calls int
	fail  bool
	hook  func()
}

func (s *server) load(key string) ([]byte, error) {
	s.calls++
	if s.hook != nil {
		s.hook()
	}
	if s.fail {
		return []byte("half"), errors.New("no network")
	}
	return bytes.Repeat([]byte(key), 100), nil
}

func (s *server) Image(_ context.Context, m chat.Message, _ bool) ([]byte, error) {
	return s.load(m.File.Key)
}
func (s *server) Avatar(context.Context, int64, int64, bool) ([]byte, error) { return s.load("avatar") }
func (s *server) Download(_ context.Context, m chat.Message, to io.WriterAt) error {
	b, err := s.load(m.File.Key)
	to.WriteAt(b, 0)
	return err
}
func (s *server) Parts(m chat.Message) (func(context.Context, int64, int) ([]byte, error), error) {
	return func(context.Context, int64, int) ([]byte, error) { return s.load(m.File.Key) }, nil
}

func setup(t *testing.T, limit int64) (*Backend, *server, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "media")
	s, err := Open(dir, limit)
	if err != nil {
		t.Fatal(err)
	}
	srv := &server{}
	return Wrap(srv, s), srv, dir
}

func msg(key string, kind chat.FileKind) chat.Message {
	return chat.Message{File: &chat.File{Key: key, Kind: kind}}
}

func TestSecondTimeComesFromDisk(t *testing.T) {
	b, srv, dir := setup(t, 1<<20)
	ctx := t.Context()
	use := func() {
		t.Helper()
		if d, err := b.Image(ctx, msg("a", chat.Photo), false); err != nil || !bytes.Equal(d, bytes.Repeat([]byte("a"), 100)) {
			t.Error("image", len(d), err)
		}
		b.Avatar(ctx, 1, 2, false)
		out, _ := os.Create(filepath.Join(t.TempDir(), "out"))
		if err := b.Download(ctx, msg("voice", chat.Voice), out); err != nil {
			t.Error(err)
		}
		if d, _ := os.ReadFile(out.Name()); !bytes.Equal(d, bytes.Repeat([]byte("voice"), 100)) {
			t.Error("download", len(d))
		}
		parts, _ := b.Parts(msg("film", chat.Video))
		parts(ctx, 0, 10)
	}
	use()
	use()
	if srv.calls != 4 {
		t.Error("downloads:", srv.calls)
	}
	b.Avatar(ctx, 1, 3, false) // a new photo
	if srv.calls != 5 {
		t.Error("showed the old photo")
	}
	again, err := Open(dir, 1<<20)
	if err != nil || again.Size() != b.store.Size() || again.Size() == 0 {
		t.Error("lost after a restart", again.Size(), b.store.Size(), err)
	}
	out, _ := os.Create(filepath.Join(t.TempDir(), "doc"))
	before := b.store.Size()
	b.Download(ctx, msg("doc", chat.Document), out)
	if b.store.Size() != before {
		t.Error("saved files would be there twice")
	}
}

func TestClearOnlyDeletesOurFiles(t *testing.T) {
	b, srv, dir := setup(t, 1<<20)
	theirs := filepath.Join(dir, "notes.txt")
	os.WriteFile(theirs, []byte("mine"), 0o600)
	b.Image(t.Context(), msg("a", chat.Photo), false)
	if err := b.store.Clear(); err != nil || b.store.Size() != 0 {
		t.Error(err, b.store.Size())
	}
	if list, _ := os.ReadDir(dir); len(list) != 1 || list[0].Name() != "notes.txt" {
		t.Error(list)
	}
	b.Image(t.Context(), msg("a", chat.Photo), false)
	if srv.calls != 2 {
		t.Error("not downloaded again")
	}
	// What was on its way while clearing isn't kept.
	srv.hook = func() { b.store.Clear() }
	b.Image(t.Context(), msg("b", chat.Photo), false)
	if b.store.Size() != 0 {
		t.Error("kept", b.store.Size())
	}
}

func TestLimit(t *testing.T) {
	b, srv, _ := setup(t, 450)
	for _, k := range []string{"a", "b", "c", "d"} {
		b.Image(t.Context(), msg(k, chat.Photo), false)
		time.Sleep(2 * time.Millisecond)
	}
	b.Image(t.Context(), msg("e", chat.Photo), false)
	if b.store.Size() > 450 {
		t.Error("too big", b.store.Size())
	}
	calls := srv.calls
	b.Image(t.Context(), msg("e", chat.Photo), false)
	if srv.calls != calls {
		t.Error("deleted the newest")
	}
	b.Image(t.Context(), msg("a", chat.Photo), false)
	if srv.calls == calls {
		t.Error("kept the oldest")
	}
	b.store.SetLimit(0)
	b.Image(t.Context(), msg("f", chat.Photo), false)
	if b.store.Size() != 0 {
		t.Error("should be off")
	}
}

func TestFailuresAreNotKept(t *testing.T) {
	b, srv, dir := setup(t, 1<<20)
	srv.fail = true
	b.Image(t.Context(), msg("a", chat.Photo), false)
	out, _ := os.Create(filepath.Join(t.TempDir(), "out"))
	if b.Download(t.Context(), msg("v", chat.Voice), out) == nil {
		t.Error("no error")
	}
	if list, _ := os.ReadDir(dir); len(list) != 0 || b.store.Size() != 0 {
		t.Error(list)
	}
}
