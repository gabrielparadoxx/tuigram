package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/notify"
)

// DefaultCacheMB is the size of the cache if nothing else was chosen.
const DefaultCacheMB = 500

// DefaultMemoryMB is how much of it is also kept in memory.
const DefaultMemoryMB = 32

// Settings are what a person can change in the app.
type Settings struct {
	SaveDir string // empty for the usual downloads folder
	CacheMB int    // 0 turns the cache off
	// MemoryMB is for pictures which aren't on the screen, 0 for none.
	MemoryMB int
	Notify   string // notify.Full, also if empty, notify.Private or notify.Off
	// Background is InBackground, also if empty, AtLogin or NotInBackground.
	Background string
	// Previews of links are PreviewsFull, also if empty, PreviewsText or
	// PreviewsOff.
	Previews string
	// Accent is a name from accents, a code like #cba6f7 or AccentTerminal.
	// Empty is DefaultAccent.
	Accent string
	// LocalDrafts keeps unsent texts here instead of syncing them.
	LocalDrafts bool
	// Language is a code from lang.All, empty for that of the system.
	Language string
	// RightToLeft is how Arabic, Persian and Hebrew are drawn, one of the
	// RightToLeft values.
	RightToLeft string
}

// How links are shown.
const (
	PreviewsFull = "full"
	PreviewsText = "text" // without pictures
	PreviewsOff  = "off"
)

// When notifications come without a window.
const (
	InBackground    = "quit" // once the app was used and closed
	AtLogin         = "login"
	NotInBackground = "off"
)

// Notifier is what notify.Desktop does.
type Notifier interface {
	Show(notify.Note) error
	Tell(title, body string) error
	Clear(chatID int64, upTo int)
	Responses() <-chan notify.Response
}

// Cache is the media kept on disk.
type Cache interface {
	Size() int64
	Clear() error
	SetLimit(bytes int64)
}

// Options connect the interface to what is outside of it.
type Options struct {
	Images   tea.ImageProtocol
	Settings Settings
	Keys     Keys
	// Save keeps changed settings. Both may be nil.
	Save  func(Settings) error
	Cache Cache
	// CacheDir is for everything which can be deleted, so nothing is saved
	// there. Temporary files go to TempDir. Empty means the usual places.
	CacheDir, TempDir string
	// Notify shows notifications on the desktop. It may be nil, and so may
	// Raise, which brings our window to the front.
	Notify Notifier
	Raise  func()
	// Open is a message to show at the start.
	Open notify.Response
	// StartAtLogin sets up that the background part starts by itself.
	StartAtLogin func(bool) error
	// QuitAll says not to go on in the background this time.
	QuitAll func()
}

// saveDir is the folder for saved files.
func (m *Model) saveDir() string {
	if d := m.opts.Settings.SaveDir; d != "" {
		return expand(d)
	}
	return downloads()
}

// short writes a path the way people do.
func short(path string) string {
	if home, _ := os.UserHomeDir(); home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + path[len(home):]
	}
	return path
}

func cacheLabel(mb int) string {
	switch {
	case mb <= 0:
		return tr("off")
	case mb >= 1000:
		return fmt.Sprintf("%g GB", float64(mb)/1000)
	}
	return fmt.Sprintf("%d MB", mb)
}

