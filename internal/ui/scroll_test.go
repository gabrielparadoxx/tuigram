package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

func TestScrollbarReachesEverything(t *testing.T) {
	for _, b := range []scrollbar{{h: 10, total: 11, visible: 10}, {h: 10, total: 1000, visible: 10}, {h: 1, total: 5, visible: 1}, {h: 14, total: 9, visible: 7}, {h: 3, total: 4, visible: 1}} {
		hidden := b.total - b.visible
		for b.top = range hidden + 1 {
			size, at := b.thumb()
			if size < 1 || at < 0 || at+size > b.h {
				t.Errorf("%+v: %d at %d", b, size, at)
			}
		}
		size, _ := b.thumb()
		if b.h > size && (b.topAt(-5) != 0 || b.topAt(b.h+5) != hidden) {
			t.Errorf("%+v: doesn't reach the ends", b)
		}
	}
}

func barNamed(t *testing.T, m *Model, name string) scrollbar {
	t.Helper()
	m.View()
	for _, b := range m.bars {
		if b.name == name {
			return b
		}
	}
	t.Fatalf("no bar for %s:\n%s", name, screen(m))
	return scrollbar{}
}

func TestDraggingScrollbars(t *testing.T) {
	m := setup(t)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 18})
	open(m, nerds)
	views := []struct {
		name string
		show func()
		top  func() int
	}{
		{"chats", func() {}, func() int { return m.listTop }},
		{"messages", func() {}, func() int { return m.conv.offset }},
		{"help", func() { m.openHelp() }, func() int { return m.helpTop }},
		{"profile", func() { run(m, m.openProfile(meron)) }, func() int { return m.profile.top }},
		{"members", func() { run(m, m.openMembers(nerds)) }, func() int { return m.members.top }},
		{"shared", func() { run(m, m.openShared(meron, "x", chat.Photos)) }, func() int { return m.shared.top }},
		{"menu", func() {
			var items []menuItem
			for i := range 40 {
				items = append(items, menuItem{label: fmt.Sprint("item ", i)})
			}
			m.showMenu("many", "", items...)
		}, func() int { return m.menu.top }},
		{"picker", func() { run(m, m.openPicker(emojiTab)) }, func() int { return m.pick.top }},
	}
	for _, v := range views {
		m.uncover()
		v.show()
		m.resize()
		b := barNamed(t, m, v.name)
		checkSize(t, m)
		_, at := b.thumb()
		send := func(msg tea.Msg) {
			_, cmd := m.Update(msg)
			run(m, cmd)
			checkSize(t, m)
		}
		mouse := func(y int) tea.Mouse { return tea.Mouse{X: b.x, Y: y, Button: tea.MouseLeft} }
		before := v.top()
		send(tea.MouseClickMsg(mouse(b.y + at)))
		if v.top() != before {
			t.Errorf("%s: jumped when the handle was grabbed", v.name)
		}
		send(tea.MouseMotionMsg(mouse(0)))
		if v.top() != 0 && v.name != "messages" { // older ones are loaded there
			t.Errorf("%s: top is %d at the top", v.name, v.top())
		}
		send(tea.MouseMotionMsg(mouse(m.height + 5)))
		b = barNamed(t, m, v.name)
		// Reaching the end may have loaded more.
		if v.top() == 0 || (v.top() != b.total-b.visible && v.name != "members" && v.name != "shared") {
			t.Errorf("%s: at %d of %d at the bottom", v.name, v.top(), b.total-b.visible)
		}
		send(tea.MouseReleaseMsg(mouse(0)))
		end := v.top()
		send(tea.MouseMotionMsg(mouse(0)))
		if v.top() != end {
			t.Errorf("%s: scrolls after letting go", v.name)
		}
	}
}

