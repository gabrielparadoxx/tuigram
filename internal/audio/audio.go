// Package audio plays and records sound with mpv and ffmpeg.
package audio

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Playback is a running player.
type Playback struct {
	cmd  *exec.Cmd
	done chan struct{}

	mu   sync.Mutex
	conn net.Conn
	in   *bufio.Reader
	next int

	settings atomic.Pointer[Settings]
	applying sync.Mutex
}

// MaxVolume is louder than the file, which helps with quiet voice messages.
const MaxVolume = 130

type Settings struct {
	Speed  float64
	Volume int // percent
}

type State struct {
	Pos, Duration float64 // seconds
	Paused        bool
	// Waiting is set while the player has no data to go on.
	Waiting bool
	// Unknown means that Pos isn't known, at the start and the very end.
	Unknown bool
}

// Play plays a file, and deletes it afterwards. The control socket is created
// at socket.
func Play(ctx context.Context, path, socket string, set Settings) (*Playback, error) {
	return play(ctx, socket, set, func() { os.Remove(path) }, "--", path)
}

// PlayStream plays the sound of a video from internal/stream.
func PlayStream(ctx context.Context, s Stream, socket string, start float64, set Settings) (*Playback, error) {
	args, err := s.args(start)
	if err != nil {
		return nil, err
	}
	return play(ctx, socket, set, func() {}, args...)
}

// Stream is a file which is still on its way, on our own server.
type Stream struct{ URL, Container string }

func (s Stream) args(start float64) ([]string, error) {
	// The format is forced, as the file comes from someone else and could
	// otherwise pose as a playlist. It can't open anything besides itself.
	format, ok := map[string]string{"mp4": "mov", "webm": "matroska"}[s.Container]
	if !ok || !strings.HasPrefix(s.URL, "http://127.0.0.1:") {
		return nil, errors.New("can't play this kind of file")
	}
	return []string{"--demuxer-lavf-format=" + format, fmt.Sprintf("--start=%.3f", start), "--hr-seek=yes", "--http-proxy=",
		// Not much more is fetched than what is watched.
		"--cache-secs=10", "--demuxer-max-bytes=32MiB", "--", s.URL}, nil
}

// containers are the kinds of files which are played, as ffmpeg calls them. All
// of them have the sound or video in them, unlike playlists.
const containers = "aac,ac3,aiff,amr,ape,asf,au,avi,caf,dsf,dts,eac3,flac,flv,matroska,mov,mp3,mpc,mpc8,mpeg,mpegts,ogg,tta,w64,wav,wv"

// safe keeps a file from someone else from acting as a playlist, loading other
// files or reaching the network.
var safe = []string{"--no-terminal", "--keep-open=no", "--demuxer=lavf",
	"--demuxer-lavf-o=protocol_whitelist=[file],format_whitelist=[" + containers + "]",
	"--ytdl=no", "--load-scripts=no", "--audio-file-auto=no", "--cover-art-auto=no", "--sub-auto=no"}

func mpv(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "mpv", append(slices.Clone(safe), args...)...)
	cmd.Env = append(os.Environ(), "http_proxy=", "no_proxy=127.0.0.1") // a proxy can't reach us
	return cmd
}

