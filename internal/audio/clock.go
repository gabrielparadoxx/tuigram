package audio

import (
	"sync"
	"time"
)

// Clock stands in for a player when there is nothing to hear, such as in a
// video without sound. Its methods do the same as those of Playback.
type Clock struct {
	mu      sync.Mutex
	length  float64
	pos     float64 // at the time of since
	since   time.Time
	speed   float64
	paused  bool
	stopped bool
}

// NewClock starts a clock at a position in seconds.
func NewClock(length, start float64, set Settings) *Clock {
	return &Clock{length: length, pos: start, since: time.Now(), speed: set.Speed}
}

// settle moves pos to now. The caller holds the lock.
func (c *Clock) settle() {
	now := time.Now()
	if !c.paused {
		c.pos = min(c.length, c.pos+now.Sub(c.since).Seconds()*c.speed)
	}
	c.since = now
}

func (c *Clock) change(f func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	f()
	c.pos = min(max(0, c.pos), c.length)
	return nil
}

func (c *Clock) Toggle() error            { return c.change(func() { c.paused = !c.paused }) }
func (c *Clock) Seek(by int) error        { return c.change(func() { c.pos += float64(by) }) }
func (c *Clock) SeekTo(pos float64) error { return c.change(func() { c.pos = pos }) }
func (c *Clock) Set(s Settings)           { c.change(func() { c.speed = s.Speed }) }
func (c *Clock) Apply() error             { return nil }
func (c *Clock) Stop()                    { c.change(func() { c.stopped = true }) }
func (c *Clock) Failed() bool             { return false }

func (c *Clock) Done() (done bool) {
	c.change(func() { done = c.stopped || c.pos >= c.length })
	return done
}

// State returns where the clock is now.
func (c *Clock) State() (s State, err error) {
	c.change(func() { s = State{Pos: c.pos, Duration: c.length, Paused: c.paused} })
	return s, nil
}
