package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/rtl"
)

// drawing draws as for a terminal of some kind.
func drawing(t *testing.T, mode rtl.Mode) {
	t.Helper()
	direction = mode
	t.Cleanup(func() { direction = rtl.Off })
}

const hi, there = "سلام", "دنیا"

func persian(m *Model) []chat.Message {
	at := time.Now().Add(-time.Hour)
	return []chat.Message{
		{ID: 1, ChatID: meron, Sender: "علی رضا", Text: hi + " " + there + "، «چطوری؟» ۱۲۳", Date: at},
		{ID: 2, ChatID: meron, Sender: "علی رضا", Text: strings.Repeat("این یک پیام بلند است که در چند خط جا می‌شود. ", 6), Date: at, Forward: "خبر روز"},
		{ID: 3, ChatID: meron, Sender: "Me", Out: true, Text: "ab " + hi + " cd " + there, ReplyTo: 1, Date: at, Edited: true},
		{ID: 4, ChatID: meron, Sender: "علی رضا", Media: "نظرسنجی", Date: at, Poll: &chat.Poll{Question: "کدام بهتر است؟", Total: 3, Options: []chat.PollOption{{Text: "این یکی", Votes: 1, Chosen: true}, {Text: "آن یکی", Votes: 2}}}},
		{ID: 5, ChatID: meron, Sender: "علی رضا", Text: "x := \"" + hi + "\"\nplain", Entities: []chat.Entity{{Style: chat.Pre, From: 0, To: 15, Lang: "go"}}, Date: at},
		{ID: 6, ChatID: meron, Sender: "علی رضا", Service: true, Text: "علی رضا نام گروه را عوض کرد", Date: at},
		{ID: 7, ChatID: meron, Sender: "علی رضا", Text: "ببین", Date: at, Buttons: [][]chat.Button{{{Text: "بله"}, {Text: "نه", Kind: chat.LinkButton}}},
			Web: &chat.WebPage{Site: "سایت خبری", Title: "یک خبر تازه", Text: strings.Repeat("توضیح کوتاه درباره خبر ", 9)}},
	}
}

// speakPersian fills everything on the screen with text from right to left.
func speakPersian(t *testing.T) *Model {
	m := setup(t)
	open(m, meron)
	c := m.chat(meron)
	c.Name, c.Preview, c.PhotoID = "علی رضا", "علی: "+hi+" "+there, 0
	m.conv.pins = []chat.Message{{ID: 1, Sender: "علی", Text: hi}, {ID: 2, Sender: "علی", Text: hi}}
	show(m, persian(m)...)
	return m
}

// unjoined finds letters which should have been joined.
func unjoined(s string) string {
	for _, l := range strings.Split(s, "\n") {
		for _, r := range l {
			if r >= 0x622 && r <= 0x6D3 && r != 0x640 && !(r >= 0x64B && r <= 0x671) {
				return l
			}
		}
	}
	return ""
}

// Whatever is on the screen went through shown once, and nothing moved by it.
func TestRightToLeftEverywhere(t *testing.T) {
	views := map[string]func(m *Model){
		"sidebar":  func(m *Model) { m.setFocus(onSidebar) },
		"messages": func(m *Model) { m.setFocus(onMessages) },
		"reply":    func(m *Model) { m.setFocus(onMessages); m.replyTo = 1 },
		"menu":     func(m *Model) { m.setFocus(onMessages); m.conv.selected = 1; press(m, 'm') },
		"pins":     func(m *Model) { m.showPins() },
		"help":     func(m *Model) { m.openHelp() },
		"settings": func(m *Model) { m.settingsMenu() },
		"finder": func(m *Model) {
			m.finder = &finder{chatID: meron, name: "علی رضا", query: hi, list: persian(m), end: true}
		},
		"profile": func(m *Model) {
			m.profile = &profileView{id: meron, data: chat.Profile{ID: meron, Name: "علی رضا", Bio: strings.Repeat("برنامه نویس ", 9), Status: "online"}}
		},
		"members": func(m *Model) {
			m.members = &membersView{chatID: nerds, list: []chat.Member{{ID: 3, Name: "علی رضا", Username: "ali", Role: chat.Admin}}}
		},
		"shared": func(m *Model) {
			m.shared = &sharedView{id: meron, name: "علی رضا", kind: chat.Files, list: []chat.Message{{ID: 1, Sender: "علی", File: &chat.File{Name: "گزارش نهایی.pdf", Size: 2000}}}}
		},
		"notice": func(m *Model) { m.say("کپی شد", false) },
		"draft":  func(m *Model) { m.drafts[11] = "پیش نویس"; m.setFocus(onSidebar) },
		"call": func(m *Model) {
			m.calls = append(m.calls, chat.Call{ID: 1, From: chat.Profile{ID: 5, Name: "علی رضا"}})
		},
	}
	for _, code := range []string{"en", "ar"} {
		speak(t, code)
		for _, mode := range []rtl.Mode{rtl.Words, rtl.Full} {
			for name, show := range views {
				drawing(t, mode)
				m := speakPersian(t)
				show(m)
				for _, size := range [][2]int{{100, 40}, {64, 20}, {40, 14}, {30, 12}} {
					m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					checkSize(t, m)
					if mode != rtl.Full {
						continue
					}
					if l := unjoined(screen(m)); l != "" {
						t.Errorf("%s in %s at %v: %q", name, code, size, l)
					}
				}
			}
		}
	}
}

