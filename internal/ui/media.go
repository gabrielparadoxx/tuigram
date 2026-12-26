package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/audio"
	"tuigram/internal/chat"
	"tuigram/internal/stream"
	"tuigram/internal/video"
)

// Large files may take a while.
const transferTimeout = 30 * time.Minute

type (
	profileView struct {
		back   *menu // where it was opened, or nil
		counts map[chat.SharedKind]int
		photos []chat.Message // the current one first
		photo  int            // the one in view
		// Where the cursor was when the text was last scrolled to it.
		lastCursor, lastHeight int
		cursor, top            int
		id                     int64
		data                   chat.Profile
		loading                bool
		err                    error
	}
	profileMsg struct {
		view *profileView
		data chat.Profile
		err  error
	}

	// player makes the sound: an audio.Playback or an audio.Clock.
	player interface {
		Toggle() error
		Seek(seconds int) error
		SeekTo(pos float64) error
		Set(audio.Settings)
		Apply() error
		State() (audio.State, error)
		Stop()
		Done() bool
		Failed() bool
	}

	// playing is the sound or video being played or loaded.
	playing struct {
		msgID  int
		chatID int64
		name   string
		kind   chat.FileKind
		// list is where it was started from, for the next and previous ones.
		list  func() []chat.Message
		sound player // nil while loading
		movie *movie // nil for sounds
		speed float64
		state audio.State
		// changes counts what we did to it, to ignore older answers.
		changes int
	}
	playMsg struct {
		play  *playing
		sound player
		err   error
		// For videos.
		file *stream.File
		src  video.Source
		info video.Info
	}
	playTickMsg  struct{ play *playing }
	playStateMsg struct {
		play  *playing
		state audio.State
		done  bool
		// changes is from when the state was asked for.
		changes int
	}

	recording struct {
		topic   int
		chatID  int64
		replyTo int
		quote   *chat.Excerpt
		rec     *audio.Recording
	}
	recordTickMsg struct{ rec *recording }
	recordedMsg   struct {
		rec     *recording
		seconds int
		err     error
	}

	savedMsg struct {
		path string
		err  error
	}
	pastedMsg struct {
		chatID int64
		path   string
		err    error
	}
	// browsedMsg has an empty path if the window was closed.
	browsedMsg struct {
		paths []string
		dir   bool
		done  func([]string) tea.Cmd
		err   error
	}
)

// temp returns a path for a new file in a private folder, which is removed on
// exit.
func (m *Model) temp(name string) (string, error) {
	if m.tempDir == "" {
		parent := m.opts.TempDir
		if len(parent) > 60 {
			parent = "" // sockets go there too, and their names can't be long
		}
		dir, err := os.MkdirTemp(parent, "tuigram-")
		if err != nil {
			return "", err
		}
		m.tempDir = dir
	}
	return m.tempIn(m.tempDir, name), nil
}

func (m *Model) tempIn(dir, name string) string {
	m.tempCount++
	return filepath.Join(dir, fmt.Sprintf("%d-%s", m.tempCount, name))
}

func (m *Model) cleanup() {
	if p := m.play; p != nil {
		if p.sound != nil {
			p.sound.Stop() // wait for it
		}
		p.close()
	}
	if m.record != nil {
		m.record.rec.Cancel()
	}
	if m.tempDir != "" {
		os.RemoveAll(m.tempDir)
	}
	if m.privateDir != "" {
		os.RemoveAll(m.privateDir)
	}
}

// Profiles.

type countsMsg struct {
	view   *profileView
	counts map[chat.SharedKind]int
}

func (m *Model) openProfile(id int64) tea.Cmd {
	if c := m.chat(id); c != nil && c.Secret != nil {
		return m.secretMenu(c)
	}
	if id == 0 {
		return nil
	}
	v := &profileView{id: id, loading: true}
	if c := m.chat(id); c != nil {
		v.data = chat.Profile{ID: id, Name: c.Name, Kind: c.Kind, PhotoID: c.PhotoID}
	}
	if old := m.profile; old != nil && old.id == id { // shown anew after a change
		v.data, v.counts, v.cursor, v.top = old.data, old.counts, old.cursor, old.top
		v.lastCursor, v.lastHeight = old.lastCursor, old.lastHeight
		v.back = old.back
	}
	m.profile = v
	return tea.Batch(m.loadPhotos(v), func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		data, err := m.backend.Profile(ctx, id)
		return profileMsg{v, data, err}
	}, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		counts, err := m.backend.SharedCounts(ctx, id)
		if err != nil {
			return nil // the rest of the profile is still useful
		}
		return countsMsg{v, counts}
	})
}

