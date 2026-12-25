package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/cache"
)

func TestBrowsingProfilePhotos(t *testing.T) {
	m := setup(t)
	for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}, {100, 30}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		run(m, m.openProfile(meron))
		if len(m.profile.photos) != 5 {
			t.Fatal(len(m.profile.photos))
		}
		for range 6 {
			checkSize(t, m)
			loadPictures(t, m)
			press(m, tea.KeyRight)
		}
		if m.profile.photo != 4 {
			t.Error("at", m.profile.photo)
		}
	}
	if !strings.Contains(screen(m), "5 of 5") {
		t.Error("doesn't say which one")
	}
	clickOn(t, m, "‹", tea.MouseLeft)
	if m.profile.photo != 3 {
		t.Error("the arrow doesn't work")
	}
	press(m, 'o')
	if !m.inAlbum() || !strings.Contains(screen(m), "4 of 5") {
		t.Fatal("not enlarged")
	}
	checkSize(t, m)
	press(m, tea.KeyLeft)
	if m.viewer == nil || m.viewer.File.Key != m.profile.photos[2].File.Key {
		t.Error("left shows the wrong photo")
	}
	press(m, 'm')
	for _, it := range m.menu.items {
		if strings.Contains(it.label, "delete") {
			t.Error("these aren't our photos")
		}
	}
	press(m, tea.KeyEscape)
	press(m, tea.KeyEscape)
	if m.viewer != nil || m.profile == nil {
		t.Error("esc should go back to the profile")
	}
}

func newPicture(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "new.png")
	f, _ := os.Create(path)
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 300, 200)))
	f.Close()
	return path
}

// pickItem chooses something in the open profile.
func pickItem(t *testing.T, m *Model, label string) {
	t.Helper()
	for _, it := range m.profileItems() {
		if it.label == label {
			run(m, it.run())
			return
		}
	}
	t.Fatalf("no %q in %s", label, labels(m.profileItems()))
}

