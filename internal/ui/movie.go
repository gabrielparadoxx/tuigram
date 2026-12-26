package ui

import (
	"context"
	"fmt"
	"image"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/audio"
	"tuigram/internal/chat"
	"tuigram/internal/stream"
	"tuigram/internal/video"
)

const (
	// Every picture is sent to the terminal anew, so big ones are shown less
	// often, and there is a limit.
	movieFPS     = 24
	movieBigFPS  = 15
	moviePixels  = 300_000 // above this it counts as big
	maxMovieArea = 800_000

	// restartDelay keeps a held arrow key from starting many decoders.
	restartDelay = 200 * time.Millisecond
)

// movie is a video playing in the viewer. The sound, or a clock if there is
// none, says which picture to show.
type movie struct {
	msg    chat.Message
	cancel context.CancelFunc // for loading
	// inline is set for a round video, which plays in its place in the chat.
	inline bool
	ring   *ring // for drawing it

	// These are set once it's loaded.
	file *stream.File
	src  video.Source
	info video.Info

	dec        *video.Decoder
	cols, rows int // the size decoded for
	started    time.Time
	from       float64 // where the decoder started
	stale      bool    // the decoder has to start again from another position
	waiting    bool    // for the first picture from the decoder
	img        *image.RGBA
	shown      int // counts pictures
	ticking    bool
	asOf       time.Time // when the position was true
}

type movieTickMsg struct{ movie *movie }

// now is the position of what is playing.
func (p *playing) now() float64 {
	if p.movie == nil || p.state.Paused || p.state.Waiting || p.movie.asOf.IsZero() {
		return p.state.Pos
	}
	pos := p.state.Pos + time.Since(p.movie.asOf).Seconds()*p.speed
	return min(pos, max(p.state.Pos, p.state.Duration))
}

// close ends everything that belongs to it.
func (p *playing) close() {
	if p.movie != nil {
		p.movie.cancel()
		if p.movie.dec != nil {
			p.movie.dec.Stop()
		}
		if p.movie.file != nil {
			p.movie.file.Close()
		}
	}
	if p.sound != nil {
		go p.sound.Stop()
	}
}

// inViewer reports whether the video in the viewer is playing or loading.
func (m *Model) inViewer() bool {
	p, v := m.play, m.viewer
	return p != nil && p.movie != nil && v != nil && v.ID == p.msgID && v.ChatID == p.chatID
}

// watch plays a video in the viewer, from the first moments of the download.
func (m *Model) watch(msg chat.Message) tea.Cmd {
	if msg.File.Container == "" || msg.File.Size == 0 {
		return m.watchOutside(msg, 0)
	}
	return m.startMovie(msg, false)
}

// startMovie plays a video in the viewer, or in its place in the chat.
func (m *Model) startMovie(msg chat.Message, inline bool) tea.Cmd {
	m.stopSound()
	path, err := m.temp("video")
	if err != nil {
		return m.fail(tr("Couldn't play this"), err)
	}
	ctx, cancel := context.WithCancel(m.ctx)
	mv := &movie{msg: msg, cancel: cancel, inline: inline}
	p := &playing{msgID: msg.ID, chatID: msg.ChatID, name: msg.Sender, movie: mv, speed: m.sound.Speed}
	p.state.Duration = float64(msg.File.Duration)
	if !inline {
		m.viewer = &msg
	}
	m.setPlay(p)
	set := m.sound
	return func() tea.Msg {
		file, err := m.stream(msg, path)
		if err != nil {
			return playMsg{play: p, err: err}
		}
		src := video.Source{URL: file.URL, Container: msg.File.Container}
		info, err := video.ProbeSource(ctx, src)
		var sound player
		if err == nil {
			sound, err = startSound(m.ctx, src, info, path+".ctl", 0, set)
		}
		if err != nil {
			file.Close()
			return playMsg{play: p, err: err}
		}
		return playMsg{play: p, sound: sound, file: file, src: src, info: info}
	}
}

func startSound(ctx context.Context, src video.Source, info video.Info, socket string, from float64, set audio.Settings) (player, error) {
	if !info.Audio {
		return audio.NewClock(info.Length, from, set), nil
	}
	s, err := audio.PlayStream(ctx, audio.Stream(src), socket, from, set)
	if err != nil {
		return nil, err // not s, which wouldn't compare as nil
	}
	return s, nil
}

func (m *Model) stream(msg chat.Message, path string) (*stream.File, error) {
	parts, err := m.backend.Parts(msg)
	if err != nil {
		return nil, err
	}
	return stream.Open(m.ctx, path, msg.File.Size, parts)
}

// watchOutside plays a video in a window of its own.
func (m *Model) watchOutside(msg chat.Message, from float64) tea.Cmd {
	if msg.File.Container == "" || msg.File.Size == 0 {
		return m.watchWhole(msg)
	}
	path, err := m.temp("video")
	if err != nil {
		return m.fail(tr("Couldn't play this"), err)
	}
	return func() tea.Msg {
		file, err := m.stream(msg, path)
		if err == nil {
			defer file.Close()
			err = audio.WatchStream(m.ctx, audio.Stream{URL: file.URL, Container: msg.File.Container}, msg.Sender, from)
		}
		return doneMsg{problem: tr("Couldn't play this"), err: err}
	}
}