func (m *Model) gotProfile(msg profileMsg) {
	msg.view.loading, msg.view.err = false, msg.err
	if msg.err == nil {
		msg.view.data = msg.data
	}
}

func (p *profileView) leave() string {
	if p.back != nil {
		return tr("back")
	}
	return tr("close")
}

// closeProfile goes back to the menu it was opened from, if any.
func (m *Model) closeProfile() { m.menu, m.profile = m.profile.back, nil }

func (m *Model) keyProfile(k tea.KeyPressMsg) tea.Cmd {
	p, items := m.profile, m.profileItems()
	switch k.String() {
	case "left", "right":
		if len(p.photos) > 1 {
			m.flip(map[string]int{"left": -1, "right": 1}[k.String()])
		} else if k.String() == "left" {
			m.closeProfile()
		}
	case "o":
		return m.enlargePhoto()
	case "esc", "q", "p", "h":
		m.closeProfile()
	case "u":
		return m.openProfileMembers()
	case "j", "down":
		p.cursor = min(p.cursor+1, max(0, len(items)-1))
	case "k", "up":
		p.cursor = max(p.cursor-1, 0)
	case "g", "home":
		p.cursor = 0
	case "G", "end":
		p.cursor = max(0, len(items)-1)
	case "enter", "space":
		if p.cursor < len(items) {
			return items[p.cursor].run()
		}
	}
	return nil
}

func (m *Model) openProfileMembers() tea.Cmd {
	id := m.profile.id
	m.profile = nil
	return m.openMembers(id)
}

// profileSize is the size of the big picture in cells.
func (m *Model) profileSize() (cols, rows int) {
	width := m.width - m.sidebarWidth() - 4
	return m.cell.fit(1, 1, min(32, width/2), max(4, min(16, m.bodyHeight()-9)))
}

