package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"

	"tuigram/internal/secret"
)

// state says up to where we have got the updates. All of it is new on each
// start, except for secret chats: their messages come only once, so the place
// in their queue is kept on disk. The server forgets what is before it.
type state struct {
	path string
	// hold is asked before the place moves on, and says no while something
	// isn't saved yet.
	hold func() bool

	mu       sync.Mutex
	now      updates.State
	known    bool
	channels map[int64]int
}

var _ updates.StateStorage = (*state)(nil)

type savedState struct{ User, Qts, Date int64 }

// begin takes the current state from the server, and the place in the queue of
// secret chats from last time.
func (s *state) begin(ctx context.Context, api *tg.Client, user int64) error {
	remote, err := api.UpdatesGetState(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now, s.known, s.channels = updates.State{Pts: remote.Pts, Qts: remote.Qts, Date: remote.Date, Seq: remote.Seq}, true, map[int64]int{}
	var old savedState
	raw, err := os.ReadFile(s.path)
	if err == nil {
		err = json.Unmarshal(raw, &old)
	}
	if err == nil && old.User == user && old.Qts > 0 && old.Qts <= int64(remote.Qts) && old.Date > 0 && old.Date <= int64(remote.Date) {
		s.now.Qts, s.now.Date = int(old.Qts), int(old.Date)
	}
	return nil
}

func (s *state) save(user int64) error {
	if s.hold() {
		return nil
	}
	raw, err := json.Marshal(savedState{user, int64(s.now.Qts), int64(s.now.Date)})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return secret.WriteFile(s.path, raw)
}

func (s *state) GetState(context.Context, int64) (updates.State, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now, s.known, nil
}

// set changes the state, and saves it if the queue of secret chats moved.
func (s *state) set(user int64, change func(*updates.State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.known {
		return errors.New("there is no state yet")
	}
	old := s.now.Qts
	change(&s.now)
	if s.now.Qts != old {
		return s.save(user)
	}
	return nil
}

func (s *state) SetState(_ context.Context, user int64, n updates.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now, s.known, s.channels = n, true, map[int64]int{}
	return s.save(user)
}

func (s *state) SetPts(_ context.Context, user int64, n int) error {
	return s.set(user, func(x *updates.State) { x.Pts = n })
}

func (s *state) SetQts(_ context.Context, user int64, n int) error {
	return s.set(user, func(x *updates.State) { x.Qts = n })
}

func (s *state) SetDate(_ context.Context, user int64, n int) error {
	return s.set(user, func(x *updates.State) { x.Date = n })
}

func (s *state) SetSeq(_ context.Context, user int64, n int) error {
	return s.set(user, func(x *updates.State) { x.Seq = n })
}

func (s *state) SetDateSeq(_ context.Context, user int64, date, seq int) error {
	return s.set(user, func(x *updates.State) { x.Date, x.Seq = date, seq })
}

func (s *state) GetChannelPts(_ context.Context, _, id int64) (int, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.channels[id]
	return n, ok, nil
}

func (s *state) SetChannelPts(_ context.Context, _, id int64, n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.channels == nil {
		return errors.New("there is no state yet")
	}
	s.channels[id] = n
	return nil
}

func (s *state) ForEachChannels(ctx context.Context, _ int64, f func(context.Context, int64, int) error) error {
	return nil // they start fresh
}
