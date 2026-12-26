package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// spectrum is a square of colors to click around in: all hues from left to
// right, from white at the top to black at the bottom. The slider below it goes
// from gray to vivid. The app shows the picked color right away, but it's only
// kept with enter.
type spectrum struct {
	hex string
	// x and y are where the mark is, from 0 to 1, so it survives a resize.
	x, y float64
	// vivid is the saturation, from 0 for grays to 1.
	vivid float64
	// moved is set once a color was picked.
	moved bool
	// area and slider are where they were drawn last.
	area, slider image.Rectangle
	drag         spectrumPart
	// pixels is the square as a picture, which is kept until pixelsKey changes.
	pixels    image.Image
	pixelsKey string
}

// spectrumPart is what the mouse holds.
type spectrumPart int

const (
	noPart spectrumPart = iota
	squarePart
	sliderPart
)

const (
	spectrumWidth = 72 // at most, in cells
	// usualVivid is where the slider starts for grays, which have no hue to show.
	usualVivid = 0.85
	vividStep  = 0.05 // for the keys
)

// spectrumColor is the color at a place in the square.
func spectrumColor(x, y, vivid float64) color.RGBA {
	return hsl(x, vivid, 1-min(max(0, y), 1))
}

// hsl makes a color from its hue, saturation and lightness, all from 0 to 1.
func hsl(h, s, l float64) color.RGBA {
	part := func(n float64) uint8 {
		k := math.Mod(n+h*12, 12)
		return uint8(math.Round(255 * (l - s*min(l, 1-l)*max(-1, min(k-3, 9-k, 1)))))
	}
	return color.RGBA{part(0), part(8), part(4), 255}
}