func (m *Model) profilePane(width, height int) []string {
	p := m.profile
	d := p.data
	left, photoRows := 0, 0
	if d.PhotoID != 0 {
		left, photoRows = m.profileSize()
		left += 2
	}
	textWidth := width - 4 - left

	var rows []string
	add := func(label, value string) {
		if value == "" {
			return
		}
		if label != "" {
			label = sDim.Render(pad(fit(label, 10), 10))
		}
		rows = append(rows, label+sText.Render(fit(value, textWidth-10)))
	}
	if d.Name != "" {
		rows = append(rows, sAccent.Bold(true).Render(fit(d.Name, textWidth)))
	}
	switch {
	case d.Status == tr("online"):
		rows = append(rows, sGreen.Render(shown(tr("● online"))))
	case d.Status != "":
		rows = append(rows, sDim.Render(fit(d.Status, textWidth)))
	case d.Kind != chat.User:
		rows = append(rows, sDim.Render(shown(map[chat.Kind]string{chat.Bot: tr("bot"), chat.Group: tr("group"), chat.Channel: tr("channel")}[d.Kind])))
	}
	rows = append(rows, "")
	if d.Username != "" {
		add(tr("username"), "@"+d.Username)
	}
	add(tr("phone"), d.Phone)
	add(tr("birthday"), d.Birthday)
	if d.Members > 0 {
		members := fmt.Sprint(d.Members)
		if d.Online > 0 {
			members += trf(", %d online", d.Online)
		}
		add(tr("members"), members)
	}

	if d.Bio != "" {
		rows = append(rows, "")
		for _, l := range wrapShown(d.Bio, textWidth) {
			rows = append(rows, sSubtext.Render(l))
		}
	}
	switch {
	case p.loading:
		rows = append(rows, "", sDim.Render(shown(tr("loading…"))))
	case p.err != nil:
		rows = append(rows, "", sRed.Render(fit(chat.CleanLine(tr(p.err.Error())), textWidth)))
	}
	rows = append(rows, "")
	items := m.profileItems()
	p.cursor = min(p.cursor, max(0, len(items)-1))
	first := len(rows) // the row of the first item
	for i, it := range items {
		style := sText
		if it.danger {
			style = sRed
		}
		if i == p.cursor {
			style = style.Background(cRow).Bold(true)
		}
		rows = append(rows, style.Render(pad(" "+fit(it.label, textWidth-1), textWidth)))
	}

	// Only the text scrolls, so that the cursor stays visible.
	space := max(1, height-3)
	if p.cursor != p.lastCursor || m.height != p.lastHeight { // else it may be scrolled away
		p.lastCursor, p.lastHeight = p.cursor, m.height
		if p.cursor == 0 {
			p.top = 0
		}
		at := first + p.cursor
		p.top = max(min(p.top, at), at-space+1)
	}
	p.top = min(max(0, p.top), max(0, len(rows)-space))
	m.paneBar("profile", 2, space, len(rows), space, p.top, func(top int) tea.Cmd { p.top = top; return nil })
	shown := rows[p.top:min(len(rows), p.top+space)]
	for i := range shown {
		if item := p.top + i - first; item >= 0 {
			m.zone(m.sidebarWidth()+2+left, 2+i, textWidth, func() tea.Cmd { p.cursor = item; return items[item].run() })
		}
		shown[i] = strings.Repeat(" ", left) + cut(shown[i], textWidth)
	}
	if photoRows > 0 {
		x := m.sidebarWidth() + 3
		for y := range photoRows {
			m.zone(x, 2+y, left-2, m.enlargePhoto)
		}
		if label := p.albumLabel(); label != "" && photoRows < height-3 {
			shown = append([]string(nil), shown...)
			for len(shown) <= photoRows {
				shown = append(shown, strings.Repeat(" ", left))
			}
			row := between(sAccent.Render(" ‹ "), sAccent.Render(" › "), left-2)
			at := max(3, (left-2-len(label))/2)
			row = ansi.Truncate(row, at, "") + sDim.Render(label) + ansi.TruncateLeft(row, at+len(label), "")
			shown[photoRows] = " " + pad(row, left-2) + " " + ansi.TruncateLeft(shown[photoRows], left, "")
			m.zone(x, 2+photoRows, (left-2)/2, func() tea.Cmd { m.flip(-1); return nil })
			m.zone(x+(left-2)/2, 2+photoRows, (left-2)-(left-2)/2, func() tea.Cmd { m.flip(1); return nil })
		}
	}
	m.closeZone(width, func() tea.Cmd { m.closeProfile(); return nil })
	return box(append([]string{""}, shown...), tr("profile"), trf("esc: %s", p.leave()), width, height, cAccent)
}

// Opening and saving files.

func (m *Model) selected() *chat.Message {
	if i, ok := m.conv.find(m.conv.selected); ok {
		return &m.conv.msgs[i]
	}
	return nil
}

func (m *Model) openFile(msg chat.Message) tea.Cmd {
	switch {
	case msg.File == nil:
		return nil
	case msg.File.Playable():
		return m.playSound(msg)
	case isRound(msg.File):
		return tea.Batch(m.played(msg), m.openRound(msg))
	case enlarges(msg.File):
		m.viewer = &msg
		return nil
	case msg.File.Kind == chat.Video:
		return m.watch(msg)
	}
	return m.say(tr("Can't open this here yet; press s to save it"), false)
}

// enlarges reports whether a file opens here as a picture.
func enlarges(f *chat.File) bool {
	return f.HasPreview && (f.Kind == chat.Photo || f.Kind == chat.Sticker || f.Motion != "")
}

// isMovie reports whether a message is a video with sound, not a GIF.
func isMovie(msg *chat.Message) bool {
	return msg != nil && msg.File != nil && msg.File.Kind == chat.Video && msg.File.Motion == ""
}

// watchWhole is for videos which can only be played once all of it is here.
func (m *Model) watchWhole(msg chat.Message) tea.Cmd {
	path, err := m.tempFor(msg.File, "video")
	if err != nil {
		return m.fail(tr("Couldn't play this"), err)
	}
	return tea.Batch(m.say(tr("Opening the video…"), false), func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, transferTimeout)
		defer cancel()
		defer os.Remove(path)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err == nil {
			err = errors.Join(m.backend.Download(ctx, msg, f), f.Close())
		}
		if err == nil {
			err = audio.Watch(m.ctx, path, msg.Sender)
		}
		return doneMsg{problem: tr("Couldn't play this"), err: err}
	})
}

