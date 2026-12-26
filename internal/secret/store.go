package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// StoreKeySize is the size of the key which protects the folder.
const StoreKeySize = 32

var (
	boxName  = regexp.MustCompile(`^(-?[0-9]+)\.chat$`)
	leftover = regexp.MustCompile(`^\.new-[0-9]+$`)
)

// Store keeps the chats on disk, encrypted: one file each.
type Store struct {
	dir  string
	aead cipher.AEAD
}

// HasChats reports whether there is anything in a folder.
func HasChats(dir string) bool {
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		if boxName.MatchString(e.Name()) {
			return true
		}
	}
	return false
}

// OpenStore uses a folder, which is created if needed.
func OpenStore(dir string, key []byte) (*Store, error) {
	if len(key) != StoreKeySize {
		return nil, errors.New("the key for the secret chats has the wrong size")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	return &Store{dir, aead}, err
}

func (s *Store) path(id int) string { return filepath.Join(s.dir, strconv.Itoa(id)+".chat") }

// Load reads all chats. Those it can't read are in the error, and stay there.
func (s *Store) Load() ([]*Chat, error) {
	list, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []*Chat
	var errs error
	for _, e := range list {
		name := boxName.FindStringSubmatch(e.Name())
		if name == nil {
			continue
		}
		c, err := s.read(e.Name())
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		out = append(out, c)
	}
	return out, errs
}

func (s *Store) read(name string) (*Chat, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return nil, err
	}
	n := s.aead.NonceSize()
	if len(raw) < n {
		return nil, errors.New("the file is damaged")
	}
	// The name is part of it, so that files can't be swapped.
	data, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(name))
	if err != nil {
		return nil, errors.New("the file is damaged or belongs to another key")
	}
	defer clear(data)
	c := new(Chat)
	return c, json.Unmarshal(data, c)
}

// Save writes a chat. The old file stays until the new one is complete.
func (s *Store) Save(c *Chat) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	defer clear(data)
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	path := s.path(c.ID)
	return WriteFile(path, s.aead.Seal(nonce, nonce, data, []byte(filepath.Base(path))))
}

// Remove deletes a chat.
func (s *Store) Remove(id int) error {
	if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// WriteFile replaces a file safely, also if the power goes off.
func WriteFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// Sweep removes what a crash left behind.
func (s *Store) Sweep() { Sweep(s.dir) }

// Sweep removes what WriteFile left in a folder when it was interrupted.
func Sweep(dir string) {
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		if !leftover.MatchString(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > time.Minute {
			os.Remove(path)
		}
	}
}