// toHSL is the way back from hsl. Grays have a hue of 0.
func toHSL(c color.Color) (h, s, l float64) {
	r32, g32, b32, _ := c.RGBA()
	r, g, b := float64(r32)/0xffff, float64(g32)/0xffff, float64(b32)/0xffff
	high, low := max(r, g, b), min(r, g, b)
	l = (high + low) / 2
	d := high - low
	if d > 0 {
		s = d / (1 - math.Abs(2*l-1))
	}
	switch {
	case d == 0:
		return 0, 0, l
	case high == r:
		h = (g - b) / d
	case high == g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return math.Mod(h/6+1, 1), min(1, s), l
}

func hexOf(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// spectrum returns the square if it's open, or nil.
func (m *Model) spectrum() *spectrum {
	if m.menu == nil {
		return nil
	}
	return m.menu.colors
}

// openSpectrum starts at the color in use.
func (m *Model) openSpectrum() tea.Cmd {
	h, vivid, l := toHSL(cAccent)
	if vivid < 0.1 {
		vivid = usualVivid
	}
	m.showMenu(tr("pick a color"), "")
	m.menu.colors = &spectrum{hex: hexOf(cAccent), vivid: vivid, x: h, y: 1 - l}
	return nil
}

// cell is where the mark is in the square.
func (s *spectrum) cell() (col, row int) {
	w, h := s.area.Dx(), s.area.Dy()
	return min(max(0, int(s.x*float64(w))), w-1), min(max(0, int(math.Round(s.y*float64(h-1)))), h-1)
}

// place is the middle of a cell, which decides about its color. The first row is
// pure white and the last one pure black.
func (s *spectrum) place(col, row int) (x, y float64) {
	return s.at(float64(col)+0.5, float64(row)+0.5)
}

// at is place for any point in the square, in cells from its corner.
func (s *spectrum) at(col, row float64) (x, y float64) {
	return col / float64(s.area.Dx()), min(max(0, (row-0.5)/float64(max(1, s.area.Dy()-1))), 1)
}

// images are the square and its mark in real pixels, for terminals which can
// show pictures. They cover the blocks drawn as text.
func (s *spectrum) images(cell shape) []tea.Image {
	if s.area.Empty() {
		return nil
	}
	// Half of the pixels are enough for smooth colors, and much less to send.
	w, h := s.area.Dx()*max(2, cell.w)/2, s.area.Dy()*max(2, cell.h)/2
	if key := fmt.Sprintf("spectrum:%dx%d:%dx%d:%.3f", s.area.Dx(), s.area.Dy(), w, h, s.vivid); key != s.pixelsKey {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for py := range h {
			for px := range w {
				x, y := s.at((float64(px)+0.5)*float64(s.area.Dx())/float64(w), (float64(py)+0.5)*float64(s.area.Dy())/float64(h))
				img.SetRGBA(px, py, spectrumColor(x, y, s.vivid))
			}
		}
		s.pixels, s.pixelsKey = img, key
	}
	col, row := s.cell()
	x, y := s.place(col, row)
	mark := spectrumColor(x, y, s.vivid)
	return []tea.Image{
		{Image: s.pixels, Key: s.pixelsKey, X: s.area.Min.X, Y: s.area.Min.Y, Width: s.area.Dx(), Height: s.area.Dy(), Fit: tea.FitStretch},
		{Image: ringOn(mark, max(4, cell.w), max(4, cell.h)), Key: "spectrum-mark:" + hexOf(mark),
			X: s.area.Min.X + col, Y: s.area.Min.Y + row, Width: 1, Height: 1, Fit: tea.FitStretch},
	}
}

// ringOn is a cell of a color with a frame around it that stands out.
func ringOn(c color.RGBA, w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	frame := color.RGBAModel.Convert(against(c)).(color.RGBA)
	for y := range h {
		for x := range w {
			if min(x, y, w-1-x, h-1-y) < 2 {
				img.SetRGBA(x, y, frame)
			} else {
				img.SetRGBA(x, y, c)
			}
		}
	}
	return img
}

// against is black or white, whichever is easier to see on a color.
func against(c color.Color) color.Color {
	if contrast(c, color.Black) > contrast(c, color.White) {
		return color.Black
	}
	return color.White
}

// pickCell takes the color of a cell, or of the nearest one if it's outside.
func (m *Model) pickCell(col, row int) {
	s := m.spectrum()
	if s == nil || s.area.Empty() {
		return
	}
	s.x, s.y = s.place(min(max(0, col), s.area.Dx()-1), min(max(0, row), s.area.Dy()-1))
	m.preview()
}

// setVivid moves the slider, to a part from 0 to 1.
func (m *Model) setVivid(to float64) {
	m.spectrum().vivid = min(max(0, to), 1)
	m.preview()
}

// preview shows the color at the marks everywhere.
func (m *Model) preview() {
	s := m.spectrum()
	s.hex, s.moved = hexOf(spectrumColor(s.x, s.y, s.vivid)), true
	m.palette.accent = s.hex
	m.applyTheme()
}

// clickSpectrum picks the color under the mouse, and follows it until the
// button is released.
func (m *Model) clickSpectrum(e tea.Mouse) {
	s := m.spectrum()
	switch at := image.Pt(e.X, e.Y); {
	case at.In(s.area):
		s.drag = squarePart
	case at.In(s.slider):
		s.drag = sliderPart
	}
	m.dragSpectrum(e)
}

func (m *Model) dragSpectrum(e tea.Mouse) {
	switch s := m.spectrum(); s.drag {
	case squarePart:
		m.pickCell(e.X-s.area.Min.X, e.Y-s.area.Min.Y)
	case sliderPart:
		m.setVivid(float64(e.X-s.slider.Min.X) / float64(max(1, s.slider.Dx()-1)))
	}
}

func (m *Model) keySpectrum(k tea.KeyPressMsg) tea.Cmd {
	col, row := m.spectrum().cell()
	switch k.String() {
	case "left", "h":
		m.pickCell(col-1, row)
	case "right", "l":
		m.pickCell(col+1, row)
	case "up", "k":
		m.pickCell(col, row-1)
	case "down", "j":
		m.pickCell(col, row+1)
	case "+", "=":
		m.setVivid(m.spectrum().vivid + vividStep)
	case "-":
		m.setVivid(m.spectrum().vivid - vividStep)
	case "enter", "space":
		return m.useSpectrum()
	case "esc":
		m.menu = m.menu.back
	case "q":
		m.menu = nil
	}
	return nil
}

func (m *Model) useSpectrum() tea.Cmd {
	s := m.spectrum()
	m.menu = nil
	if !s.moved { // a named color stays one
		return m.setAccent(m.opts.Settings.Accent)
	}
	return m.setAccent(s.hex)
}

// dropPreview goes back to the color from the settings once the square is
// closed, however that happened.
func (m *Model) dropPreview() {
	if m.spectrum() == nil && m.palette.accent != m.opts.Settings.Accent {
		m.palette.accent = m.opts.Settings.Accent
		m.applyTheme()
	}
}

// marked is a cell with the mark in it, which is visible on any color.
func marked(c color.Color) string {
	return lipgloss.NewStyle().Background(c).Foreground(against(c)).Render("◆")
}

func (m *Model) spectrumPane(width, height int) []string {
	s := m.menu.colors
	status := trf("enter: use it · esc: %s", m.menu.leave())
	m.statusZones(0, status)

	_, picked, _ := parseAccent(s.hex)
	head := lipgloss.NewStyle().Background(picked).Render("    ") + " " + sText.Bold(true).Render(s.hex)
	if m.palette.hard(picked) {
		head += sYellow.Render(shownAfter(tr("   hard to read on your background")))
	} else {
		head += sDim.Render(shownAfter(tr("   click or drag, or use ←→↑↓ and - +")))
	}
	rows := []string{cut(head, width-4)}

	// The border and the row above it come first.
	left, top := m.sidebarWidth()+2, 1+len(rows)
	w, h := min(width-4, spectrumWidth), max(1, height-2-len(rows)-2)
	s.area = image.Rect(left, top, left+w, top+h)
	s.slider = image.Rect(left, top+h, left+w, top+h+1)
	markCol, markRow := s.cell()
	for row := range h {
		var line strings.Builder
		for col := range w {
			if col == markCol && row == markRow {
				x, y := s.place(col, row)
				line.WriteString(marked(spectrumColor(x, y, s.vivid)))
				continue
			}
			// Two shades in each cell make it smoother.
			x, upper := s.at(float64(col)+0.5, float64(row)+0.25)
			_, lower := s.at(float64(col)+0.5, float64(row)+0.75)
			line.WriteString(lipgloss.NewStyle().Foreground(spectrumColor(x, upper, s.vivid)).
				Background(spectrumColor(x, lower, s.vivid)).Render("▀"))
		}
		rows = append(rows, line.String())
	}
	var line strings.Builder
	for col := range w {
		part := float64(col) / float64(max(1, w-1))
		c := spectrumColor(s.x, s.y, part)
		if col == int(math.Round(s.vivid*float64(w-1))) {
			line.WriteString(marked(c))
		} else {
			line.WriteString(lipgloss.NewStyle().Background(c).Render(" "))
		}
	}
	rows = append(rows, line.String())

	x, buttons := left, ""
	for _, b := range []struct {
		label string
		act   func() tea.Cmd
	}{
		{tr(" use this color "), m.useSpectrum},
		{tr(" cancel "), func() tea.Cmd { m.menu = m.menu.back; return nil }},
	} {
		n := ansi.StringWidth(b.label)
		if x+n > left+width-4 {
			break
		}
		m.zone(x, top+h+1, n, b.act)
		buttons += sAccent.Background(cRow).Bold(true).Render(shown(b.label)) + "  "
		x += n + 2
	}
	return box(append(rows, buttons), m.menu.title, status, width, height, cAccent)
}
