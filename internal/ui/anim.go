package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/video"
)

// Clips take space and time, so few are kept, at a modest size, and they stop
// after a while. A window in the background plays nothing.
const (
	maxClips    = 3
	maxClipSide = 400
	maxBigSide  = 560
	maxClipSize = 12 << 20
	clipLoops   = 3
	minClipTime = 10 * time.Second
)

type clip struct {
	frames  *video.Clip // nil while loading or after an error
	loading bool
	started time.Time
	used    int
	big     bool // for the viewer
}

type (
	clipMsg struct {
		key    string
		frames *video.Clip
	}
	clipTickMsg struct{}
)

// frame returns the frame to show now, and whether the clip is still moving.
func (c *clip) frame(now time.Time, forever bool) (int, bool) {
	if c.frames == nil {
		return 0, false
	}
	at := now.Sub(c.started)
	length := time.Duration(c.frames.Len) * time.Second / video.FPS
	if c.frames.Len < 2 || (!forever && at > max(clipLoops*length, minClipTime)) {
		return 0, false
	}
	return int(at/(time.Second/video.FPS)) % c.frames.Len, true
}

func (m *Model) dropClip(key string) {
	if c := m.clips[key]; c != nil && c.frames != nil {
		c.frames.Close()
	}
	delete(m.clips, key)
}

// animate loads visible clips and keeps the screen moving while one plays.
func (m *Model) animate() tea.Cmd {
	if m.width < minWidth || m.height < minHeight || !m.termFocused || m.noMotion {
		return nil
	}
	var cmds []tea.Cmd
	moving, loading := false, 0
	for _, c := range m.clips {
		if c.loading {
			loading++
		}
	}
	for _, p := range m.placements() {
		if p.motion == nil {
			continue
		}
		if c := m.clips[p.clipKey()]; c != nil {
			c.used = m.tick
			_, on := c.frame(time.Now(), m.viewer != nil)
			moving = moving || on
		} else if loading == 0 { // one at a time
			loading++
			m.clips[p.clipKey()] = &clip{loading: true, used: m.tick, big: m.viewer != nil}
			cmds = append(cmds, m.loadClip(p))
		}
	}
	for key, c := range m.clips { // these take the most space
		if c.big && m.viewer == nil && !c.loading {
			m.dropClip(key)
		}
	}
	for len(m.clips) > maxClips {
		oldest, when := "", m.tick
		for key, c := range m.clips {
			if !c.loading && c.used < when {
				oldest, when = key, c.used
			}
		}
		if oldest == "" {
			break
		}
		m.dropClip(oldest)
	}
	if moving && !m.ticking {
		m.ticking = true
		cmds = append(cmds, tea.Tick(time.Second/video.FPS, func(time.Time) tea.Msg { return clipTickMsg{} }))
	}
	return tea.Batch(cmds...)
}

func (p placement) clipKey() string {
	return fmt.Sprintf("clip:%s:%dx%d", p.motion.File.Key, p.w, p.h)
}

func (m *Model) loadClip(p placement) tea.Cmd {
	msg, key := *p.motion, p.clipKey()
	limit := maxClipSide
	if m.viewer != nil {
		limit = maxBigSide
	}
	w, h := p.w*m.cell.w, p.h*m.cell.h
	if side := max(w, h); side > limit {
		w, h = max(1, w*limit/side), max(1, h*limit/side)
	}
	path, err := m.tempFor(msg.File, "clip")
	if err != nil {
		return func() tea.Msg { return clipMsg{key, nil} }
	}
	return func() tea.Msg {
		frames, err := m.fetchClip(msg, path, w, h)
		if err != nil {
			return clipMsg{key, nil} // the still picture stays
		}
		return clipMsg{key, frames}
	}
}

func (m *Model) fetchClip(msg chat.Message, path string, w, h int) (*video.Clip, error) {
	if msg.File.Size > maxClipSize {
		return nil, errors.New(tr("too big"))
	}
	ctx, cancel := context.WithTimeout(m.ctx, 2*time.Minute)
	defer cancel()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)
	if err := errors.Join(m.backend.Download(ctx, msg, f), f.Close()); err != nil {
		return nil, err
	}
	return video.Frames(ctx, path, msg.File.Motion, w, h)
}

func (m *Model) gotClip(msg clipMsg) {
	if c := m.clips[msg.key]; c != nil {
		c.loading, c.frames, c.started = false, msg.frames, time.Now()
	} else if msg.frames != nil {
		msg.frames.Close()
	}
}

// replay starts the clips of a message over.
func (m *Model) replay(msg *chat.Message) {
	if msg == nil || msg.File == nil || msg.File.Motion == "" {
		return
	}
	for _, p := range m.placements() {
		if p.motion != nil && p.motion.ID == msg.ID {
			if c := m.clips[p.clipKey()]; c != nil {
				c.started = time.Now()
			}
		}
	}
}