// moveOutside continues the video of the viewer in a window.
func (m *Model) moveOutside() tea.Cmd {
	msg, from := *m.viewer, 0.0
	if m.inViewer() {
		from = m.play.now()
		m.stopSound()
	}
	m.viewer = nil
	return m.watchOutside(msg, from)
}

// movieBox is the size of the video in cells.
func (m *Model) movieBox(mv *movie) (cols, rows int) {
	if mv.inline {
		return m.roundBox(mv)
	}
	w, h := mv.msg.File.W, mv.msg.File.H
	if mv.info.W > 0 {
		w, h = mv.info.W, mv.info.H
	}
	inner := m.inner()
	cols, rows = m.cell.fit(w, h, inner.Dx(), inner.Dy())
	if area := cols * m.cell.w * rows * m.cell.h; area > maxMovieArea {
		shrink := math.Sqrt(maxMovieArea / float64(area))
		cols, rows = m.cell.fit(w, h, max(1, int(float64(cols)*shrink)), max(1, int(float64(rows)*shrink)))
	}
	return cols, rows
}

func (m *Model) movieRate(mv *movie) int {
	if mv.cols*m.cell.w*mv.rows*m.cell.h > moviePixels {
		return movieBigFPS
	}
	return movieFPS
}

// project keeps the picture in step with the sound. It runs after every
// update.
func (m *Model) project() tea.Cmd {
	p := m.play
	if p == nil || p.movie == nil {
		return nil
	}
	if !m.inViewer() && !m.inPlace() { // it was closed, in one way or another
		m.stopSound()
		return nil
	}
	mv := p.movie
	if p.sound == nil {
		return nil // loading
	}
	cols, rows := m.movieBox(mv)
	if cols < 1 || rows < 1 {
		return nil
	}
	if cols != mv.cols || rows != mv.rows {
		mv.cols, mv.rows, mv.stale = cols, rows, true
	}
	var cmd tea.Cmd
	if mv.stale && time.Since(mv.started) > restartDelay {
		if mv.dec != nil {
			mv.dec.Stop()
		}
		mv.stale, mv.waiting, mv.started = false, true, time.Now()
		var err error
		mv.from = p.now()
		mv.dec, err = video.Decode(m.ctx, mv.src, mv.from, cols*m.cell.w, rows*m.cell.h, m.movieRate(mv))
		if err != nil {
			m.stopSound()
			return m.fail(tr("Couldn't play this"), err)
		}
	}
	if mv.dec != nil && !mv.stale {
		pos := p.now()
		if mv.waiting {
			// The first picture will do. After skipping, the player may turn out
			// to be a bit before it, and would never get there while paused.
			pos = max(pos, mv.from) + 1/float64(m.movieRate(mv))
		}
		if img := mv.dec.Take(pos); img != nil {
			if mv.inline {
				img = mv.rounded(img, pos/max(1, p.state.Duration))
			}
			mv.img, mv.waiting = img, false
			mv.shown++
		}
		if mv.dec.Ended() {
			mv.waiting = false
		}
	}
	if !mv.ticking && (!p.state.Paused || mv.stale || mv.waiting) {
		mv.ticking = true
		cmd = tea.Tick(time.Second/time.Duration(m.movieRate(mv)), func(time.Time) tea.Msg { return movieTickMsg{mv} })
	}
	return cmd
}

// outlast lets the pictures go on if the sound is shorter. It reports whether
// there was something left.
func (p *playing) outlast() bool {
	mv := p.movie
	if mv == nil || mv.file == nil || p.sound.Failed() {
		return false
	}
	pos := p.now()
	if _, clock := p.sound.(*audio.Clock); clock || mv.info.Length-pos < 1 {
		return false
	}
	go p.sound.Stop()
	p.sound = audio.NewClock(mv.info.Length, pos, audio.Settings{Speed: p.speed})
	return true
}

// moviePlacement is where the video is drawn.
func (m *Model) movieImage() (tea.Image, bool) {
	if !m.inViewer() || m.play.movie.img == nil {
		return tea.Image{}, false
	}
	mv, inner := m.play.movie, m.inner()
	cols, rows := m.movieBox(mv)
	return tea.Image{Image: mv.img, Key: fmt.Sprintf("movie:%s#%d", mv.msg.File.Key, mv.shown),
		X: inner.Min.X + (inner.Dx()-cols)/2, Y: inner.Min.Y + (inner.Dy()-rows)/2, Width: cols, Height: rows, Clip: &inner}, true
}

// keyMovie handles the keys for a video in the viewer.
func (m *Model) keyMovie(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch k.String() {
	case "space", "enter", "o":
		return m.toggleMovie(), true
	case "w":
		return m.moveOutside(), true
	}
	if !m.inViewer() {
		return nil, false
	}
	switch k.String() {
	case "left", "h", "[":
		return m.seekSound(-seekStep), true
	case "right", "l", "]":
		return m.seekSound(seekStep), true
	case "up", "k":
		return m.changeVolume(volumeStep), true
	case "down", "j":
		return m.changeVolume(-volumeStep), true
	}
	return nil, false
}

// toggleMovie pauses or continues, or plays it again after the end.
func (m *Model) toggleMovie() tea.Cmd {
	if m.inViewer() {
		return m.toggleSound()
	}
	return m.watch(*m.viewer)
}