// settingsMenu shows all settings in groups, with what they are set to.
func (m *Model) settingsMenu() tea.Cmd {
	var settings *menu
	now := m.opts.Settings
	var items []menuItem
	group := func(title string, list ...menuItem) {
		if len(items) > 0 {
			items = append(items, menuItem{gap: true})
		}
		items = append(append(items, menuItem{label: title, gap: true}), list...)
	}

	group(tr("general"),
		menuItem{label: tr("my profile"), run: func() tea.Cmd {
			cmd := m.openProfile(m.backend.Self())
			if m.profile != nil {
				m.profile.back = settings
			}
			return cmd
		}},
		menuItem{label: tr("language"), value: languageLabel(now.Language), run: m.chooseLanguage},
		menuItem{label: tr("color"), value: accentLabel(now.Accent), tint: cAccent, run: m.chooseAccent},
		menuItem{label: tr("right-to-left text"), value: directionLabel(now.RightToLeft), run: m.chooseDirection},
		menuItem{label: tr("all keys"), run: m.openHelp})

	drafts := menuItem{label: tr("unsent texts"), value: tr("synced with your other devices"), run: func() tea.Cmd {
		return m.keep(func(s *Settings) { s.LocalDrafts = true }, tr("Unsent texts stay here now, until you quit"))
	}}
	if now.LocalDrafts {
		drafts.value, drafts.run = tr("only here"), func() tea.Cmd {
			return m.keep(func(s *Settings) { s.LocalDrafts = false }, tr("Unsent texts are synced with your other devices now"))
		}
	}
	group(tr("chats"), menuItem{label: tr("link previews"), value: previewsLabel(now.Previews), run: m.choosePreviews}, drafts)

	if m.opts.Notify != nil {
		how := map[string]string{notify.Off: tr("off"), notify.Private: tr("only who wrote")}[now.Notify]
		if how == "" {
			how = tr("with the message")
		}
		list := []menuItem{{label: tr("notifications"), value: how, run: m.chooseNotify}}
		if m.opts.QuitAll != nil && now.Notify != notify.Off {
			when := map[string]string{AtLogin: tr("always, from login"), NotInBackground: tr("off")}[now.Background]
			if when == "" {
				when = tr("after closing tuigram")
			}
			list = append(list, menuItem{label: tr("run in the background"), value: when, run: m.chooseBackground})
			if now.Background != NotInBackground {
				list = append(list, menuItem{label: tr("quit, also in the background"), run: func() tea.Cmd { m.opts.QuitAll(); return m.quit() }})
			}
		}
		group(tr("desktop"), list...)
	}

	files := []menuItem{{label: tr("folder for saved files"), value: short(m.saveDir()), run: m.chooseSaveDir}}
	if c := m.opts.Cache; c != nil {
		disk, memory := tr("off"), tr("only what is on the screen")
		if now.CacheMB > 0 {
			disk = trf("up to %s", cacheLabel(now.CacheMB))
		}
		if now.MemoryMB > 0 {
			memory = trf("up to %s", cacheLabel(now.MemoryMB))
		}
		files = append(files,
			menuItem{label: tr("cache size"), value: disk, run: m.chooseCacheSize},
			menuItem{label: tr("pictures in memory"), value: memory, run: m.chooseMemory},
			menuItem{label: tr("clear the cache"), value: fileSize(c.Size()), run: m.clearCache})
	}
	group(tr("files and storage"), files...)

	items = append(items, menuItem{gap: true}, menuItem{label: tr("close")})
	cmd := m.showMenu(tr("settings"), "", items...)
	m.menu.move(0) // past the first title
	settings = m.menu
	return cmd
}

// keep changes the settings and writes them down.
func (m *Model) keep(change func(*Settings), ok string) tea.Cmd {
	change(&m.opts.Settings)
	if m.opts.Save != nil {
		if err := m.opts.Save(m.opts.Settings); err != nil {
			return m.fail(tr("This only lasts until you quit, the settings can't be saved"), err)
		}
	}
	return m.say(ok, false)
}

func (m *Model) chooseSaveDir() tea.Cmd {
	use := func(dir string) tea.Cmd {
		if m.inCache(dir) {
			return m.say(noSavingInCache(), true)
		}
		if err := usableDir(dir); err != nil {
			return m.fail(tr("Can't save there"), err)
		}
		return m.keep(func(s *Settings) { s.SaveDir = dir }, trf("Files are saved to %s now", short(dir)))
	}
	items := m.pathItems(tr("Folder for saved files"), true, m.saveDir(), use)
	if m.opts.Settings.SaveDir != "" {
		items = append(items, menuItem{label: tr("back to the downloads folder"), run: func() tea.Cmd {
			return m.keep(func(s *Settings) { s.SaveDir = "" }, trf("Files are saved to %s now", short(downloads())))
		}})
	}
	return m.showMenu(tr("folder for saved files"), trf("Now: %s", short(m.saveDir())), append(items, menuItem{label: tr("cancel")})...)
}

