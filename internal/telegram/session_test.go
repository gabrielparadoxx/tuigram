package telegram

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/session"
)

func TestSessionFile(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	path := filepath.Join(dir, "session.json")
	f := &sessionFile{path: path}
	if _, err := f.LoadSession(ctx); !errors.Is(err, session.ErrNotFound) {
		t.Fatal("no login should look like that:", err)
	}
	if err := f.StoreSession(ctx, []byte("old")); err != nil {
		t.Fatal(err)
	}
	// Another name for the same file shows whether it's written over.
	other := filepath.Join(dir, "other")
	if err := os.Link(path, other); err != nil {
		t.Skip(err)
	}
	if err := f.StoreSession(ctx, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(other); string(raw) != "old" {
		t.Errorf("a crash would damage the login: %q", raw)
	}
	if raw, err := f.LoadSession(ctx); err != nil || string(raw) != "new" {
		t.Errorf("%q %v", raw, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Error("others can read the login", info, err)
	}
}

func TestSessionFileLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	left, mine := filepath.Join(dir, ".new-123"), filepath.Join(dir, ".new-notes")
	for _, path := range []string{left, mine} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		long := time.Now().Add(-time.Hour)
		os.Chtimes(path, long, long)
	}
	(&sessionFile{path: filepath.Join(dir, "session.json")}).LoadSession(t.Context())
	if _, err := os.Stat(left); err == nil {
		t.Error("a login from a crash is still there")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("deleted a file of someone else")
	}
}

func TestSessionFileKeepsALink(t *testing.T) {
	dir, elsewhere := t.TempDir(), filepath.Join(t.TempDir(), "real.json")
	if err := os.WriteFile(elsewhere, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "session.json")
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Skip(err)
	}
	if err := (&sessionFile{path: path}).StoreSession(t.Context(), []byte("new")); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(elsewhere); string(raw) != "new" {
		t.Errorf("%q", raw)
	}
}
