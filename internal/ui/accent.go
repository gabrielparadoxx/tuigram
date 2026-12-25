package ui

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The accent is the color of borders, links and whatever is selected.

const (
	// DefaultAccent is used if nothing else was chosen.
	DefaultAccent = "purple"
	// AccentTerminal follows the theme of the terminal.
	AccentTerminal = "terminal"
)

// accents are the colors to pick from by name. Each has a shade for dark and one
// for light terminals, and follows when the theme changes. Any other color can
// be used by its code, which always stays the same.
var accents = []struct{ name, dark, light string }{
	{"purple", "#cba6f7", "#8839ef"},
	{"violet", "#a78bfa", "#6d28d9"},
	{"lavender", "#b4befe", "#5b63d3"},
	{"blue", "#89b4fa", "#1e66f5"},
	{"sky", "#89dceb", "#0277b0"},
	{"teal", "#94e2d5", "#117a80"},
	{"mint", "#7ee8b5", "#0b7a55"},
	{"green", "#a6e3a1", "#2f7d22"},
	{"lime", "#c3f27c", "#527a0c"},
	{"yellow", "#f9e2af", "#946200"},
	{"gold", "#ffcb6b", "#a15c07"},
	{"orange", "#fab387", "#c2410c"},
	{"coral", "#ff9e90", "#d1432f"},
	{"red", "#f38ba8", "#d20f39"},
	{"rose", "#f2b8c6", "#b83260"},
	{"pink", "#f5a2d8", "#c0268c"},
	{"magenta", "#ee82ee", "#a21caf"},
	{"gray", "#b8bfd6", "#5c5f77"},
	{"white", "#ffffff", "#ffffff"},
	{"black", "#000000", "#000000"},
}

// hardToRead is the contrast to the background below which we warn.
const hardToRead = 2.5

// luminance is how bright a color looks, from 0 to 1, as defined by the WCAG.
func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	part := func(v uint32) float64 {
		f := float64(v) / 0xffff
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*part(r) + 0.7152*part(g) + 0.0722*part(b)
}

// contrast is from 1 for equal colors to 21 for black on white.
func contrast(a, b color.Color) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// hard reports whether a color is hard to read on the background, be it light or
// dark. Without knowing the background we don't warn.
func (p palette) hard(c color.Color) bool { return p.bg != nil && contrast(c, p.bg) < hardToRead }

// light reports whether the terminal has a light background. Until it told us,
// we expect a dark one.
func (p palette) light() bool { return p.bg != nil && luminance(p.bg) > 0.3 }

// named returns the shade of a color from the list which fits the terminal.
func (p palette) named(name string) (hex string, ok bool) {
	for _, a := range accents {
		if a.name == name {
			if p.light() {
				return a.light, true
			}
			return a.dark, true
		}
	}
	return "", false
}

// parseAccent reads a color like #cba6f7, cba6f7 or #fff, and returns it in the
// first form.
func parseAccent(s string) (hex string, c color.RGBA, ok bool) {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 6 {
		return "", color.RGBA{}, false
	}
	return "#" + s, color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}, true
}

// accentColor is the color for the chosen accent. What can't be read, such as a
// typo in the settings file, counts as the default.
func (p palette) accentColor() color.Color {
	if p.accent == AccentTerminal {
		// Themes usually give the cursor their accent color. A gray one isn't.
		if p.cursor != nil && colorful(p.cursor) {
			return p.cursor
		}
		return lipgloss.Color("5")
	}
	hex, ok := p.named(strings.ToLower(strings.TrimSpace(p.accent)))
	if !ok {
		hex = p.accent
	}
	if _, c, ok := parseAccent(hex); ok {
		return c
	}
	hex, _ = p.named(DefaultAccent)
	_, c, _ := parseAccent(hex)
	return c
}

// accentLabel names a color from the settings.
func accentLabel(accent string) string {
	if accent == AccentTerminal {
		return tr("same as the terminal")
	}
	name := strings.ToLower(strings.TrimSpace(accent))
	if _, ok := (palette{}).named(name); ok {
		return tr(name)
	}
	if hex, _, ok := parseAccent(accent); ok {
		return hex
	}
	return tr(DefaultAccent)
}

// setAccent recolors everything at once and keeps the choice.
func (m *Model) setAccent(accent string) tea.Cmd {
	m.palette.accent = accent
	m.applyTheme()
	ok := trf("Color: %s", accentLabel(accent))
	if m.palette.hard(cAccent) {
		ok += tr(", which is hard to read on your background")
	}
	return m.keep(func(s *Settings) { s.Accent = accent }, ok)
}

func (m *Model) chooseAccent() tea.Cmd {
	now := accentLabel(m.opts.Settings.Accent)
	var items []menuItem
	add := func(label, accent string) {
		p := m.palette
		p.accent = accent
		it := menuItem{label: label, tint: p.accentColor(), run: func() tea.Cmd { return m.setAccent(accent) }}
		if accentLabel(accent) == now {
			it.note = tr("(now)")
		}
		if accent != AccentTerminal && p.hard(it.tint) {
			it.note = strings.TrimSpace(trf("(hard to read on your background) %s", it.note))
		}
		items = append(items, it)
	}
	items = append(items, menuItem{label: tr("pick from all colors…"), run: m.openSpectrum}, menuItem{label: tr("type a color code…"), run: func() tea.Cmd {
		value := ""
		if strings.HasPrefix(now, "#") {
			value = now
		}
		return m.ask(tr("color code"), tr("as on websites, like #cba6f7"), value, 7, func(s string) tea.Cmd {
			if s == "" {
				return nil
			}
			hex, _, ok := parseAccent(s)
			if !ok {
				return m.say(tr("That has to be a color like #cba6f7"), true)
			}
			return m.setAccent(hex)
		})
	}})
	add(accentLabel(AccentTerminal), AccentTerminal)
	from := tr("(its cursor color)")
	if c := m.palette.cursor; c == nil || !colorful(c) {
		from = tr("(it has no cursor color, so its magenta)")
	}
	last := &items[len(items)-1]
	last.note = strings.TrimSpace(from + " " + last.note)
	for _, a := range accents {
		add(tr(a.name), a.name)
	}
	items = append(items, menuItem{label: tr("cancel")})
	note := tr("Named colors have a lighter and a darker shade, and use the one for your background.")
	return m.showMenu(tr("color of the app"), note, items...)
}
