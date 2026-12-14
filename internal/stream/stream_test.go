package stream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func open(t *testing.T, data []byte, fetch Fetch) *File {
	t.Helper()
	f, err := Open(t.Context(), filepath.Join(t.TempDir(), "f"), int64(len(data)), fetch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func get(t *testing.T, url, ranges string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if ranges != "" {
		req.Header.Set("Range", ranges)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestStream(t *testing.T) {
	data := make([]byte, 20*Block+1234)
	rand.New(rand.NewSource(1)).Read(data)
	var calls, failed atomic.Int32
	f := open(t, data, func(_ context.Context, off int64, limit int) ([]byte, error) {
		if off%Block != 0 || limit != Block {
			t.Error("unaligned request", off, limit)
		}
		if failed.Add(1) == 1 {
			return nil, errors.New("a hiccup")
		}
		calls.Add(1)
		return data[off:min(off+int64(limit), int64(len(data)))], nil
	})
	if code, b := get(t, f.URL, "bytes=10485000-10486000"); code != 206 || !bytes.Equal(b, data[10485000:10486001]) {
		t.Error("wrong part", code, len(b))
	}
	if n := calls.Load(); n > 6 {
		t.Error("fetched too much for a small part:", n)
	}
	if code, b := get(t, f.URL, ""); code != 200 || !bytes.Equal(b, data) {
		t.Error("wrong file", code, len(b))
	}
	if n := calls.Load(); n != 21 {
		t.Error("blocks fetched more than once:", n)
	}
	if code, _ := get(t, f.URL[:strings.LastIndex(f.URL, "/")]+"/guess", ""); code != 404 {
		t.Error("readable without the secret")
	}
}

func TestCloseEndsWaitingReads(t *testing.T) {
	started := make(chan struct{}, 10)
	f := open(t, make([]byte, Block), func(ctx context.Context, _ int64, _ int) ([]byte, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if res, err := http.Get(f.URL); err == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
	}()
	<-started
	f.Close()
	<-done
}
