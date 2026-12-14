package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/notify"
)

// DefaultCacheMB is the size of the cache if nothing else was chosen.
const DefaultCacheMB = 500

// Settings are what a person can change in the app.
type Settings struct {
	SaveDir string // empty for the usual downloads folder
	CacheMB int    // 0 turns the cache off
	Notify  string // notify.Full, also if empty, notify.Private or notify.Off
	// Background is InBackground, also if empty, AtLogin or NotInBackground.
	Background string
}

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
	// Save keeps changed settings. Both may be nil.
	Save  func(Settings) error
	Cache Cache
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
		return "off"
	case mb >= 1000:
		return fmt.Sprintf("%g GB", float64(mb)/1000)
	}
	return fmt.Sprintf("%d MB", mb)
}

func (m *Model) settingsMenu() tea.Cmd {
	items := []menuItem{
		{label: "my profile", run: func() tea.Cmd { return m.openProfile(m.backend.Self()) }},
		{label: "folder for saved files: " + short(m.saveDir()), run: m.chooseSaveDir},
	}
	note := ""
	if c := m.opts.Cache; c != nil {
		note = "The cache keeps photos, GIFs, sounds and videos you have seen, so they open faster next time."
		items = append(items,
			menuItem{label: "clear the cache (" + fileSize(c.Size()) + ")", run: m.clearCache},
			menuItem{label: "cache size: up to " + cacheLabel(m.opts.Settings.CacheMB), run: m.chooseCacheSize})
		if m.opts.Settings.CacheMB <= 0 {
			items[len(items)-1].label = "cache: off"
		}
	}
	if m.opts.Notify != nil {
		how := map[string]string{notify.Off: "off", notify.Private: "only who wrote"}[m.opts.Settings.Notify]
		if how == "" {
			how = "with the message"
		}
		items = append(items, menuItem{label: "notifications: " + how, run: m.chooseNotify})
		if m.opts.QuitAll != nil && m.opts.Settings.Notify != notify.Off {
			when := map[string]string{AtLogin: "always, from login", NotInBackground: "off"}[m.opts.Settings.Background]
			if when == "" {
				when = "after closing tuigram"
			}
			items = append(items, menuItem{label: "run in the background: " + when, run: m.chooseBackground})
			if m.opts.Settings.Background != NotInBackground {
				items = append(items, menuItem{label: "quit, also in the background", run: func() tea.Cmd { m.opts.QuitAll(); return m.quit() }})
			}
		}
	}
	items = append(items, menuItem{label: "all keys", run: m.openHelp}, menuItem{label: "close"})
	return m.showMenu("settings", note, items...)
}

// keep changes the settings and writes them down.
func (m *Model) keep(change func(*Settings), ok string) tea.Cmd {
	change(&m.opts.Settings)
	if m.opts.Save != nil {
		if err := m.opts.Save(m.opts.Settings); err != nil {
			return m.fail("This only lasts until you quit, the settings can't be saved", err)
		}
	}
	return m.say(ok, false)
}

func (m *Model) chooseSaveDir() tea.Cmd {
	use := func(dir string) tea.Cmd {
		if err := usableDir(dir); err != nil {
			return m.fail("Can't save there", err)
		}
		return m.keep(func(s *Settings) { s.SaveDir = dir }, "Files are saved to "+short(dir)+" now")
	}
	items := m.pathItems("Folder for saved files", true, m.saveDir(), use)
	if m.opts.Settings.SaveDir != "" {
		items = append(items, menuItem{label: "back to the downloads folder", run: func() tea.Cmd {
			return m.keep(func(s *Settings) { s.SaveDir = "" }, "Files are saved to "+short(downloads())+" now")
		}})
	}
	return m.showMenu("folder for saved files", "Now: "+short(m.saveDir()), append(items, menuItem{label: "cancel"})...)
}

// usableDir creates a folder if needed and checks that files can go there.
func usableDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("that isn't a folder")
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

