package ui

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

func speak(t *testing.T, code string) {
	t.Helper()
	lang.Use(code)
	t.Cleanup(func() { lang.Use("en") })
}

// The window has to be filled exactly, however long or wide the words are.
func TestEveryLanguageFits(t *testing.T) {
	for _, l := range lang.All {
		t.Run(l.Code, func(t *testing.T) {
			speak(t, l.Code)
			for name, show := range map[string]func(m *Model){
				"sidebar":   func(m *Model) { m.setFocus(onSidebar) },
				"messages":  func(m *Model) { m.setFocus(onMessages) },
				"composer":  func(m *Model) { m.setFocus(onComposer) },
				"reply":     func(m *Model) { m.setFocus(onMessages); press(m, 'k'); press(m, 'r') },
				"menu":      func(m *Model) { m.setFocus(onMessages); press(m, 'k'); press(m, 'm') },
				"help":      func(m *Model) { m.setFocus(onMessages); press(m, '?') },
				"settings":  func(m *Model) { m.settingsMenu() },
				"languages": func(m *Model) { m.chooseLanguage() },
				"colors":    func(m *Model) { m.chooseAccent() },
				"folders":   func(m *Model) { m.folderMenu() },
				"new":       func(m *Model) { m.setFocus(onSidebar); press(m, 'n') },
				"search":    func(m *Model) { m.setFocus(onSearch) },
				"picker":    func(m *Model) { m.openPicker(m.pickTab) },
				"prompt":    func(m *Model) { m.ask(tr("new group"), tr("its name"), "", 128, func(string) tea.Cmd { return nil }) },
				"group":     func(m *Model) { m.groupMenu(nerds) },
				"leaving":   func(m *Model) { m.askJoin(chat.Invite{Name: "Go", Kind: chat.Channel, Members: 3, Approval: true}) },
			} {
				m := setup(t)
				open(m, nerds)
				show(m)
				for _, size := range [][2]int{{100, 30}, {64, 20}, {40, 14}} {
					m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					lines := strings.Split(m.View().Content, "\n")
					if len(lines) != m.height {
						t.Errorf("%s at %v: %d lines", name, size, len(lines))
					}
					for i, line := range lines {
						if w := ansi.StringWidth(line); w != m.width {
							t.Errorf("%s at %v: line %d is %d wide: %q", name, size, i, w, ansi.Strip(line))
						}
					}
				}
			}
		})
	}
}

// What is in tables is translated when it shows, so no call names the text.
func TestTablesAreTranslated(t *testing.T) {
	speak(t, "ru") // where no English word can hide
	latin := regexp.MustCompile(`[A-Za-z]{3,}`)
	check := func(s string) {
		t.Helper()
		if tr(s) == s {
			t.Errorf("no translation of %q", s)
		}
	}
	for _, f := range folders {
		check(f.name)
	}
	for _, s := range memberTabs {
		check(s)
	}
	for _, r := range chat.Rights {
		check(r.Name)
	}
	for _, a := range accents {
		check(a.name)
	}
	for _, b := range searchBots {
		check(b.about)
	}
	check(string(errSearchGIFs))

	m := setup(t)
	names := regexp.MustCompile(`(?i)telegram|tuigram|gif|enter|ctrl|shift|space|text|link|pic|vid|wiki|cats|username|alt|tab|esc|from:|has:|after:|before:`)
	for _, l := range m.helpText() {
		if rest := names.ReplaceAllString(ansi.Strip(l), ""); latin.MatchString(rest) {
			t.Errorf("English in the help: %q", ansi.Strip(l))
		}
	}
	for _, f := range []focus{onSidebar, onMessages, onComposer, onSearch, onPicker, onPath} {
		m.focus = f
		m.width = 300
		if rest := names.ReplaceAllString(ansi.Strip(m.hints()), ""); regexp.MustCompile(`[a-z]{4,}`).MatchString(rest) {
			t.Errorf("English in the hints: %q", ansi.Strip(m.hints()))
		}
	}
}

func TestChoosingALanguage(t *testing.T) {
	t.Cleanup(func() { lang.Use("en") })
	m := setup(t)
	var saved Settings
	m.opts.Save = func(s Settings) error { saved = s; return nil }
	open(m, meron)
	m.chooseLanguage()
	if len(m.menu.items) != len(lang.All)+2 {
		t.Fatalf("%d items", len(m.menu.items))
	}
	for _, it := range m.menu.items {
		if it.label == "Deutsch" {
			it.run()
		}
	}
	m.menu = nil
	if saved.Language != "de" || m.opts.Settings.Language != "de" {
		t.Errorf("saved %q", saved.Language)
	}
	m.setFocus(onSidebar)
	for _, want := range []string{"Ordner", "/ suchen", "ungelesen"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("no %q in\n%s", want, screen(m))
		}
	}
	// What people wrote is theirs.
	if tr("Meron") != "Meron" {
		t.Error("a name got translated")
	}
}

// Buttons have other sizes in other languages, and have to work anywhere on them.
func TestClicksInOtherLanguages(t *testing.T) {
	for _, code := range []string{"de", "zh", "ru", "am", "ar", "pl", "vi", "tr"} {
		speak(t, code)
		m := setup(t)
		open(m, meron)
		m.setFocus(onMessages)
		press(m, 'k')
		press(m, 'r')
		if m.replyTo == 0 {
			t.Fatal("not replying")
		}
		clickLast(t, m, tr("esc cancels"))
		if m.replyTo != 0 {
			t.Errorf("%s: the end of %q doesn't cancel the reply", code, tr("esc cancels"))
		}
		m.setFocus(onMessages)
		press(m, '?')
		if !m.help {
			t.Fatal("no help")
		}
		clickLast(t, m, tr("close"))
		if m.help {
			t.Errorf("%s: %q doesn't close the help", code, tr("close"))
		}
	}
}

// clickLast clicks on the last letter of a text.
func clickLast(t *testing.T, m *Model, text string) {
	t.Helper()
	for y, l := range strings.Split(screen(m), "\n") {
		if at := strings.LastIndex(l, text); at >= 0 {
			click(m, ansi.StringWidth(l[:at]+text)-1, y)
			return
		}
	}
	t.Fatalf("no %q in\n%s", text, screen(m))
}
