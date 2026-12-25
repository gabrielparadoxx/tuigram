package ui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// copied runs a command and returns what it puts in the clipboard.
func copied(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	v := reflect.ValueOf(cmd())
	if v.Kind() == reflect.Slice {
		for i := range v.Len() {
			if c, ok := v.Index(i).Interface().(tea.Cmd); ok {
				if s := copied(c); s != "" {
					return s
				}
			}
		}
	}
	if v.Kind() == reflect.String && strings.Contains(strings.ToLower(v.Type().Name()), "clipboard") {
		return v.String()
	}
	return ""
}

func show(m *Model, msgs ...chat.Message) {
	m.conv.msgs, m.conv.follow = msgs, true
	m.conv.layout()
	m.conv.bottom()
}

func TestLettersOnScreenLeadToTheText(t *testing.T) {
	m := setup(t)
	open(m, meron)
	text := "start of a   long text\twith tabs, ሰላም and 👍🏽 emojis and e\u0301 marks\n\n   indented, then a" + strings.Repeat("verylongword", 12) + "\nfunc x() {\n\tif a {\n\t\treturn\n\t}\n}\nafter the code and an end  "
	at := strings.Index(text, "func")
	ents := []chat.Entity{{Style: chat.Bold, From: 6, To: 10}, {Style: chat.Pre, From: at, To: strings.Index(text, "\nafter"), Lang: "go"}}
	for _, out := range []bool{false, true} {
		for w := 30; w < 130; w += 7 {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 60})
			show(m, chat.Message{ID: 1, Text: text, Entities: ents, Out: out, Sender: "x"})
			seen := make([]bool, len(text))
			for _, r := range m.conv.textRows(1) {
				for _, c := range r.cells {
					got := ansi.Strip(ansi.Cut(m.conv.lines[r.line], r.col+c.x, r.col+c.x+c.w))
					if want := text[c.from:c.to]; got != want && want != "\t" {
						t.Fatalf("%d wide, line %d: %q on screen is %q", w, r.line, got, want)
					}
					for i := c.from; i < c.to; i++ {
						seen[i] = true
					}
				}
			}
			for i, ok := range seen {
				if !ok && !strings.ContainsRune(" \t\n", rune(text[i])) {
					t.Fatalf("%d wide: %q isn't reachable", w, text[i:])
				}
			}
		}
	}
}

// drag selects from the start of one text on the screen to the end of another.
func dragOver(t *testing.T, m *Model, from, to string) tea.Cmd {
	t.Helper()
	find := func(s string) (int, int) {
		for y, l := range strings.Split(screen(m), "\n") {
			if i := strings.Index(l, s); i >= 0 {
				return ansi.StringWidth(l[:i]), y
			}
		}
		t.Fatalf("no %q:\n%s", s, screen(m))
		return 0, 0
	}
	x, y := find(from)
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	x, y = find(to)
	m.Update(tea.MouseMotionMsg{X: x + ansi.StringWidth(to) - 1, Y: y, Button: tea.MouseLeft})
	checkSize(t, m)
	_, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	return cmd
}