func (m *Model) chooseCacheSize() tea.Cmd {
	var items []menuItem
	for _, mb := range []int{100, 250, 500, 1000, 2000, 5000} {
		items = append(items, menuItem{label: "up to " + cacheLabel(mb), run: func() tea.Cmd { return m.setCache(mb) }})
	}
	items = append(items, menuItem{label: "off, and delete what is there", run: func() tea.Cmd { return m.setCache(0) }}, menuItem{label: "cancel"})
	return m.showMenu("cache size", "When it's full, what you haven't looked at for longest goes first.", items...)
}

func (m *Model) setCache(mb int) tea.Cmd {
	c := m.opts.Cache
	apply := func() tea.Msg { c.SetLimit(int64(mb) * 1_000_000); return nil }
	return tea.Batch(apply, m.keep(func(s *Settings) { s.CacheMB = mb }, "Cache: "+cacheLabel(mb)))
}

// clearCache deletes the files, and frees the memory of what isn't in view.
func (m *Model) clearCache() tea.Cmd {
	c, size := m.opts.Cache, m.opts.Cache.Size()
	visible := map[string]bool{}
	for _, p := range m.placements() {
		visible[p.key] = true
	}
	for key, p := range m.pictures {
		if !visible[key] && (p.img != nil || p.failed) {
			delete(m.pictures, key)
		}
	}
	for key, c := range m.clips {
		if !c.loading {
			delete(m.clips, key)
		}
	}
	return func() tea.Msg {
		err := c.Clear()
		debug.FreeOSMemory()
		return doneMsg{problem: "Couldn't clear all of the cache", ok: "Cache cleared, " + fileSize(size) + " freed", err: err}
	}
}

func (m *Model) chooseBackground() tea.Cmd {
	set := func(when, ok string) func() tea.Cmd {
		return func() tea.Cmd {
			keep := func() tea.Cmd { return m.keep(func(s *Settings) { s.Background = when }, ok) }
			if (when == AtLogin) == (m.opts.Settings.Background == AtLogin) || m.opts.StartAtLogin == nil {
				return keep()
			}
			return m.do("Couldn't change what starts at login", "", func(context.Context) error { return m.opts.StartAtLogin(when == AtLogin) }, keep)
		}
	}
	return m.showMenu("run in the background", "Without a window, so that you still get notifications and can answer them.",
		menuItem{label: "after closing tuigram", run: set(InBackground, "Notifications go on after you close tuigram")},
		menuItem{label: "always, also after logging in to the computer", run: set(AtLogin, "Notifications start when you log in")},
		menuItem{label: "off", run: set(NotInBackground, "Closing tuigram stops notifications")},
		menuItem{label: "cancel"})
}

func (m *Model) chooseNotify() tea.Cmd {
	set := func(how, ok string) func() tea.Cmd {
		return func() tea.Cmd { return m.keep(func(s *Settings) { s.Notify = how }, ok) }
	}
	return m.showMenu("notifications", "Muted chats stay quiet.",
		menuItem{label: "with the message", run: set(notify.Full, "Notifications show the message")},
		menuItem{label: "only who wrote", run: set(notify.Private, "Notifications hide the message")},
		menuItem{label: "off", run: set(notify.Off, "No notifications")},
		menuItem{label: "cancel"})
}

// Picking files and folders.

// pathItems offers a window and typing to pick a file or folder.
func (m *Model) pathItems(title string, dir bool, start string, done func(string) tea.Cmd) []menuItem {
	what := "file"
	if dir {
		what = "folder"
	}
	return []menuItem{
		{label: "pick it in a window", run: func() tea.Cmd { return m.pickPath(title, dir, start, done) }},
		{label: "type its name", run: func() tea.Cmd {
			value := ""
			if dir {
				value = short(start)
			}
			cmd := m.ask(strings.ToLower(title), what+", tab completes", value, 0, func(s string) tea.Cmd {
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
