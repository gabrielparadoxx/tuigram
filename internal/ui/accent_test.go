package ui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestParseAccent(t *testing.T) {
	for in, want := range map[string]string{"#cba6f7": "#cba6f7", "CBA6F7": "#cba6f7", " #fff ": "#ffffff",
		"": "", "#": "", "purple": "", "#12345": "", "#12345g": "", "+12345": "", "ሰ": ""} {
		if got, _, ok := parseAccent(in); got != want || ok != (want != "") {
			t.Errorf("%q: %q %t", in, got, ok)
		}
	}
}

func TestChooseAccent(t *testing.T) {
	defer palette{}.apply()
	m := setup(t)
	purple, blue := color.RGBA{0xcb, 0xa6, 0xf7, 255}, color.RGBA{0x89, 0xb4, 0xfa, 255}
	is := func(want color.Color, when string) {
		t.Helper()
		if cAccent != want {
			t.Errorf("%s: %v, not %v", when, cAccent, want)
		}
	}
	m.Update(tea.CursorColorMsg{Color: color.RGBA{0, 200, 0, 255}})
	is(purple, "the default doesn't depend on the terminal")

	var saved Settings
	m.opts.Save = func(s Settings) error { saved = s; return nil }
	run(m, m.settingsMenu())
	checkSize(t, m)
	pickLabel(t, m, "color")
	checkSize(t, m)
	if s := screen(m); !strings.Contains(s, "● blue") || !strings.Contains(s, "● purple  (now)") {
		t.Errorf("no colors to pick from:\n%s", s)
	}
	pickLabel(t, m, "blue")
	is(blue, "picked")
	if saved.Accent != "blue" {
		t.Error("saved", saved.Accent)
	}

	typed := func(s string) {
		run(m, m.chooseAccent())
		pickLabel(t, m, "type a color code…")
		m.prompt.input.SetValue(s)
		run(m, m.keyPrompt(tea.KeyPressMsg{Code: tea.KeyEnter}))
	}
	typed("nope")
	if is(blue, "a typo"); !m.noticeIsErr || saved.Accent != "blue" {
		t.Error("a typo should change nothing", saved.Accent)
	}
	typed("102030")
	is(color.RGBA{0x10, 0x20, 0x30, 255}, "typed")

	run(m, m.chooseAccent())
	pickLabel(t, m, "same as the terminal")
	is(color.RGBA{0, 200, 0, 255}, "from the terminal")
	if saved.Accent != AccentTerminal {
		t.Error("saved", saved.Accent)
	}

	m.palette.accent = "typo in the file"
	m.applyTheme()
	is(purple, "unreadable")

	run(m, m.openProfile(m.backend.Self()))
	if !strings.Contains(labels(m.profileItems()), "change the color of the app…") {
		t.Error("not in the own profile")
	}
}

// Every named color has to be readable on the terminals it's for.
func TestAccentsAreReadable(t *testing.T) {
	darkBG, lightBG := color.RGBA{0x1e, 0x1e, 0x2e, 255}, color.RGBA{0xef, 0xf1, 0xf5, 255}
	for _, a := range accents {
		if a.name == "black" || a.name == "white" {
			continue // people get what they ask for, with a warning
		}
		for hex, bg := range map[string]color.Color{a.dark: darkBG, a.light: lightBG} {
			_, c, ok := parseAccent(hex)
			if got := contrast(c, bg); !ok || got < 4 {
				t.Errorf("%s: %s has a contrast of %.1f", a.name, hex, got)
			}
		}
	}
}

func TestLightTerminals(t *testing.T) {
	defer palette{}.apply()
	m := setup(t)
	is := func(want, when string) {
		t.Helper()
		if hexOf(cAccent) != want {
			t.Errorf("%s: %s, not %s", when, hexOf(cAccent), want)
		}
	}
	is("#cba6f7", "dark")
	m.Update(tea.BackgroundColorMsg{Color: color.White})
	is("#8839ef", "light")
	run(m, m.chooseAccent())
	checkSize(t, m)
	pickLabel(t, m, "green")
	is("#2f7d22", "picked on light")
	m.Update(tea.BackgroundColorMsg{Color: color.Black})
	is("#a6e3a1", "the theme changed")

	run(m, m.chooseAccent())
	for _, it := range m.menu.items {
		if hard := strings.Contains(it.note, "hard to read"); hard != (it.label == "black") {
			t.Errorf("%s on black: %q", it.label, it.note)
		}
	}
	pickLabel(t, m, "black")
	is("#000000", "black")

	// A code is meant exactly, but some are hard to read.
	m.setAccent("#ffffcc")
	m.Update(tea.BackgroundColorMsg{Color: color.White})
	is("#ffffcc", "a code")
	run(m, m.openSpectrum())
	if !strings.Contains(screen(m), "hard to read") {
		t.Error("no warning")
	}
}

// The warning is about the background there is: white is as bad on white as black
// is on black.
func TestHardToReadBothWays(t *testing.T) {
	defer palette{}.apply()
	m := setup(t)
	const warning = "hard to read"
	for _, c := range []struct {
		bg         color.Color
		bad, good  string
		badC, okay string // codes
	}{
		{color.White, "white", "black", "#ffffcc", "#102030"},
		{color.RGBA{0xef, 0xf1, 0xf5, 255}, "white", "black", "#ffffcc", "#102030"},
		{color.Black, "black", "white", "#102030", "#ffffcc"},
		{color.RGBA{0x1e, 0x1e, 0x2e, 255}, "black", "white", "#102030", "#ffffcc"},
	} {
		m.Update(tea.BackgroundColorMsg{Color: c.bg})
		run(m, m.chooseAccent())
		for _, it := range m.menu.items {
			if strings.Contains(it.note, warning) != (it.label == c.bad) {
				t.Errorf("%s on %s: %q", it.label, hexOf(c.bg), it.note)
			}
		}
		m.menu = nil
		for _, accent := range []string{c.bad, c.badC, c.good, c.okay} {
			bad := accent == c.bad || accent == c.badC
			if m.setAccent(accent); strings.Contains(m.notice, warning) != bad {
				t.Errorf("%s on %s: %q", accent, hexOf(c.bg), m.notice)
			}
			run(m, m.openSpectrum())
			if strings.Contains(screen(m), warning+" on your") != bad {
				t.Errorf("the square with %s on %s", accent, hexOf(c.bg))
			}
			m.menu, m.notice = nil, ""
		}
	}
}
