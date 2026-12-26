package telegram

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/gotd/td/session"

	"tuigram/internal/secret"
)

// sessionFile keeps the login. The library has one of its own, but that writes
// over the old file: if the power goes off meanwhile, the login is lost, and the
// secret chats with it.
type sessionFile struct {
	path string
	mu   sync.Mutex
}

var _ session.Storage = (*sessionFile)(nil)

func (f *sessionFile) LoadSession(context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	secret.Sweep(filepath.Dir(f.path)) // they would have the login too
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	return raw, err
}

func (f *sessionFile) StoreSession(_ context.Context, raw []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := f.path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // keep a link to a file elsewhere
	}
	return secret.WriteFile(path, raw)
}