// Each letter on the screen leads to the one in the text, so what is selected
// and copied is the text as it was written.
func TestSelectingRightToLeft(t *testing.T) {
	text := "ab " + hi + " cd\n" + there + " " + hi + "! (xy)\n" + strings.Repeat("می\u200cخواهم بلا ", 12)
	for _, mode := range []rtl.Mode{rtl.Words, rtl.Full} {
		drawing(t, mode)
		m := setup(t)
		open(m, meron)
		m.setFocus(onMessages)
		msg := chat.Message{ID: 1, Text: text, Sender: "x"}
		for _, out := range []bool{false, true} {
			msg.Out = out
			show(m, msg)
			seen := make([]bool, len(text))
			for _, r := range m.conv.textRows(1) {
				for _, c := range r.cells {
					from, to := letterAt([]textRow{r}, r.line, r.col+c.x)
					if from != c.from || to != c.to {
						t.Errorf("%q leads to %q", text[c.from:c.to], text[from:to])
					}
					for i := c.from; i < c.to; i++ {
						seen[i] = true
					}
					if text[c.from] < 0x80 && !strings.ContainsAny(text[c.from:c.to], "() ") {
						if got := ansi.Strip(ansi.Cut(m.conv.lines[r.line], r.col+c.x, r.col+c.x+c.w)); got != text[c.from:c.to] {
							t.Errorf("%q on screen is %q", got, text[c.from:c.to])
						}
					}
				}
			}
			for i, ok := range seen {
				if !ok && text[i] != ' ' && text[i] != '\n' {
					t.Fatalf("%q can't be reached", text[i:])
				}
			}
		}

		// All of the second line, from its start on the right to the left.
		msg.Out = false
		show(m, msg)
		row := m.conv.textRows(1)[1]
		y := 1 + row.line - m.conv.offset + max(0, m.conv.height-len(m.conv.lines))
		left := m.sidebarWidth() + 2 + row.col
		wide := ansi.StringWidth(there + " " + hi + "! (xy)")
		m.Update(tea.MouseClickMsg{X: left + wide + 3, Y: y, Button: tea.MouseLeft})
		m.Update(tea.MouseMotionMsg{X: left, Y: y, Button: tea.MouseLeft})
		checkSize(t, m)
		m.Update(tea.MouseReleaseMsg{X: left, Y: y, Button: tea.MouseLeft})
		if m.menu == nil {
			t.Fatal("nothing selected")
		}
		if got, want := copied(m.choose(0)), there+" "+hi+"! (xy)"; got != want {
			t.Errorf("copied %q, want %q", got, want)
		}

		// A part over a change of direction is in two places.
		first := m.conv.textRows(1)[0]
		m.conv.part = selectedPart{1, 0, len("ab ") + len("سل")}
		lines := append([]string(nil), m.conv.lines...)
		m.conv.highlight(lines, 0)
		if n := strings.Count(strings.ReplaceAll(lines[first.line], "\x1b[7m\x1b[m", ""), "\x1b[7m"); n != 2 {
			t.Errorf("%d parts marked in %q", n, lines[first.line])
		}
		if ansi.Strip(lines[first.line]) != ansi.Strip(m.conv.lines[first.line]) {
			t.Error("marking moved the text")
		}
	}
}

