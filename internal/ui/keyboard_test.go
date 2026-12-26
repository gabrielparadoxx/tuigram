package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func strike(m *Model, r rune) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	return cmd
}

func TestEveryKeyHasItsPlace(t *testing.T) {
	if a, b, c := len([]rune(cyrillicKeys)), len(latinKeys), len(latinShifted); a != b || b != c {
		t.Fatalf("%d letters, %d keys, %d with shift", a, b, c)
	}
	for cyrillic, us := range map[rune]rune{'о': 'j', 'л': 'k', 'Е': 'T', 'К': 'R', 'П': 'G', 'Ь': 'M', 'Ф': 'A', 'Ы': 'S', 'І': 'S', 'і': 's',
		'З': 'P', 'А': 'F', 'х': '[', 'ъ': ']', 'ї': ']', 'б': ',', 'ю': '.', 'ё': '`', 'Ж': ':', 'є': '\'', 'Э': '"'} {
		if got := (keyboard{}).usKey(tea.KeyPressMsg{Code: cyrillic, Text: string(cyrillic)}, false, false); got.String() != string(us) {
			t.Errorf("%c is %s, want %c", cyrillic, got, us)
		}
	}
}

func TestKeysOnACyrillicKeyboard(t *testing.T) {
	m := setup(t)
	m.setFocus(onSidebar)
	first := m.cursor
	strike(m, 'о')
	if m.cursor == first {
		t.Fatal("о should move down")
	}
	if strike(m, 'л'); m.cursor != first {
		t.Error("л should move up")
	}
	for r, title := range map[rune]string{'т': "new", 'б': "settings", ',': "settings"} {
		strike(m, r)
		if m.menu == nil || title == "settings" && m.menu.title != title {
			t.Errorf("%c opens nothing", r)
		}
		m.uncover()
	}
	open(m, nerds)
	m.setFocus(onMessages)
	last := m.conv.selected
	if strike(m, 'л'); m.conv.selected == last {
		t.Error("л should pick the message before")
	}
	if strike(m, 'к'); m.replyTo == 0 || m.focus != onComposer {
		t.Error("к should reply")
	}

	// What is written stays, also in the other fields.
	for _, r := range "Общий,. \"" {
		strike(m, r)
	}
	if got := m.composer.Value(); got != "Общий,. \"" {
		t.Errorf("wrote %q", got)
	}
	m.setFocus(onSearch)
	for _, r := range "іїєґ" {
		strike(m, r)
	}
	if got := m.search.Value(); got != "іїєґ" {
		t.Errorf("searched for %q", got)
	}
	m.ask("x", "", "", 50, func(string) tea.Cmd { return nil })
	if strike(m, 'о'); m.prompt.input.Value() != "о" {
		t.Errorf("answered %q", m.prompt.input.Value())
	}
	m.prompt = nil
	m.showSearch("x", "", menuItem{label: "one"})
	if strike(m, 'о'); m.menu.query != "о" {
		t.Errorf("narrowed down to %q", m.menu.query)
	}
	m.uncover()

	// With ctrl it isn't text.
	m.setFocus(onComposer)
	m.Update(tea.KeyPressMsg{Code: 'л', Mod: tea.ModCtrl})
	if m.focus != onSearch {
		t.Error("ctrl+л should jump to a chat")
	}
	m.setFocus(onComposer)
	m.composer.SetValue("текст")
	m.Update(tea.KeyPressMsg{Code: 'ф', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'л', Mod: tea.ModAlt})
	if m.composer.Value() != "текст" {
		t.Errorf("%q", m.composer.Value())
	}
}

// The signs are on other keys, and which layout it is only shows with a letter.
func TestSignsOnACyrillicKeyboard(t *testing.T) {
	m := setup(t)
	m.setFocus(onSidebar)
	strike(m, '.')
	if m.focus != onSidebar {
		t.Fatal(". does something on other keyboards")
	}
	strike(m, 'о')
	if strike(m, '.'); m.focus != onSearch {
		t.Error(". is on the key of /")
	}
	m.setFocus(onSidebar)
	strike(m, 'о')
	if strike(m, '?'); !m.help {
		t.Error("? is on another key, but it's still that sign")
	}
	m.help = false
	if k, _ := m.usual(tea.KeyPressMsg{Code: '"', Text: `"`}); k.String() != "@" {
		t.Errorf("shift+2 is %s", k)
	}
	if k, _ := m.usual(tea.KeyPressMsg{Code: 'б', Mod: tea.ModAlt}); k.String() != "alt+," {
		t.Errorf("alt+б is %s", k)
	}
	if k, _ := m.usual(tea.KeyPressMsg{Code: 'х', Mod: tea.ModAlt}); k.String() != "alt+[" {
		t.Errorf("alt+х is %s", k)
	}
	m.play = &playing{}
	m.playerOn = true
	if k, _ := m.usual(tea.KeyPressMsg{Code: '.', Text: "."}); k.String() != "." {
		t.Errorf(". in the player is %s", k)
	}
	m.play, m.playerOn = nil, false
	strike(m, 'j')
	if k, _ := m.usual(tea.KeyPressMsg{Code: '.', Text: "."}); k.String() != "." {
		t.Errorf(". after switching back is %s", k)
	}
}

// Terminals which report the key itself know better than the table.
func TestKeysTheTerminalKnows(t *testing.T) {
	m := setup(t)
	m.setFocus(onMessages)
	for _, c := range []struct {
		key  tea.KeyPressMsg
		want string
	}{
		{tea.KeyPressMsg{Code: 'и', Text: "и", BaseCode: 'i'}, "i"}, // Bulgarian or Serbian
		{tea.KeyPressMsg{Code: 'И', Text: "И", BaseCode: 'i'}, "I"},
		{tea.KeyPressMsg{Code: 'и', Mod: tea.ModCtrl, BaseCode: 'i'}, "ctrl+i"},
		{tea.KeyPressMsg{Code: 'ö', Text: "ö", BaseCode: ';'}, "ö"}, // others stay as they are
		{tea.KeyPressMsg{Code: 'z', Text: "z", BaseCode: 'y'}, "z"},
		{tea.KeyPressMsg{Code: 'ω', Text: "ω"}, "ω"},
		{tea.KeyPressMsg{Code: tea.KeyEnter}, "enter"},
		{tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}, "shift+enter"},
	} {
		if got, _ := m.usual(c.key); got.String() != c.want {
			t.Errorf("%s is %s, want %s", c.key, got, c.want)
		}
	}
}

func TestMovedKeysOnACyrillicKeyboard(t *testing.T) {
	keys, err := ParseKeys(map[string]string{"j": "n", "n": "ю", "k": "л", "R": "x"})
	if err != nil {
		t.Fatal(err)
	}
	m := setup(t)
	m.opts.Keys = keys
	m.setFocus(onSidebar)
	for pressed, want := range map[rune]string{
		'т': "j", // the key of n
		'ю': "n", // this letter was chosen on purpose
		'л': "k",
		'ч': "R", // the key of x
	} {
		if k, ok := m.usual(tea.KeyPressMsg{Code: pressed, Text: string(pressed)}); !ok || k.String() != want {
			t.Errorf("%c is %s, want %s", pressed, k, want)
		}
	}
	if _, ok := m.usual(tea.KeyPressMsg{Code: 'о', Text: "о"}); ok {
		t.Error("there's nothing on j any more")
	}
	if !strings.Contains(m.opts.Keys.label("k", false), "л") {
		t.Error("the key isn't shown")
	}
}
