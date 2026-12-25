// Package cache keeps pictures, sounds and videos on disk, so they don't have to
// be downloaded again.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"tuigram/internal/chat"
)

// maxFile is the biggest file kept in one piece. Videos are kept in parts.
const maxFile = 64 << 20

// Store is a folder with a limited size. What wasn't used for longest goes
// first.
type Store struct {
	dir string

	mu    sync.Mutex
	limit int64 // 0 turns it off
	size  int64
	files map[string]entry
	// cleared counts calls of Clear, so that what was on its way then isn't
	// kept.
	cleared int
}

type entry struct {
	size int64
	used time.Time
}

// Only files with such names are ever deleted.
var (
	ours = regexp.MustCompile(`^[0-9a-f]{64}$`)
	part = regexp.MustCompile(`^new-[0-9]+$`)
	temp = regexp.MustCompile(`^tuigram-[0-9]+$`)
)

// Open uses dir, which is created if needed.
func Open(dir string, limit int64) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, limit: limit, files: map[string]entry{}}
	for _, e := range list {
		if part.MatchString(e.Name()) { // left over from a crash
			os.Remove(filepath.Join(dir, e.Name()))
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && ours.MatchString(e.Name()) {
			s.files[e.Name()] = entry{info.Size(), info.ModTime()}
			s.size += info.Size()
		}
	}
	s.trim()
	return s, nil
}

// Temp returns the folder in dir for files which are only needed for a while,
// without what a crash left there. The usual one, /tmp, is often in memory.
func Temp(dir string) (string, error) {
	dir = filepath.Join(dir, "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	list, err := os.ReadDir(dir)
	for _, e := range list {
		if temp.MatchString(e.Name()) {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return dir, err
}

// Size returns the bytes in use on disk.
func (s *Store) Size() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

// SetLimit changes the size. 0 turns the cache off.
func (s *Store) SetLimit(limit int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limit = limit
	s.trim()
}

// Clear deletes everything in the cache.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleared++
	var errs error
	for name := range s.files {
		errs = errors.Join(errs, s.remove(name))
	}
	return errs
}

func (s *Store) remove(name string) error {
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.size -= s.files[name].size
	delete(s.files, name)
	return nil
}

// trim makes room, and a little more so that it isn't needed every time.
func (s *Store) trim() {
	if s.size <= s.limit {
		return
	}
	names := make([]string, 0, len(s.files))
	for name := range s.files {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return s.files[a].used.Compare(s.files[b].used) })
	for _, name := range names {
		if s.size <= s.limit*9/10 {
			return
		}
		s.remove(name)
	}
}

func hash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// open returns a file from the cache, or nil.
func (s *Store) open(key string) *os.File {
	name := hash(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.files[name]
	if !ok {
		return nil
	}
	path := filepath.Join(s.dir, name)
	f, err := os.Open(path)
	if err == nil {
		if info, err2 := f.Stat(); err2 != nil || info.Size() != e.size {
			f.Close()
			err = errors.New("damaged")
		}
	}
	if err != nil {
		s.remove(name)
		return nil
	}
	if now := time.Now(); now.Sub(e.used) > time.Minute {
		s.files[name] = entry{e.size, now}
		os.Chtimes(path, now, now)
	}
	return f
}

func (s *Store) get(key string) []byte {
	f := s.open(key)
	if f == nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	return b
}

// state is whether the cache is on, and a mark for add.
func (s *Store) state() (on bool, mark int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.limit > 0, s.cleared
}

// create starts a new file, which add or drop has to finish.
func (s *Store) create() (*os.File, error) { return os.CreateTemp(s.dir, "new-") }

func drop(f *os.File) {
	f.Close()
	os.Remove(f.Name())
}

// add keeps a file from create, unless the cache was cleared since mark.
func (s *Store) add(key string, f *os.File, mark int) {
	info, err := f.Stat()
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name := hash(key)
	if mark != s.cleared || info.Size() > s.limit || info.Size() == 0 ||
		os.Rename(f.Name(), filepath.Join(s.dir, name)) != nil {
		os.Remove(f.Name())
		return
	}
	s.size += info.Size() - s.files[name].size
	s.files[name] = entry{info.Size(), time.Now()}
	s.trim()
}

func (s *Store) put(key string, data []byte, mark int) {
	f, err := s.create()
	if err != nil {
		return // it works without
	}
	if _, err := f.Write(data); err != nil {
		drop(f)
		return
	}
	s.add(key, f, mark)
}

// Backend answers from the cache when it can.
type Backend struct {
	chat.Backend
	store *Store
}

// Wrap puts the cache in front of a backend.
func Wrap(b chat.Backend, s *Store) *Backend { return &Backend{b, s} }

func (b *Backend) bytes(key string, load func() ([]byte, error)) ([]byte, error) {
	on, mark := b.store.state()
	if !on {
		return load()
	}
	if data := b.store.get(key); data != nil {
		return data, nil
	}
	data, err := load()
	if err == nil {
		b.store.put(key, data, mark)
	}
	return data, err
}

// Image keeps the small and the large picture of a message.
func (b *Backend) Image(ctx context.Context, m chat.Message, large bool) ([]byte, error) {
	load := func() ([]byte, error) { return b.Backend.Image(ctx, m, large) }
	if m.File == nil || m.File.Key == "" || m.File.Private {
		return load()
	}
	return b.bytes(fmt.Sprintf("image %s %t", m.File.Key, large), load)
}

// Avatar keeps profile photos. A new photo has another number.
func (b *Backend) Avatar(ctx context.Context, id, photo int64, large bool) ([]byte, error) {
	return b.bytes(fmt.Sprintf("avatar %d %d %t", id, photo, large), func() ([]byte, error) {
		return b.Backend.Avatar(ctx, id, photo, large)
	})
}

// Download keeps files which are played or shown, but not documents.
func (b *Backend) Download(ctx context.Context, m chat.Message, to io.WriterAt) error {
	on, mark := b.store.state()
	// Documents are only downloaded to be saved, so they'd be there twice.
	if f := m.File; !on || f == nil || f.Key == "" || f.Private || f.Kind == chat.Document || f.Size > maxFile {
		return b.Backend.Download(ctx, m, to)
	}
	key := "file " + m.File.Key
	if f := b.store.open(key); f != nil {
		defer f.Close()
		_, err := io.Copy(io.NewOffsetWriter(to, 0), f)
		return err
	}
	f, err := b.store.create()
	if err != nil {
		return b.Backend.Download(ctx, m, to)
	}
	if err := b.Backend.Download(ctx, m, f); err != nil {
		drop(f)
		return err
	}
	if _, err := io.Copy(io.NewOffsetWriter(to, 0), io.NewSectionReader(f, 0, 1<<62)); err != nil {
		drop(f)
		return err
	}
	b.store.add(key, f, mark)
	return nil
}

// Parts keeps every part on its own.
func (b *Backend) Parts(m chat.Message) (func(context.Context, int64, int) ([]byte, error), error) {
	parts, err := b.Backend.Parts(m)
	if err != nil || m.File.Key == "" || m.File.Private {
		return parts, err
	}
	return func(ctx context.Context, offset int64, limit int) ([]byte, error) {
		data, err := b.bytes(fmt.Sprintf("part %s %d %d", m.File.Key, offset, limit), func() ([]byte, error) {
			return parts(ctx, offset, limit)
		})
		return data, err
	}, nil
}