func noSavingInCache() string {
	return tr("That's the folder of the cache, where files get deleted; pick another one")
}

// inCache reports whether a folder is inside of the cache.
func (m *Model) inCache(dir string) bool {
	if m.opts.CacheDir == "" {
		return false
	}
	// Either may be a link, and dir may not exist yet.
	real := func(path string) string {
		rest := ""
		for at := filepath.Clean(path); ; at = filepath.Dir(at) {
			if p, err := filepath.EvalSymlinks(at); err == nil {
				return filepath.Join(p, rest)
			}
			if at == filepath.Dir(at) {
				return path
			}
			rest = filepath.Join(filepath.Base(at), rest)
		}
	}
	rel, err := filepath.Rel(real(m.opts.CacheDir), real(dir))
	return err == nil && filepath.IsLocal(rel)
}

// usableDir creates a folder if needed and checks that files can go there.
func usableDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New(tr("that isn't a folder"))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tuigram-")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// parseMB reads a size like 300, 300 MB or 1.5 GB, in megabytes.
func parseMB(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	unit := 1.0
	if n, ok := strings.CutSuffix(s, "gb"); ok {
		s, unit = n, 1000
	} else {
		s = strings.TrimSuffix(s, "mb")
	}
	n, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(s), ",", ".", 1), 64)
	if n *= unit; err != nil || !(n >= 1 && n <= math.MaxInt32) {
		return 0, false
	}
	return int(math.Round(n)), true
}

// customSize lets people type a size of up to most megabytes.
func (m *Model) customSize(title string, now, most int, set func(mb int) tea.Cmd) menuItem {
	return menuItem{label: tr("another size…"), run: func() tea.Cmd {
		value := ""
		if now > 0 {
			value = cacheLabel(now)
		}
		return m.ask(title, tr("like 300 MB or 1.5 GB"), value, 20, func(s string) tea.Cmd {
			if s == "" {
				return nil
			}
			mb, ok := parseMB(s)
			if !ok || mb > most {
				return m.say(trf("That has to be a size from 1 MB to %s, like 300 MB", cacheLabel(most)), true)
			}
			return set(mb)
		})
	}}
}

func (m *Model) chooseCacheSize() tea.Cmd {
	var items []menuItem
	for _, mb := range []int{100, 250, 500, 1000, 2000, 5000} {
		items = append(items, menuItem{label: trf("up to %s", cacheLabel(mb)), run: func() tea.Cmd { return m.setCache(mb) }})
	}
	items = append(items, m.customSize(tr("cache size"), m.opts.Settings.CacheMB, 1_000_000, m.setCache),
		menuItem{label: tr("off, and delete what is there"), run: func() tea.Cmd { return m.setCache(0) }}, menuItem{label: tr("cancel")})
	return m.showMenu(tr("cache size"), tr("The cache keeps photos, GIFs, sounds and videos you have seen, so they open faster next time.")+" "+tr("When it's full, what you haven't looked at for longest goes first."), items...)
}

func (m *Model) setCache(mb int) tea.Cmd {
	c := m.opts.Cache
	apply := func() tea.Msg { c.SetLimit(int64(mb) * 1_000_000); return nil }
	return tea.Batch(apply, m.keep(func(s *Settings) { s.CacheMB = mb }, trf("Cache: %s", cacheLabel(mb))))
}

func (m *Model) chooseMemory() tea.Cmd {
	var items []menuItem
	set := func(mb int) tea.Cmd {
		m.memory.SetLimit(int64(mb) * 1_000_000)
		return m.keep(func(s *Settings) { s.MemoryMB = mb }, trf("Pictures in memory: %s", cacheLabel(mb)))
	}
	for _, mb := range []int{16, 32, 64, 128} {
		items = append(items, menuItem{label: trf("up to %s", cacheLabel(mb)), run: func() tea.Cmd { return set(mb) }})
	}
	items = append(items, m.customSize(tr("pictures in memory"), m.opts.Settings.MemoryMB, 4000, set),
		menuItem{label: tr("only what is on the screen"), run: func() tea.Cmd { return set(0) }}, menuItem{label: tr("cancel")})
	return m.showMenu(tr("pictures in memory"), tr("Those you saw last show up at once. Others come from the cache on disk."), items...)
}

