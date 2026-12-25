package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestFacesInGroups(t *testing.T) {
	m := setup(t)
	m.sharp = true
	open(m, nerds)
	for _, size := range [][2]int{{120, 40}, {64, 18}, {100, 30}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		loadPictures(t, m)
		checkSize(t, m)
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		faces := 0
		for _, p := range m.placements() {
			if !strings.HasPrefix(p.key, "face:") {
				continue
			}
			faces++
			pane := ansi.Cut(lines[p.y], p.x, m.width) // without the sidebar
			if !strings.Contains(pane, ":") || p.w != 2 || p.h != 1 || !strings.HasPrefix(pane, "  ") {
				t.Errorf("%v: not on a line with a name: %+v %q", size, p, pane)
			}
			if strings.Contains(pane, "You") {
				t.Error("our own messages have no face")
			}
		}
		if faces == 0 {
			t.Errorf("%v: no faces", size)
		}
	}
	// Hana has no picture: her initial is there instead.
	if !strings.Contains(screen(m), " H  Hana") {
		t.Error(screen(m))
	}
	open(m, meron)
	for _, p := range m.placements() {
		if strings.HasPrefix(p.key, "face:") {
			t.Error("faces in a chat with one person")
		}
	}
}