// Only what is drawn changes.
func TestRightToLeftKeepsTheText(t *testing.T) {
	drawing(t, rtl.Full)
	m := setup(t)
	open(m, meron)
	show(m, chat.Message{ID: 1, ChatID: meron, Sender: "علی", Text: hi + " " + there})
	want := rtl.String(rtl.Full, hi+" "+there)
	if !strings.Contains(screen(m), strings.TrimRight(want, " ")) || strings.Contains(screen(m), hi) {
		t.Errorf("not in order:\n%s", screen(m))
	}
	m.setFocus(onMessages)
	m.conv.selected = 1
	if got := copied(press(m, 'y')); got != hi+" "+there {
		t.Errorf("copied %q", got)
	}
	m.setFocus(onComposer)
	m.composer.SetValue(hi)
	run(m, m.send())
	got, _ := m.backend.History(t.Context(), chat.HistoryQuery{Chat: meron, Limit: 1})
	if got[0].Text != hi {
		t.Errorf("sent %q", got[0].Text)
	}
}

func TestHiddenRightToLeft(t *testing.T) {
	drawing(t, rtl.Full)
	m := setup(t)
	open(m, meron)
	text := hi + " " + there + " ab"
	msg := chat.Message{ID: 1, Text: text, Sender: "x", Entities: []chat.Entity{{Style: chat.Spoiler, From: 0, To: len(hi)}}}
	show(m, msg)
	if s := screen(m); strings.Contains(s, shown(hi)) || !strings.Contains(s, "ab "+strings.TrimSpace(shown(there))+" ░░░░") {
		t.Errorf("not hidden:\n%s", s)
	}
	if len(m.conv.textRows(1)) != 0 {
		t.Error("the hidden text can be selected")
	}
	m.conv.revealed = map[int]bool{1: true}
	show(m, msg)
	if !strings.Contains(screen(m), strings.TrimSpace(shown(hi))) {
		t.Error("still hidden")
	}
}

func TestStylesStayOnTheirWords(t *testing.T) {
	drawing(t, rtl.Full)
	text := hi + " " + there
	lines := rich(text, []chat.Entity{{Style: chat.Link, From: len(hi) + 1, To: len(text), URL: "https://example.com"}}, 40, true)
	got := rtl.Lines(direction, lines[0], rtl.Auto)[0].Text
	word := strings.TrimSpace(shown(there))
	if !strings.Contains(got, "example.com\a"+word+"\x1b]8;;\a\x1b[m ") || !strings.HasSuffix(strings.TrimSpace(ansi.Strip(got)), strings.TrimSpace(shown(hi))) {
		t.Errorf("%q", got)
	}
}

func TestWhichTerminalsNeedHelp(t *testing.T) {
	t.Cleanup(func() { direction = rtl.Off })
	m := setup(t)
	for name, want := range map[string]rtl.Mode{
		"kitty(0.48.2)": rtl.Words, "xterm-kitty": rtl.Words, "ghostty 1.2.3": rtl.Full, "xterm-ghostty": rtl.Full,
		"foot(1.25.0)": rtl.Full, "foot-extra": rtl.Full, "foot": rtl.Full, "alacritty": rtl.Full,
		"": rtl.Off, "VTE(7800)": rtl.Off, "Konsole 24.08": rtl.Off, "WezTerm 20240203": rtl.Off, "iTerm2 3.6": rtl.Off,
		"XTerm(390)": rtl.Off, "xterm-256color": rtl.Off, "tmux-256color": rtl.Off, "footloose": rtl.Off, "mlterm": rtl.Off,
	} {
		if got := directionOf(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
	m.Update(tea.TerminalVersionMsg{Name: "kitty(0.48.2)"})
	m.Update(tea.TerminalVersionMsg{Name: "tmux 3.6"}) // says nothing about the one around it
	if direction != rtl.Words {
		t.Error("the terminal said what it is")
	}

	var saved Settings
	m.opts.Save = func(s Settings) error { saved = s; return nil }
	for _, how := range []struct {
		label, value string
		want         rtl.Mode
	}{
		{"order it and join the letters", RightToLeftFull, rtl.Full}, {"leave it to the terminal", RightToLeftOff, rtl.Off},
		{"only order the words", RightToLeftWords, rtl.Words}, {"automatic", RightToLeftAuto, rtl.Words},
	} {
		m.settingsMenu()
		choose := func(label string) {
			i := slices.IndexFunc(m.menu.items, func(it menuItem) bool { return it.label == label })
			run(m, m.choose(i))
		}
		choose("right-to-left text")
		checkSize(t, m)
		choose(how.label)
		if direction != how.want || saved.RightToLeft != how.value {
			t.Errorf("%s: %v, saved %q", how.label, direction, saved.RightToLeft)
		}
	}
	m.opts.Settings.RightToLeft = RightToLeftOff
	m.gotTerminal("ghostty 1.2")
	if direction != rtl.Off {
		t.Error("the setting counts more than the terminal")
	}
}
