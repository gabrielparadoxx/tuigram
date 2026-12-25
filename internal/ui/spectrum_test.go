package ui

import (
	"image/color"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestHSL(t *testing.T) {
	for hex, want := range map[string][3]float64{"#ff0000": {0, 1, .5}, "#00ff00": {1. / 3, 1, .5}, "#0000ff": {2. / 3, 1, .5},
		"#ffffff": {0, 1, 1}, "#000000": {0, 1, 0}, "#808080": {0, 0, .502}} {
		c := hsl(want[0], want[1], want[2])
		if hexOf(c) != hex {
			t.Errorf("%v is %s, not %s", want, hexOf(c), hex)
		}
		if h, s, l := toHSL(c); math.Abs(h-want[0]) > .01 || math.Abs(s-want[1]) > .01 && l > 0 && l < 1 || math.Abs(l-want[2]) > .01 {
			t.Errorf("%s: back to %.2f %.2f %.2f", hex, h, s, l)
		}
	}
}

func TestSpectrum(t *testing.T) {
	defer palette{}.apply()
	m := setup(t)
	saved := Settings{Accent: "nothing"}
	m.opts.Save = func(s Settings) error { saved = s; return nil }
	const start = "#cba6f7"
	_, purple, _ := parseAccent(start)
	show := func() *spectrum {
		t.Helper()
		run(m, m.chooseAccent())
		pickLabel(t, m, "pick from all colors…")
		checkSize(t, m)
		return m.spectrum()
	}
	mouse := func(x, y int) tea.Mouse { return tea.Mouse{X: x, Y: y, Button: tea.MouseLeft} }

	for _, size := range [][2]int{{200, 60}, {64, 18}, {40, 20}, {30, 12}, {100, 30}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if s := show(); s.area.Empty() || s.hex != start {
			t.Errorf("%v: %+v", size, s)
		}
	}

	// Every click shows its color at once, and can be followed by another.
	s := m.spectrum()
	at := s.area.Min
	for _, p := range [][2]int{{3, 2}, {30, 9}, {50, 5}} {
		m.Update(tea.MouseClickMsg(mouse(at.X+p[0], at.Y+p[1])))
		m.Update(tea.MouseReleaseMsg(mouse(at.X+p[0], at.Y+p[1])))
		if col, row := s.cell(); col != p[0] || row != p[1] {
			t.Errorf("the mark is at %d %d, not %v", col, row, p)
		}
		if want := colorAt(s, p[0], p[1]); cAccent != color.Color(want) || s.hex != hexOf(want) {
			t.Error("not the color which was clicked", p, cAccent, s.hex)
		}
		if checkSize(t, m); !strings.Contains(screen(m), s.hex) {
			t.Error("the code isn't shown")
		}
	}
	// Dragging out of the square stays at its edge, and ends with the button.
	m.Update(tea.MouseClickMsg(mouse(at.X+5, at.Y+5)))
	m.Update(tea.MouseMotionMsg(mouse(at.X-9, at.Y+500)))
	if col, row := s.cell(); col != 0 || row != s.area.Dy()-1 {
		t.Error("dragged to", col, row)
	}
	m.Update(tea.MouseReleaseMsg(mouse(at.X, at.Y)))
	was := s.hex
	m.Update(tea.MouseMotionMsg(mouse(at.X+9, at.Y+2)))
	if s.hex != was || m.spectrum() == nil {
		t.Error("still dragging")
	}

	// The slider goes from gray to vivid and keeps the place in the square.
	x, y := s.x, s.y
	for _, end := range []struct {
		x     int
		vivid float64
	}{{s.slider.Min.X, 0}, {s.slider.Max.X - 1, 1}} {
		m.Update(tea.MouseClickMsg(mouse(end.x, s.slider.Min.Y)))
		m.Update(tea.MouseReleaseMsg(mouse(end.x, s.slider.Min.Y)))
		if s.vivid != end.vivid || s.x != x || s.y != y || cAccent != color.Color(spectrumColor(x, y, end.vivid)) {
			t.Errorf("slider: %+v", s)
		}
	}
	if m.Update(tea.KeyPressMsg{Code: '-', Text: "-"}); s.vivid != 1-vividStep {
		t.Error("- does nothing", s.vivid)
	}

	// Leaving brings the old color back.
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.menu == nil || m.menu.title != "color of the app" || cAccent != color.Color(purple) || saved.Accent != "nothing" {
		t.Error("esc:", cAccent, saved.Accent)
	}
	show()
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if cAccent == color.Color(purple) {
		t.Error("the arrows do nothing")
	}
	m.openChat(meron)
	m.menu = nil
	if m.Update(nil); cAccent != color.Color(purple) {
		t.Error("the color stayed after going elsewhere")
	}

	// Without picking anything a named color stays one.
	show()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if saved.Accent != "" {
		t.Error("changed without a pick", saved.Accent)
	}

	// Enter and the button keep it.
	s = show()
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.menu != nil || saved.Accent != s.hex || hexOf(cAccent) != s.hex || s.hex == start {
		t.Error("enter:", saved.Accent, s.hex)
	}
	s = show()
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	clickOn(t, m, "use this color", tea.MouseLeft)
	if m.menu != nil || saved.Accent != s.hex {
		t.Error("the button:", saved.Accent, s.hex)
	}
}

func colorAt(s *spectrum, col, row int) color.RGBA {
	x, y := s.place(col, row)
	return spectrumColor(x, y, s.vivid)
}

func TestSpectrumHasBlackAndWhite(t *testing.T) {
	defer palette{}.apply()
	m := setup(t)
	m.sharp = true
	run(m, m.openSpectrum())
	m.View()
	s := m.spectrum()
	for y, want := range map[int]string{s.area.Min.Y: "#ffffff", s.area.Max.Y - 1: "#000000"} {
		if m.Update(tea.MouseClickMsg{X: s.area.Min.X + 20, Y: y, Button: tea.MouseLeft}); s.hex != want {
			t.Errorf("row %d is %s, not %s", y, s.hex, want)
		}
	}

	// The picture shows in each cell what a click there picks, and is only made
	// again when the slider moves.
	imgs := s.images(shape{10, 20})
	img := imgs[0].Image
	size := img.Bounds()
	for _, p := range [][2]int{{0, 0}, {30, 5}, {60, 12}, {s.area.Dx() - 1, s.area.Dy() - 1}} {
		got := img.At((2*p[0]+1)*size.Dx()/(2*s.area.Dx()), (2*p[1]+1)*size.Dy()/(2*s.area.Dy())).(color.RGBA)
		want := colorAt(s, p[0], p[1])
		for i, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B)} {
			if d < -12 || d > 12 {
				t.Errorf("cell %v, part %d: %v in the picture, %v if clicked", p, i, got, want)
			}
		}
	}
	m.pickCell(3, 3)
	if again := s.images(shape{10, 20}); again[0].Image != img || again[1].Key == imgs[1].Key {
		t.Error("only the mark should change")
	}
	m.setVivid(0.2)
	if s.images(shape{10, 20})[0].Image == img {
		t.Error("the slider changes the picture")
	}
}