func (m *Model) keyViewer(k tea.KeyPressMsg) tea.Cmd {
	if isMovie(m.viewer) {
		if cmd, ok := m.keyMovie(k); ok {
			return cmd
		}
	}
	if m.inAlbum() {
		if cmd, ok := m.keyAlbum(k); ok {
			return cmd
		}
	}
	if m.shared != nil {
		switch k.String() {
		case "right", "l", "j", "down", "n":
			return m.nextShared(1)
		case "left", "h", "k", "up":
			return m.nextShared(-1)
		}
	}
	switch k.String() {
	case "s":
		return m.save(*m.viewer)
	case "esc", "q", "o", "enter", "h", "left":
		m.viewer = nil
	}
	return nil
}

func (m *Model) save(msg chat.Message) tea.Cmd { return m.saveInto(m.saveDir(), msg) }

// saveElsewhere saves one file to another folder than usual.
func (m *Model) saveElsewhere(msg chat.Message) tea.Cmd {
	items := m.pathItems(tr("Save to"), true, m.saveDir(), func(dir string) tea.Cmd { return m.saveInto(dir, msg) })
	return m.showMenu(tr("save to another folder"), tr("Only this file. The usual folder is in the settings."), append(items, menuItem{label: tr("cancel")})...)
}

func (m *Model) saveInto(dir string, msg chat.Message) tea.Cmd {
	if msg.File == nil {
		return m.say(tr("There's no file in this message"), false)
	}
	if m.inCache(dir) {
		return m.say(noSavingInCache(), true)
	}
	temp, err := m.tempFor(msg.File, "save")
	if err != nil {
		return m.fail(tr("Couldn't save the file"), err)
	}
	// It's only copied once all of it is here.
	return tea.Batch(m.say(tr("Saving…"), false), func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, transferTimeout)
		defer cancel()
		src, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err != nil {
			return savedMsg{"", err}
		}
		defer os.Remove(temp)
		defer src.Close()
		if err := m.backend.Download(ctx, msg, src); err != nil {
			return savedMsg{"", err}
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return savedMsg{"", err}
		}
		path, err := saveTo(dir, msg.File.Name, func(f *os.File) error { _, err := io.Copy(f, src); return err })
		return savedMsg{path, err}
	})
}

