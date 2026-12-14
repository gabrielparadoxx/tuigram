// Package stream lets players start on a file while it is still on its way. It
// fetches only the parts which are asked for, and a few after them.
package stream

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

const (
	// Block is the size of one request. Telegram wants offsets to be a
	// multiple of it.
	Block = 512 << 10

	ahead    = 3 // blocks fetched before they are needed
	parallel = 4
	tries    = 3
)

// Fetch returns limit bytes from offset, or less at the end of the file.
type Fetch func(ctx context.Context, offset int64, limit int) ([]byte, error)

// File is a file being fetched. What has arrived is kept on disk until Close.
type File struct {
	// URL is where players on this computer can read the file. It can't be
	// guessed.
	URL string

	ctx    context.Context
	cancel context.CancelFunc
	fetch  Fetch
	size   int64
	disk   *os.File
	server *http.Server
	slots  chan struct{}

	mu     sync.Mutex
	blocks map[int64]*block
}

type block struct {
	done chan struct{}
	err  error // set before done is closed
}

// Open makes a file of the given size available. path must not exist yet.
func Open(ctx context.Context, path string, size int64, fetch Fetch) (*File, error) {
	if size <= 0 {
		return nil, errors.New("the size of the file is unknown")
	}
	disk, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	os.Remove(path) // it lives on until it's closed, even if we crash
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		disk.Close()
		return nil, err
	}
	secret := "/" + rand.Text()
	f := &File{URL: fmt.Sprintf("http://%s%s", listener.Addr(), secret), fetch: fetch, size: size, disk: disk,
		slots: make(chan struct{}, parallel), blocks: map[int64]*block{}}
	f.ctx, f.cancel = context.WithCancel(ctx)
	f.server = &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0), // would end up on the screen
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != secret || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(readerAt{f, r.Context()}, 0, size))
		}),
	}
	go f.server.Serve(listener)
	return f, nil
}

// Close ends all reads and deletes what was fetched.
func (f *File) Close() {
	f.cancel()
	f.server.Close()
	f.disk.Close()
}

type readerAt struct {
	f   *File
	ctx context.Context
}

func (r readerAt) ReadAt(p []byte, off int64) (int, error) {
	f := r.f
	if off >= f.size {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), f.size-off))
	if n == 0 {
		return 0, nil
	}
	first, last := off/Block, (off+int64(n)-1)/Block
	for i := first; i <= last; i++ {
		b := f.want(i)
		for next := i + 1; next <= i+ahead && next*Block < f.size; next++ {
			f.want(next)
		}
		select {
		case <-b.done:
			if b.err != nil {
				return 0, b.err
			}
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case <-f.ctx.Done():
			return 0, f.ctx.Err()
		}
	}
	n, err := f.disk.ReadAt(p[:n], off)
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}

// want returns a block, and starts fetching it if nobody did. One which failed
// is tried again.
func (f *File) want(i int64) *block {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b := f.blocks[i]; b != nil {
		select {
		case <-b.done:
			if b.err == nil {
				return b
			}
		default:
			return b
		}
	}
	b := &block{done: make(chan struct{})}
	f.blocks[i] = b
	go func() {
		defer close(b.done)
		select {
		case f.slots <- struct{}{}:
			defer func() { <-f.slots }()
		case <-f.ctx.Done():
			b.err = f.ctx.Err()
			return
		}
		for range tries {
			if b.err = f.load(i * Block); b.err == nil || f.ctx.Err() != nil {
				return
			}
		}
	}()
	return b
}

func (f *File) load(off int64) error {
	ctx, cancel := context.WithTimeout(f.ctx, time.Minute)
	defer cancel()
	data, err := f.fetch(ctx, off, Block)
	if err != nil {
		return err
	}
	if want := min(Block, f.size-off); int64(len(data)) < want {
		return io.ErrUnexpectedEOF
	} else if int64(len(data)) > want {
		data = data[:want]
	}
	_, err = f.disk.WriteAt(data, off)
	return err
}
