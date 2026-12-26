package ui

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/rtl"
)

// Text from right to left, like Arabic and Hebrew. Everything keeps its text in
// the order it's read in, and only what is drawn goes through shown and the
// others here. It has to be cut and wrapped before: afterwards its end may be
// anywhere. None of them changes how wide it is.

// What Settings.RightToLeft can be, besides RightToLeftAuto, also if empty.
const (
	RightToLeftAuto  = "auto"
	RightToLeftFull  = "full"  // order it and join the letters
	RightToLeftWords = "words" // only the order of the words
	RightToLeftOff   = "off"
)

// direction is what is left to do in this terminal. Like the colors, it's the
// same for everything on the screen.
var direction rtl.Mode

// directionOf is what we know about terminals, by the name they report or by
// $TERM. Others may do it themselves, and doing it twice would show it
// backwards again:
//   - kitty turns every word around and joins its letters, but leaves the
//     words in order (see force_ltr in its manual);
//   - Ghostty forces everything from left to right, foot only looks at single
//     characters, and Alacritty has nothing for it.
//
// Left out on purpose are those which do it (GNOME Terminal and others with
// VTE, Konsole, mlterm), and those where it depends on a setting (WezTerm,
// iTerm2).
func directionOf(terminal string) rtl.Mode {
	terminal = strings.TrimPrefix(strings.ToLower(terminal), "xterm-")
	switch {
	case strings.HasPrefix(terminal, "kitty"):
		return rtl.Words
	case strings.HasPrefix(terminal, "ghostty"), strings.HasPrefix(terminal, "alacritty"),
		terminal == "foot", strings.HasPrefix(terminal, "foot-"), strings.HasPrefix(terminal, "foot("):
		return rtl.Full
	}
	return rtl.Off
}

// gotTerminal is the name of the terminal. tmux only passes text on, so what
// counts is the terminal around it.
func (m *Model) gotTerminal(name string) {
	if strings.HasPrefix(strings.ToLower(name), "tmux") {
		return
	}
	m.ownDirection = directionOf(name)
	m.applyDirection()
}

func (m *Model) applyDirection() {
	mode := m.ownDirection
	switch m.opts.Settings.RightToLeft {
	case RightToLeftFull:
		mode = rtl.Full
	case RightToLeftWords:
		mode = rtl.Words
	case RightToLeftOff:
		mode = rtl.Off
	}
	if mode == direction {
		return
	}
	direction = mode
	if m.conv.chat != nil {
		m.conv.layout()
	}
}

// useDirection starts with what $TERM says, until the terminal answers.
func (m *Model) useDirection() {
	m.ownDirection = directionOf(os.Getenv("TERM"))
	m.applyDirection()
}

// shown orders a line of text to be drawn.
func shown(s string) string { return rtl.String(direction, s) }

// fit cuts a text to width and orders it.
func fit(s string, width int) string { return shown(cut(s, width)) }

// fitIn does the same with what is left of a row, and takes it off.
func fitIn(room *int, s string) string {
	s = fit(s, *room)
	*room -= ansi.StringWidth(s)
	return s
}

// shownAs is for a name with a text behind it, like "You: hello", which stays
// in front if only the text is from right to left.
func shownAs(s string) string {
	if name, text, ok := strings.Cut(s, ": "); ok && direction != rtl.Off && !rtl.Has(name) {
		return name + ": " + shown(text)
	}
	return shown(s)
}

// shownParts is for notes like "enter: ok · esc: cancel", whose parts can be
// clicked and stay where they are.
func shownParts(s string) string {
	if direction == rtl.Off || !rtl.Has(s) {
		return s
	}
	parts := strings.Split(s, " · ")
	for i, p := range parts {
		parts[i] = shownAs(p)
	}
	return strings.Join(parts, " · ")
}

// shownAfter is for what follows something else in a row, like " edited" or
// ": look on Telegram". The space in front stays there.
func shownAfter(s string) string {
	text := strings.TrimLeft(s, " :,·")
	return s[:len(s)-len(text)] + shown(text)
}

// shownTitle is for the title of a box. The sidebar button stays in front.
func shownTitle(s string) string {
	if name, ok := strings.CutPrefix(s, icons.menu+" "); ok {
		return icons.menu + " " + shownParts(name)
	}
	return shownParts(s)
}

// ordered is shown for a paragraph which is already wrapped.
func ordered(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range rtl.Lines(direction, lines, rtl.Auto) {
		out[i] = l.Text
	}
	return out
}

// wrapShown wraps a text without styles.
func wrapShown(s string, width int) []string {
	if direction == rtl.Off || !rtl.Has(s) {
		return wrap(s, width)
	}
	var out []string
	for part := range strings.SplitSeq(s, "\n") {
		out = append(out, ordered(wrap(part, width))...)
	}
	return out
}

func directionLabel(how string) string {
	switch how {
	case RightToLeftFull:
		return tr("order it and join the letters")
	case RightToLeftWords:
		return tr("only order the words")
	case RightToLeftOff:
		return tr("leave it to the terminal")
	}
	return tr("automatic")
}

// chooseDirection shows the same words in every way, so that whoever can read
// them sees which one is right here.
func (m *Model) chooseDirection() tea.Cmd {
	const sample = "سلام دنیا (שלום)"
	item := func(how string, mode rtl.Mode) menuItem {
		return menuItem{label: directionLabel(how), value: rtl.String(mode, sample), drawn: true, run: func() tea.Cmd {
			m.opts.Settings.RightToLeft = how
			m.applyDirection()
			return m.keep(func(s *Settings) { s.RightToLeft = how }, trf("Right-to-left text: %s", directionLabel(how)))
		}}
	}
	return m.showMenu(tr("right-to-left text"), tr("Arabic, Persian and Hebrew. Pick the line that looks right, with joined letters. Copying always gives the original text."),
		item(RightToLeftAuto, m.ownDirection), item(RightToLeftFull, rtl.Full), item(RightToLeftWords, rtl.Words), item(RightToLeftOff, rtl.Off),
		menuItem{label: tr("cancel")})
}