func downloads() string {
	if out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil {
		if dir := strings.TrimSpace(string(out)); filepath.IsAbs(dir) {
			return dir
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

// saveTo writes a new file, without ever replacing one. The name comes from
// the sender, so only its last part is used, and it can't be hidden.
func saveTo(dir, name string, write func(*os.File) error) (string, error) {
	name = strings.TrimLeft(filepath.Base(filepath.Clean("/"+chat.CleanLine(name))), ".-/ ")
	if name == "" {
		name = tr("file")
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for len(stem)+len(ext) > 200 && len(stem) > 1 { // file systems allow 255 bytes
		r := []rune(stem)
		stem = string(r[:len(r)-1])
	}
	if len(ext) > 50 {
		ext = ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for i := 0; ; i++ {
		path := filepath.Join(dir, stem+ext)
		if i > 0 {
			path = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			continue
		}
		if err != nil {
			return "", err
		}
		if err = errors.Join(write(f), f.Close()); err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
}

// Playing.

func (m *Model) stopSound() {
	m.playerOn = false
	if m.play != nil {
		m.play.close()
		m.setPlay(nil)
	}
}

func (m *Model) setPlay(p *playing) {
	m.play, m.conv.play = p, p
	if m.conv.chat != nil {
		m.conv.layout()
	}
}

func (m *Model) playSound(msg chat.Message) tea.Cmd {
	if p := m.play; p != nil && p.msgID == msg.ID && p.chatID == msg.ChatID {
		return m.toggleSound()
	}
	return tea.Batch(m.played(msg), m.startSound(msg, m.queueFor(msg)))
}

// startSound plays a sound, with the list it's in for the next one.
func (m *Model) startSound(msg chat.Message, list func() []chat.Message) tea.Cmd {
	focused := m.playerOn
	m.stopSound()
	m.playerOn = focused // going on to the next song keeps the keys
	name := msg.File.Name
	if msg.File.Kind == chat.Voice {
		name = msg.Sender
	}
	p := &playing{msgID: msg.ID, chatID: msg.ChatID, name: name, kind: msg.File.Kind, list: list}
	p.state.Duration = float64(msg.File.Duration)
	set := m.sound
	path, err := m.tempFor(msg.File, "sound")
	if err != nil {
		return m.fail(tr("Couldn't play this"), err)
	}
	m.setPlay(p)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, transferTimeout)
		defer cancel()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err != nil {
			return playMsg{play: p, err: err}
		}
		if err := errors.Join(m.backend.Download(ctx, msg, f), f.Close()); err != nil {
			os.Remove(path)
			return playMsg{play: p, err: err}
		}
		sound, err := audio.Play(m.ctx, path, path+".ctl", set)
		if err != nil {
			return playMsg{play: p, err: err}
		}
		return playMsg{play: p, sound: sound}
	}
}

func (m *Model) gotSound(msg playMsg) tea.Cmd {
	if msg.play != m.play { // something else was started meanwhile
		if msg.sound != nil {
			go msg.sound.Stop()
		}
		if msg.file != nil {
			msg.file.Close()
		}
		return nil
	}
	if msg.err != nil {
		m.stopSound()
		return m.fail(tr("Couldn't play this"), msg.err)
	}
	m.play.sound = msg.sound
	if mv := m.play.movie; mv != nil {
		mv.file, mv.src, mv.info = msg.file, msg.src, msg.info
		m.play.state.Duration = msg.info.Length
	}
	return tea.Batch(m.tune(), pollSound(m.play)) // they may have changed while it loaded
}

func pollSound(p *playing) tea.Cmd {
	changes, sound := p.changes, p.sound
	return func() tea.Msg {
		if sound.Done() {
			return playStateMsg{play: p, done: true}
		}
		s, err := sound.State()
		return playStateMsg{p, s, err != nil && sound.Done(), changes}
	}
}

func (m *Model) gotSoundState(msg playStateMsg) tea.Cmd {
	if msg.play != m.play {
		return nil
	}
	if msg.done && m.play.outlast() {
		return pollSound(m.play)
	}
	if msg.done {
		failed := msg.play.sound.Failed()
		focused := m.playerOn
		m.stopSound()
		if failed {
			return m.say(tr("mpv couldn't play this"), true)
		}
		cmd := m.playNext(msg.play)
		m.playerOn = focused && m.play != nil
		return cmd
	}
	if msg.state.Duration == 0 {
		msg.state.Duration = m.play.state.Duration
	}
	if msg.state.Unknown {
		msg.state.Pos, msg.state.Waiting = m.play.now(), true
	}
	if msg.changes == m.play.changes {
		m.play.state = msg.state
		if m.play.movie != nil {
			m.play.movie.asOf = time.Now()
		}
	}
	m.setPlay(m.play)
	p := m.play
	return tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return playTickMsg{p} })
}

// soundLine draws a voice message or song.
func (c *conversation) soundLine(m *chat.Message, width int) string {
	pos, total := 0.0, float64(m.File.Duration)
	icon, active := icons.play, false
	if p := c.play; p != nil && p.msgID == m.ID && p.chatID == m.ChatID {
		active = true
		pos, total = p.state.Pos, max(p.state.Duration, 1)
		icon = icons.pause
		if p.sound == nil {
			icon = "…"
		} else if p.state.Paused {
			icon = icons.play
		}
	}
	length := clock(int(total))
	if active {
		length = clock(int(pos)) + " / " + length
	}
	line := sAccent.Render(icon) + " "
	if m.File.Kind == chat.Audio {
		line += sText.Render(fit(m.File.Name, width-ansi.StringWidth(length)-4)) + "  "
	}
	if m.File.Kind == chat.Voice || active {
		bars := min(36, width-ansi.StringWidth(line)-ansi.StringWidth(length)-2)
		line += wave(m.File.Wave, bars, pos/max(total, 1)) + "  "
	}
	return line + sDim.Render(length)
}

// wave draws loudness as bars, with the part already played highlighted.
func wave(samples []byte, width int, played float64) string {
	if width < 4 {
		return ""
	}
	levels := []rune("▁▂▃▄▅▆▇█")
	bars := make([]rune, width)
	for i := range bars {
		bars[i] = '─'
		if len(samples) > 0 {
			from := i * len(samples) / width
			to := max(from+1, (i+1)*len(samples)/width)
			peak := byte(0)
			for _, s := range samples[from:min(to, len(samples))] {
				peak = max(peak, s)
			}
			bars[i] = levels[min(int(peak)/4, len(levels)-1)]
		}
	}
	at := min(width, max(0, int(played*float64(width)+0.5)))
	return sAccent.Render(string(bars[:at])) + sDim.Render(string(bars[at:]))
}

func clock(seconds int) string { return fmt.Sprintf("%d:%02d", seconds/60, seconds%60) }

// Attaching.

func (m *Model) attached() ([]chat.Upload, bool) {
	if m.conv.chat == nil {
		return nil, false
	}
	files := m.attachments[m.conv.chat.ID]
	return files, len(files) > 0
}

// maxFiles is the most to send with one message.
const maxFiles = 30

// attach adds files to the next message for a chat.
func (m *Model) attach(id int64, paths ...string) tea.Cmd {
	for _, path := range paths {
		info, err := os.Stat(path)
		if err == nil && !info.Mode().IsRegular() {
			err = errors.New(trf("%s isn't a regular file", filepath.Base(path)))
		}
		if err != nil {
			return m.fail(tr("Can't attach"), err)
		}
		if len(m.attachments[id]) >= maxFiles {
			return m.say(trf("%d files is the most at once", maxFiles), true)
		}
		if !slices.ContainsFunc(m.attachments[id], func(u chat.Upload) bool { return u.Path == path }) {
			m.attachments[id] = append(m.attachments[id], chat.Upload{Path: path})
		}
	}
	return nil
}

func (m *Model) keyPath(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		return m.setFocus(onComposer)
	case "ctrl+o":
		return m.browse()
	case "tab":
		m.path.SetValue(complete(m.path.Value()))
		m.path.CursorEnd()
		return nil
	case "enter":
		path := expand(strings.Trim(strings.TrimSpace(m.path.Value()), `'"`))
		before := len(m.attachments[m.conv.chat.ID])
		if cmd := m.attach(m.conv.chat.ID, path); len(m.attachments[m.conv.chat.ID]) == before && cmd != nil {
			return cmd
		}
		return m.setFocus(onComposer)
	}
	return m.input(k)
}

// browse lets the person pick a file to send in a desktop window. The app stays
// usable meanwhile, and the file goes to the chat it was picked for.
func (m *Model) browse() tea.Cmd {
	id := m.conv.chat.ID
	return m.pickPaths(tr("Send files"), false, true, m.browseDir, func(paths []string) tea.Cmd {
		if cmd := m.attach(id, paths...); cmd != nil {
			return cmd
		}
		if m.focus == onPath && m.conv.chat != nil && m.conv.chat.ID == id {
			return m.setFocus(onComposer)
		}
		return nil
	})
}

// pickPath opens a desktop window to pick a file or a folder.
func (m *Model) pickPath(title string, dir bool, start string, done func(string) tea.Cmd) tea.Cmd {
	return m.pickPaths(title, dir, false, start, func(paths []string) tea.Cmd { return done(paths[0]) })
}

func (m *Model) pickPaths(title string, dir, several bool, start string, done func([]string) tea.Cmd) tea.Cmd {
	if m.browsing {
		return m.say(tr("The file window is already open"), false)
	}
	if start == "" {
		start = expand("~")
	}
	start = strings.TrimSuffix(start, "/") + "/" // a folder to open rather than a file to select
	args := []string{"--file-selection", "--title=" + title, "--filename=" + start}
	if dir {
		args = append(args, "--directory")
	}
	if several {
		args = append(args, "--multiple", "--separator=\n")
	}
	cmd := exec.CommandContext(m.ctx, "zenity", args...)
	if _, err := exec.LookPath("zenity"); err != nil {
		if _, err := exec.LookPath("kdialog"); err != nil {
			return m.say(tr("Install zenity or kdialog to pick files in a window"), true)
		}
		ask := "--getopenfilename"
		if dir {
			ask = "--getexistingdirectory"
		}
		args = []string{"--title", title, ask, start}
		if several {
			args = append([]string{"--multiple", "--separate-output"}, args...)
		}
		cmd = exec.CommandContext(m.ctx, "kdialog", args...)
	}
	m.browsing = true
	return func() tea.Msg {
		out, err := cmd.Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return browsedMsg{} // canceled
		}
		return browsedMsg{strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' }), dir, done, err}
	}
}

func (m *Model) gotBrowsed(msg browsedMsg) tea.Cmd {
	m.browsing = false
	if msg.err != nil {
		return m.fail(tr("Couldn't open the file window"), msg.err)
	}
	if len(msg.paths) == 0 {
		return nil
	}
	if !msg.dir {
		m.browseDir = filepath.Dir(msg.paths[0])
	}
	return msg.done(msg.paths)
}

func (m *Model) gotPasted(msg pastedMsg) tea.Cmd {
	send := m.sendAfterPaste
	m.pasting, m.sendAfterPaste = 0, false
	here := m.conv.chat != nil && m.conv.chat.ID == msg.chatID
	switch {
	case msg.err != nil:
		return m.fail(tr("Can't attach"), msg.err)
	case msg.path == "":
		if here && m.focus == onComposer {
			return textarea.Paste
		}
		return nil
	}
	if cmd := m.attach(msg.chatID, msg.path); cmd != nil {
		return cmd
	}
	if send && here { // enter was pressed while the picture was on its way
		return m.send()
	}
	return nil
}

func expand(path string) string {
	home, _ := os.UserHomeDir()
	if path == "~" || strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[1:])
	}
	if path != "" && !filepath.IsAbs(path) {
		return filepath.Join(home, path)
	}
	return path
}