func play(ctx context.Context, socket string, set Settings, cleanup func(), args ...string) (*Playback, error) {
	os.Remove(socket)
	cmd := mpv(ctx, append([]string{"--video=no", "--input-ipc-server=" + socket,
		fmt.Sprintf("--speed=%g", set.Speed), fmt.Sprintf("--volume=%d", set.Volume), "--volume-max=" + fmt.Sprint(MaxVolume)}, args...)...)
	if err := cmd.Start(); err != nil {
		cleanup()
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("mpv isn't installed")
		}
		return nil, err
	}
	p := &Playback{cmd: cmd, done: make(chan struct{})}
	p.Set(set)
	go func() {
		cmd.Wait()
		cleanup()
		os.Remove(socket)
		close(p.done)
	}()
	deadline := time.After(5 * time.Second)
	for {
		conn, err := net.Dial("unix", socket)
		if err == nil {
			p.conn, p.in = conn, bufio.NewReader(conn)
			return p, nil
		}
		select {
		case <-p.done:
			// Very short sounds may be over already.
			if cmd.ProcessState.Success() {
				return p, nil
			}
			return nil, errors.New("mpv can't play this file")
		case <-deadline:
			p.Stop()
			return nil, errors.New("mpv doesn't respond")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Watch shows a video in its own window until it's closed.
func Watch(ctx context.Context, path, title string) error {
	return watch(ctx, title, "--", path)
}

// WatchStream is Watch for a video from internal/stream.
func WatchStream(ctx context.Context, s Stream, title string, start float64) error {
	args, err := s.args(start)
	if err != nil {
		return err
	}
	return watch(ctx, title, args...)
}

func watch(ctx context.Context, title string, args ...string) error {
	cmd := mpv(ctx, append([]string{"--force-window=immediate", "--title=" + strings.ReplaceAll(title, "$", "") + " - tuigram"}, args...)...)
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("mpv isn't installed")
	}
	if err != nil && ctx.Err() == nil {
		return errors.New("mpv can't play this video")
	}
	return nil
}

// Stop ends the player and waits until it's gone.
func (p *Playback) Stop() {
	p.cmd.Process.Kill()
	<-p.done
	if p.conn != nil {
		p.conn.Close()
	}
}

// Done reports whether the player has ended.
func (p *Playback) Done() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// Failed reports whether playing ended because of a problem.
func (p *Playback) Failed() bool { return p.Done() && !p.cmd.ProcessState.Success() }

// Toggle pauses, or goes on.
func (p *Playback) Toggle() error { _, err := p.command("cycle", "pause"); return err }

// Seek moves by some seconds, back if negative.
func (p *Playback) Seek(seconds int) error {
	_, err := p.command("seek", seconds, "relative")
	return err
}

// SeekTo goes to a position in seconds.
func (p *Playback) SeekTo(pos float64) error {
	_, err := p.command("seek", pos, "absolute+exact")
	return err
}

// Set chooses the settings for the next Apply. It never waits.
func (p *Playback) Set(s Settings) { p.settings.Store(&s) }

// Apply sends the newest settings, so it doesn't matter in which order several
// calls run.
func (p *Playback) Apply() error {
	p.applying.Lock()
	defer p.applying.Unlock()
	s := p.settings.Load()
	_, err := p.command("set_property", "speed", s.Speed)
	_, err2 := p.command("set_property", "volume", s.Volume)
	return errors.Join(err, err2)
}

// State asks the player where it is.
func (p *Playback) State() (s State, err error) {
	get := func(name string, to any) {
		if raw, e := p.command("get_property", name); e == nil {
			json.Unmarshal(raw, to)
		} else if name == "pause" {
			err = e
		} else if name == "time-pos" {
			s.Unknown = true
		}
	}
	// Position and length are unknown for a moment at the start.
	get("time-pos", &s.Pos)
	get("duration", &s.Duration)
	get("pause", &s.Paused)
	get("core-idle", &s.Waiting)
	s.Waiting = s.Waiting && !s.Paused
	return s, err
}

func (p *Playback) command(args ...any) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil {
		return nil, errors.New("not playing")
	}
	p.next++
	p.conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := json.NewEncoder(p.conn).Encode(map[string]any{"command": args, "request_id": p.next}); err != nil {
		return nil, err
	}
	for {
		line, err := p.in.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var r struct {
			ID    int             `json:"request_id"`
			Error string          `json:"error"`
			Data  json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &r) != nil || r.ID != p.next {
			continue // an event
		}
		if r.Error != "success" {
			return nil, errors.New(r.Error)
		}
		return r.Data, nil
	}
}

// Recording is a voice message being recorded.
type Recording struct {
	Path    string
	Started time.Time
	cmd     *exec.Cmd
	done    chan error
}

// Record starts recording the default microphone.
func Record(ctx context.Context, path string) (*Recording, error) {
	return record(ctx, path, "-f", "pulse", "-i", "default")
}

func record(ctx context.Context, path string, input ...string) (*Recording, error) {
	args := append([]string{"-v", "error", "-nostdin", "-y"}, input...)
	args = append(args, "-ac", "1", "-ar", "48000", "-c:a", "libopus", "-b:a", "32k", "-application", "voip", "-f", "ogg", path)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("ffmpeg isn't installed")
		}
		return nil, err
	}
	r := &Recording{Path: path, Started: time.Now(), cmd: cmd, done: make(chan error, 1)}
	go func() { r.done <- cmd.Wait() }()
	return r, nil
}

// Finish stops recording and returns the length in seconds.
func (r *Recording) Finish() (int, error) {
	length := time.Since(r.Started)
	select {
	case err := <-r.done: // it stopped by itself
		return 0, fmt.Errorf("the microphone isn't available (%v)", err)
	default:
	}
	r.cmd.Process.Signal(syscall.SIGINT) // lets ffmpeg complete the file
	select {
	case <-r.done:
	case <-time.After(3 * time.Second):
		r.cmd.Process.Kill()
		return 0, errors.New("recording didn't stop")
	}
	if info, err := os.Stat(r.Path); err != nil || info.Size() == 0 {
		return 0, errors.New("nothing was recorded")
	}
	return max(1, int(length.Seconds()+0.5)), nil
}

// Cancel stops recording and deletes the file.
func (r *Recording) Cancel() {
	r.cmd.Process.Kill()
	os.Remove(r.Path)
}