// clearCache deletes the files, and frees the memory of what isn't in view.
func (m *Model) clearCache() tea.Cmd {
	c, size := m.opts.Cache, m.opts.Cache.Size()
	m.memory.Clear()
	for key, c := range m.clips {
		if !c.loading {
			m.dropClip(key)
		}
	}
	return func() tea.Msg {
		err := c.Clear()
		debug.FreeOSMemory()
		return doneMsg{problem: tr("Couldn't clear all of the cache"), ok: trf("Cache cleared, %s freed", fileSize(size)), err: err}
	}
}

func (m *Model) chooseBackground() tea.Cmd {
	set := func(when, ok string) func() tea.Cmd {
		return func() tea.Cmd {
			keep := func() tea.Cmd { return m.keep(func(s *Settings) { s.Background = when }, ok) }
			if (when == AtLogin) == (m.opts.Settings.Background == AtLogin) || m.opts.StartAtLogin == nil {
				return keep()
			}
			return m.do(tr("Couldn't change what starts at login"), "", func(context.Context) error { return m.opts.StartAtLogin(when == AtLogin) }, keep)
		}
	}
	return m.showMenu(tr("run in the background"), tr("Without a window, so that you still get notifications and can answer them."),
		menuItem{label: tr("after closing tuigram"), run: set(InBackground, tr("Notifications go on after you close tuigram"))},
		menuItem{label: tr("always, also after logging in to the computer"), run: set(AtLogin, tr("Notifications start when you log in"))},
		menuItem{label: tr("off"), run: set(NotInBackground, tr("Closing tuigram stops notifications"))},
		menuItem{label: tr("cancel")})
}

func (m *Model) chooseNotify() tea.Cmd {
	set := func(how, ok string) func() tea.Cmd {
		return func() tea.Cmd { return m.keep(func(s *Settings) { s.Notify = how }, ok) }
	}
	return m.showMenu(tr("notifications"), tr("Muted chats stay quiet."),
		menuItem{label: tr("with the message"), run: set(notify.Full, tr("Notifications show the message"))},
		menuItem{label: tr("only who wrote"), run: set(notify.Private, tr("Notifications hide the message"))},
		menuItem{label: tr("off"), run: set(notify.Off, tr("No notifications"))},
		menuItem{label: tr("cancel")})
}

// Picking files and folders.

// pathItems offers a window and typing to pick a file or folder.
func (m *Model) pathItems(title string, dir bool, start string, done func(string) tea.Cmd) []menuItem {
	what := tr("file")
	if dir {
		what = tr("folder")
	}
	return []menuItem{
		{label: tr("pick it in a window"), run: func() tea.Cmd { return m.pickPath(title, dir, start, done) }},
		{label: tr("type its name"), run: func() tea.Cmd {
			value := ""
			if dir {
				value = short(start)
			}
			cmd := m.ask(strings.ToLower(title), trf("%s, tab completes", what), value, 0, func(s string) tea.Cmd {
				if s = strings.Trim(s, `'"`); s == "" {
					return nil
				}
				return done(filepath.Clean(expand(s)))
			})
			m.prompt.path = true
			return cmd
		}},
	}
}

func previewsLabel(how string) string {
	switch how {
	case PreviewsText:
		return tr("text only")
	case PreviewsOff:
		return tr("off")
	}
	return tr("with pictures")
}

func (m *Model) choosePreviews() tea.Cmd {
	set := func(how string) func() tea.Cmd {
		return func() tea.Cmd {
			m.conv.previews = how
			m.conv.layout()
			return m.keep(func(s *Settings) { s.Previews = how }, trf("Link previews: %s", previewsLabel(how)))
		}
	}
	return m.showMenu(tr("link previews"), tr("Telegram makes them, so the websites never see you. Pictures come only when you scroll to them."),
		menuItem{label: tr("with pictures"), run: set(PreviewsFull)},
		menuItem{label: tr("text only"), run: set(PreviewsText)},
		menuItem{label: tr("off"), run: set(PreviewsOff)},
		menuItem{label: tr("cancel")})
}