// complete extends a path as far as it is unambiguous, like a shell.
func complete(path string) string {
	dir, prefix := filepath.Split(path)
	entries, err := os.ReadDir(expand(dir + "."))
	if err != nil {
		return path
	}
	common, found := "", false
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix)) || (prefix == "" && name[0] == '.') {
			continue
		}
		if e.IsDir() {
			name += "/"
		}
		if !found {
			common, found = name, true
			continue
		}
		a, b := []rune(common), []rune(name)
		n := 0
		for n < len(a) && n < len(b) && a[n] == b[n] {
			n++
		}
		common = string(a[:n])
	}
	if len(common) < len(prefix) {
		return path
	}
	return dir + common
}

// pasteImage attaches a picture from the clipboard, or pastes text.
func (m *Model) pasteImage() tea.Cmd {
	path, err := m.tempHere("clipboard.png")
	if err != nil {
		return m.fail(tr("Can't attach"), err)
	}
	id := m.conv.chat.ID
	m.pasting, m.sendAfterPaste = id, false
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		types, err := exec.CommandContext(ctx, "wl-paste", "--list-types").Output()
		if err != nil || !strings.Contains(string(types), "image/png") {
			return pastedMsg{chatID: id} // no picture
		}
		data, err := exec.CommandContext(ctx, "wl-paste", "--type", "image/png").Output()
		if err == nil {
			err = os.WriteFile(path, data, 0o600)
		}
		return pastedMsg{id, path, err}
	}
}