func TestSelectingInMessages(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	text := "👍 first point, then the second point\nand a third"
	from := strings.Index(text, "the second")
	msg := chat.Message{ID: 7, ChatID: meron, SenderID: meron, Sender: "Meron", Text: text, Entities: []chat.Entity{{Style: chat.Bold, From: from + 4, To: from + 10}}}
	show(m, msg)

	dragOver(t, m, "the second", "a third")
	if m.menu == nil || m.menu.items[0].label != "copy" || m.menu.cursor != 0 || len(m.menu.items) != 2 {
		t.Fatalf("%+v", m.menu)
	}
	checkSize(t, m)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := copied(cmd); got != text[from:] {
		t.Errorf("copied %q", got)
	}

	// Backwards, and then the reply.
	x := dragOver
	x(t, m, "second", "the")
	if m.menu == nil {
		t.Fatal("no menu")
	}
	press(m, tea.KeyDown)
	press(m, tea.KeyEnter)
	q := m.quoted()
	if m.replyTo != 7 || q == nil || m.focus != onComposer {
		t.Fatal(m.replyTo, q, m.focus)
	}
	m.replyTo = 0

	dragOver(t, m, "second", "second point")
	press(m, tea.KeyDown)
	press(m, tea.KeyEnter)
	q = m.quoted()
	if q == nil || q.Text != "second point" || q.At != len([]rune(text[:from+4]))+1 || fmt.Sprint(q.Entities) != fmt.Sprint([]chat.Entity{{Style: chat.Bold, From: 0, To: 6}}) {
		t.Fatalf("%+v", q)
	}
	if !strings.Contains(screen(m), "Meron: “second point”") {
		t.Errorf("the quote isn't shown:\n%s", screen(m))
	}
	m.composer.SetValue("yes")
	press(m, tea.KeyEnter)
	if len(m.outbox) != 1 || m.outbox[0].quote != q || m.quoted() != nil {
		t.Errorf("%+v", m.outbox)
	}
	if !strings.Contains(screen(m), "“second point”") {
		t.Error("not in the message")
	}

	// Without moving it's a click.
	m.conv.selected = 0
	dragOver(t, m, "a", "a")
	m.menu = nil
	_, y := 0, 0
	for i, l := range strings.Split(screen(m), "\n") {
		if strings.Contains(l, "and a third") {
			y = i
		}
	}
	at := tea.Mouse{X: m.sidebarWidth() + 5, Y: y, Button: tea.MouseLeft}
	m.Update(tea.MouseClickMsg(at))
	if m.conv.selected == 7 {
		t.Error("the click came too early")
	}
	m.Update(tea.MouseReleaseMsg(at))
	if m.conv.selected != 7 || m.menu != nil {
		t.Error("a click doesn't choose", m.conv.selected)
	}
}

func TestHiddenTextCantBeSelected(t *testing.T) {
	m := setup(t)
	open(m, meron)
	show(m, chat.Message{ID: 7, Text: "a secret", Entities: []chat.Entity{{Style: chat.Spoiler, From: 2, To: 8}}})
	if len(m.conv.texts) != 0 {
		t.Error("it can be copied")
	}
	m.reveal(7)
	if len(m.conv.texts) != 1 {
		t.Error("still not after showing it")
	}
}

func TestSelectingWhatIsWritten(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	m.composer.SetValue("some words here\nand more words")
	m.composer.MoveToEnd()
	m.Update(nil)
	if got := copied(dragOver(t, m, "words here", "and more")); got != "words here\nand more" {
		t.Errorf("copied %q", got)
	}
	if m.menu != nil || !m.composer.HasSelection() {
		t.Error("menu or no selection")
	}
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.composer.Value() != "some x words" {
		t.Errorf("%q", m.composer.Value())
	}
	// A click puts the cursor there and copies nothing.
	if got := copied(dragOver(t, m, "x", "x")); got != "" || m.composer.HasSelection() || m.composer.Column() != 5 {
		t.Error(got, m.composer.Column())
	}
	if got := copied(press2(m, tea.KeyRight, tea.ModShift)); got != "x" {
		t.Errorf("with the keyboard: %q", got)
	}

	// Past the top it scrolls.
	var lines []string
	for i := range 30 {
		lines = append(lines, fmt.Sprint("line ", i))
	}
	m.composer.SetValue(strings.Join(lines, "\n"))
	m.composer.MoveToEnd()
	m.Update(nil)
	m.View()
	top := m.bodyHeight() - 1 - m.composer.Height()
	m.Update(tea.MouseClickMsg{X: m.sidebarWidth() + 2, Y: top + 2, Button: tea.MouseLeft})
	was := m.composer.ScrollYOffset()
	for i := range 5 {
		m.Update(tea.MouseMotionMsg{X: m.sidebarWidth() + 2 + i%2, Y: top - 3, Button: tea.MouseLeft})
		checkSize(t, m)
	}
	if got := m.composer.ScrollYOffset(); got != was-5 {
		t.Errorf("scrolled from %d to %d", was, got)
	}
}

func press2(m *Model, code rune, mod tea.KeyMod) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return cmd
}