// typePath picks a path by typing it.
func typePath(t *testing.T, m *Model, path string) {
	t.Helper()
	pickLabel(t, m, "type its name")
	m.prompt.input.SetValue(path)
	run(m, m.keyPrompt(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

func TestChangingPhotos(t *testing.T) {
	m := setup(t)
	file := newPicture(t)
	for _, id := range []int64{nerds, 1} {
		run(m, m.openProfile(id))
		old, count := m.profile.data.PhotoID, len(m.profile.photos)
		pickItem(t, m, "change "+map[bool]string{true: "my ", false: ""}[id == 1]+"photo…")
		typePath(t, m, file)
		if m.menu == nil || m.profile.data.PhotoID != old {
			t.Fatal("should ask first")
		}
		press(m, 'j')
		run(m, m.keyMenu(tea.KeyPressMsg{Code: tea.KeyEnter}))
		if m.noticeIsErr || len(m.profile.photos) != count+1 || m.profile.data.PhotoID == old {
			t.Errorf("%d: not changed: %q", id, m.notice)
		}
	}
}

func TestEditingOwnProfile(t *testing.T) {
	m := setup(t)
	press(m, 'P')
	run(m, m.openProfile(1))
	answer := func(s string) {
		t.Helper()
		if m.prompt == nil {
			t.Fatal("no question")
		}
		m.prompt.input.SetValue(s)
		run(m, m.keyPrompt(tea.KeyPressMsg{Code: tea.KeyEnter}))
	}
	pickItem(t, m, "change my name…")
	answer("Abebe")
	answer("")
	if m.profile.data.Name != "Abebe" {
		t.Errorf("%+v", m.profile.data)
	}
	pickItem(t, m, "change my bio…")
	answer("hello")
	pickItem(t, m, "change my birthday…")
	answer("nonsense")
	if !m.noticeIsErr {
		t.Error("accepted")
	}
	pickItem(t, m, "change my birthday…")
	answer("29 Feb")
	if d := m.profile.data; d.Bio != "hello" || d.Birthday != "29 February" {
		t.Errorf("%+v", d)
	}
}

func TestBirthdays(t *testing.T) {
	for in, want := range map[string][4]int{"7 March 1999": {7, 3, 1999, 1}, "7 mar": {7, 3, 0, 1}, "": {0, 0, 0, 1},
		"1.12.2001": {1, 12, 2001, 1}, "31 Feb": {}, "7 March 2999": {7, 3, 2999, 0}} {
		d, mo, y, ok := birthday(in)
		if ok != (want[3] == 1) || (ok && [3]int{d, mo, y} != [3]int(want[:3])) {
			t.Error(in, d, mo, y, ok)
		}
	}
}

func TestSaveFolderAndCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := setup(t)
	store, err := cache.Open(filepath.Join(t.TempDir(), "c"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var saved Settings
	m.opts = Options{Cache: store, Settings: Settings{CacheMB: 500}, Save: func(s Settings) error { saved = s; return nil }}
	m.backend = cache.Wrap(m.backend, store)

	dir := filepath.Join(t.TempDir(), "my files")
	run(m, m.settingsMenu())
	checkSize(t, m)
	pickLabel(t, m, "folder for saved files")
	typePath(t, m, dir)
	if saved.SaveDir != dir || m.noticeIsErr {
		t.Fatalf("%+v %q", saved, m.notice)
	}
	open(m, meron)
	voice := m.conv.msgs[5]
	run(m, m.save(voice))
	other := t.TempDir()
	run(m, m.saveInto(other, voice))
	for _, d := range []string{dir, other} {
		if list, _ := os.ReadDir(d); len(list) != 1 {
			t.Errorf("%s has %v", d, list)
		}
	}
	m.chooseSaveDir()
	typePath(t, m, "/proc/nope")
	if !m.noticeIsErr || saved.SaveDir != dir {
		t.Error("can't save there", m.notice)
	}

	if store.Size() == 0 {
		t.Fatal("nothing in the cache")
	}
	run(m, m.settingsMenu())
	pickLabel(t, m, "clear the cache")
	if store.Size() != 0 || m.noticeIsErr {
		t.Error("not cleared", store.Size(), m.notice)
	}
	run(m, m.setCache(0))
	if saved.CacheMB != 0 || saved.SaveDir != dir {
		t.Errorf("%+v", saved)
	}
}

func TestCustomSizes(t *testing.T) {
	for in, want := range map[string]int{"300": 300, "300 MB": 300, "1.5gb": 1500, "1,5 GB": 1500, " 2 GB ": 2000, "1": 1,
		"0": 0, "0.4": 0, "-5": 0, "": 0, "lots": 0, "nan": 0, "inf": 0, "1e99 GB": 0} {
		if got, ok := parseMB(in); got != want || ok != (want > 0) {
			t.Errorf("%q: %d %t", in, got, ok)
		}
	}
	m := setup(t)
	store, err := cache.Open(filepath.Join(t.TempDir(), "c"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var saved Settings
	m.opts = Options{Cache: store, Settings: Settings{CacheMB: 500, MemoryMB: 32}, Save: func(s Settings) error { saved = s; return nil }}
	choose := func(open func() tea.Cmd, size string) {
		t.Helper()
		run(m, open())
		checkSize(t, m)
		pickLabel(t, m, "another size…")
		checkSize(t, m)
		m.prompt.input.SetValue(size)
		run(m, m.keyPrompt(tea.KeyPressMsg{Code: tea.KeyEnter}))
	}
	choose(m.chooseCacheSize, "1.2 GB")
	choose(m.chooseMemory, "50")
	if saved.CacheMB != 1200 || saved.MemoryMB != 50 || m.noticeIsErr {
		t.Errorf("%+v %q", saved, m.notice)
	}
	for _, bad := range []string{"0", "big", "5 GB"} {
		if choose(m.chooseMemory, bad); saved.MemoryMB != 50 || !m.noticeIsErr {
			t.Errorf("%s: %+v %q", bad, saved, m.notice)
		}
	}
}

func TestEscGoesBackOneStep(t *testing.T) {
	m := setup(t)
	store, err := cache.Open(filepath.Join(t.TempDir(), "c"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	m.opts = Options{Cache: store, Settings: Settings{CacheMB: 500, MemoryMB: 32}}
	title := func() string {
		if m.menu == nil {
			return ""
		}
		return m.menu.title
	}
	size := "cache size"
	run(m, m.settingsMenu())
	pickLabel(t, m, size)
	if !strings.Contains(screen(m), "esc: back") {
		t.Error("doesn't say that esc goes back")
	}
	pickLabel(t, m, "another size…")
	for _, want := range []string{"cache size", "settings", ""} {
		press(m, tea.KeyEscape)
		if m.prompt != nil || title() != want {
			t.Fatalf("at %q, not %q", title(), want)
		}
		checkSize(t, m)
	}

	run(m, m.settingsMenu())
	pickLabel(t, m, size)
	pickLabel(t, m, "cancel")
	if title() != "settings" || m.menu.items[m.menu.cursor].label != size {
		t.Error("cancel should go back to where we were", title())
	}
	pickLabel(t, m, "all keys")
	if press(m, tea.KeyEscape); m.help || title() != "settings" {
		t.Error("from the keys", title())
	}
	pickLabel(t, m, "my profile")
	if m.profile == nil || m.menu != nil {
		t.Fatal("no profile")
	}
	if press(m, tea.KeyEscape); m.profile != nil || title() != "settings" {
		t.Error("from the profile", title())
	}
	pickLabel(t, m, size)
	if press(m, 'q'); m.menu != nil {
		t.Error("q closes everything")
	}

	// Picking something is the end of it.
	run(m, m.settingsMenu())
	pickLabel(t, m, size)
	pickLabel(t, m, "up to 250 MB")
	if m.menu != nil {
		t.Error("still open", title())
	}
	run(m, m.openProfile(meron))
	if press(m, tea.KeyEscape); m.menu != nil || m.profile != nil {
		t.Error("other profiles just close")
	}
}

func TestSettingsAreGrouped(t *testing.T) {
	m := setup(t)
	store, err := cache.Open(filepath.Join(t.TempDir(), "c"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	m.opts = Options{Cache: store, Notify: &board{}, QuitAll: func() {}, Settings: Settings{CacheMB: 500, MemoryMB: 32}}
	for _, size := range [][2]int{{120, 40}, {80, 24}, {64, 18}, {40, 20}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.settingsMenu()
		checkSize(t, m)
		if size[0] >= 40 && !strings.Contains(screen(m), "general") {
			t.Error("the first title is missing", screen(m))
		}
		for i := range m.menu.items { // down to the end, never onto a title
			if m.menu.items[m.menu.cursor].gap {
				t.Fatal("on a title", i)
			}
			press(m, 'j')
		}
		if m.menu.cursor != len(m.menu.items)-1 {
			t.Error("can't reach the end")
		}
		checkSize(t, m)
		for range m.menu.items {
			press(m, 'k')
		}
		if it := m.menu.items[m.menu.cursor]; it.label != "my profile" {
			t.Error("can't go back up", it.label)
		}
		if size[0] >= 40 && !strings.Contains(screen(m), "general") {
			t.Error("the title is gone after scrolling back", screen(m))
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	// The values are below each other.
	at := func(value string) int {
		for _, l := range strings.Split(screen(m), "\n") {
			if i := strings.Index(l, value); i >= 0 {
				return ansi.StringWidth(l[:i])
			}
		}
		t.Fatalf("no %q in\n%s", value, screen(m))
		return 0
	}
	if a, b := at("up to 500 MB"), at("synced with"); a != b || a != at("purple") {
		t.Error("not in one column", screen(m))
	}
	clickOn(t, m, "files and storage", tea.MouseLeft)
	if m.menu == nil || m.menu.title != "settings" {
		t.Error("a title does nothing")
	}
	clickOn(t, m, "up to 500 MB", tea.MouseLeft)
	if m.menu == nil || m.menu.title != "cache size" {
		t.Error("a click on the value opens it")
	}
}

func TestClickingTheGapKeepsTheQuestion(t *testing.T) {
	m := setup(t)
	run(m, m.confirmTwice("delete it?", "", "delete it", func() tea.Cmd { return nil }))
	pickLabel(t, m, "delete it")
	question := m.menu
	for y, line := range strings.Split(screen(m), "\n") {
		if strings.Contains(line, "cancel") {
			run(m, m.click(tea.Mouse{X: m.sidebarWidth() + 6, Y: y + 1, Button: tea.MouseLeft}))
		}
	}
	if m.menu != question {
		t.Error("a second click on the same spot closed it")
	}
}