// Recording.

func (m *Model) startRecording() tea.Cmd {
	m.stopSound()
	path, err := m.tempHere("voice.ogg")
	if err != nil {
		return m.fail(tr("Can't record"), err)
	}
	rec, err := audio.Record(m.ctx, path)
	if err != nil {
		return m.fail(tr("Can't record"), err)
	}
	m.record = &recording{chatID: m.conv.chat.ID, topic: m.conv.topic, replyTo: m.replyTo, quote: m.quoted(), rec: rec}
	return recordTick(m.record)
}

func recordTick(r *recording) tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return recordTickMsg{r} })
}

func (m *Model) keyRecording(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.record.rec.Cancel()
		m.record = nil
	case "enter":
		r := m.record
		m.record = nil
		return func() tea.Msg {
			n, err := r.rec.Finish()
			return recordedMsg{r, n, err}
		}
	}
	return nil
}

func (m *Model) gotRecording(msg recordedMsg) tea.Cmd {
	if msg.err != nil {
		return m.fail(tr("Can't record"), msg.err)
	}
	if m.replyTo == msg.rec.replyTo {
		m.replyTo = 0
	}
	up := chat.Upload{Path: msg.rec.rec.Path, Voice: true, Duration: msg.seconds}
	return m.enqueue(outgoing{chatID: msg.rec.chatID, topic: msg.rec.topic, replyTo: msg.rec.replyTo, quote: msg.rec.quote, files: []chat.Upload{up}})
}