func TestHintsAreClickable(t *testing.T) {
	m := setup(t)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 30})
	hint := func(text string) {
		t.Helper()
		lines := strings.Split(screen(m), "\n")
		last := lines[len(lines)-1]
		i := strings.Index(last, text)
		if i < 0 {
			t.Fatalf("no %q in %q", text, last)
		}
		_, cmd := m.Update(tea.MouseClickMsg{X: len([]rune(last[:i])), Y: m.height - 1, Button: tea.MouseLeft})
		run(m, cmd)
	}
	m.setFocus(onSidebar)
	folder := m.folder
	hint("folder")
	if m.folder != folder+1 {
		t.Error("folder is", m.folder)
	}
	m.folder = 0
	hint("? keys")
	if !m.help {
		t.Fatal("no help")
	}
	hint("scroll")
	if m.helpTop == 0 || !m.help {
		t.Error("didn't scroll")
	}
	hint("esc")
	if m.help {
		t.Error("still open")
	}
	open(m, meron)
	m.setFocus(onMessages)
	hint("pick")
	hint("menu")
	if m.menu == nil {
		t.Fatal("no menu")
	}
	hint("move")
	if m.menu.cursor != 1 {
		t.Error("cursor at", m.menu.cursor)
	}
	hint("↑")
	if m.menu.cursor != 0 {
		t.Error("cursor at", m.menu.cursor)
	}
	clickOn(t, m, "esc: close", tea.MouseLeft)
	if m.menu != nil {
		t.Error("the note in the border does nothing")
	}
	hint("reply")
	if m.replyTo == 0 {
		t.Fatal("no reply")
	}
	clickOn(t, m, "esc cancels", tea.MouseLeft)
	if m.replyTo != 0 {
		t.Error("still replying")
	}
	m.setFocus(onComposer)
	hint("ctrl+e")
	if m.pick == nil {
		t.Error("no emojis")
	}

	// Every hint on screen has a click, in all sizes.
	for _, width := range []int{150, 80, 40} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		m.View()
		for _, z := range m.zones {
			if z.act == nil || z.x+z.w > m.width {
				t.Errorf("bad zone %+v", z)
			}
		}
	}
}

func TestWheelScrollsLongText(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	wheel := func(b tea.MouseButton) {
		m.Update(tea.MouseWheelMsg{X: m.sidebarWidth() + 5, Y: m.bodyHeight() - 3, Button: b})
		checkSize(t, m)
	}
	var lines []string
	for i := range 30 {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	for name, text := range map[string]string{
		"lines":   strings.Join(lines, "\n"),
		"wrapped": strings.Repeat("some words to wrap ", 120),
	} {
		m.composer.SetValue(text)
		m.composer.MoveToEnd()
		m.Update(nil)
		m.View()
		end, conv := m.composer.ScrollYOffset(), m.conv.offset
		if end < 9 {
			t.Fatal(name, "too short", end)
		}
		wheel(tea.MouseWheelUp)
		if got := m.composer.ScrollYOffset(); got != end-3 {
			t.Errorf("%s: up from %d to %d", name, end, got)
		}
		// The cursor is in the last row now, and doesn't move on the way down.
		line, row := m.composer.Line(), m.composer.LineInfo().RowOffset
		wheel(tea.MouseWheelDown)
		if got := m.composer.ScrollYOffset(); got != end || m.composer.Line() != line || m.composer.LineInfo().RowOffset != row {
			t.Errorf("%s: down to %d of %d, line %d of %d", name, got, end, m.composer.Line(), line)
		}
		for range 30 {
			wheel(tea.MouseWheelUp)
		}
		if got := m.composer.ScrollYOffset(); got != 0 {
			t.Errorf("%s: top is %d", name, got)
		}
		for range 30 {
			wheel(tea.MouseWheelDown)
		}
		if got := m.composer.ScrollYOffset(); got != end {
			t.Errorf("%s: end is %d, not %d", name, got, end)
		}
		if m.composer.Value() != text || m.conv.offset != conv {
			t.Errorf("%s: changed the text or scrolled the messages", name)
		}
	}
	// A short text leaves the wheel to the messages.
	m.composer.SetValue("hi")
	m.Update(nil)
	if m.overText(m.bodyHeight() - 2) {
		t.Error("a short text takes the wheel")
	}
}

// The cursor comes back to its place in the row after scrolling away from it.
func TestWheelKeepsTheColumn(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	m.composer.SetValue(strings.Repeat("some words to wrap ", 120))
	m.composer.MoveToEnd()
	for range 12 { // to the middle, with room on both sides
		m.composer.CursorUp()
	}
	m.composer.SetCursorColumn(m.composer.LineInfo().StartColumn + 7)
	m.Update(nil)
	for _, b := range []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown, tea.MouseWheelDown, tea.MouseWheelUp} {
		m.Update(tea.MouseWheelMsg{X: m.sidebarWidth() + 5, Y: m.bodyHeight() - 3, Button: b})
		if got := m.composer.LineInfo().ColumnOffset; got != 7 {
			t.Errorf("the cursor went to column %d", got)
		}
	}
}
