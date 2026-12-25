package ui

import (
	"image/color"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The colors come from the terminal, so the app follows its theme, except for the
// accent, which people choose in the settings (accent.go). Numbers are
// the terminal's own palette; shades in between are mixed from its background
// and text color once it has told us those.
var (
	cText, cSubtext, cDim, cLine, cRow, cRowSoft, cAccent color.Color

	cGreen  = lipgloss.Color("2")
	cYellow = lipgloss.Color("3")
	cRed    = lipgloss.Color("1")

	// peopleColors tell people in a group apart.
	peopleColors = []color.Color{
		lipgloss.Color("6"), lipgloss.Color("3"), lipgloss.Color("5"),
		lipgloss.Color("1"), lipgloss.Color("4"), lipgloss.Color("2"),
	}

	sText, sSubtext, sDim, sLine, sAccent, sGreen, sYellow, sRed, sHeading lipgloss.Style
)

// palette is what the terminal told us, nil where it didn't, and the accent from
// the settings.
type palette struct {
	bg, fg, cursor color.Color
	accent         string
}

func init() { palette{}.apply() }

func (p palette) apply() {
	cText, cSubtext = lipgloss.NoColor{}, lipgloss.Color("7")
	cDim, cLine = lipgloss.Color("8"), lipgloss.Color("8")
	cRow, cRowSoft = lipgloss.Color("0"), lipgloss.Color("0")
	if p.bg != nil && p.fg != nil {
		cSubtext = mix(p.bg, p.fg, 0.78)
		cDim = mix(p.bg, p.fg, 0.52)
		cLine = mix(p.bg, p.fg, 0.24)
		cRow = mix(p.bg, p.fg, 0.16)
		cRowSoft = mix(p.bg, p.fg, 0.07)
	}
	cAccent = p.accentColor()
	sText, sSubtext, sDim, sLine = fg(cText), fg(cSubtext), fg(cDim), fg(cLine)
	sAccent, sGreen, sYellow, sRed = fg(cAccent), fg(cGreen), fg(cYellow), fg(cRed)
	sHeading = fg(cDim).Bold(true)
}

func fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func mix(a, b color.Color, part float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	m := func(x, y uint32) uint8 { return uint8((float64(x)*(1-part) + float64(y)*part) / 257) }
	return color.RGBA{m(ar, br), m(ag, bg), m(ab, bb), 255}
}

func colorful(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return max(r, g, b)-min(r, g, b) > 0x1800
}

func personColor(id int64) color.Color {
	return peopleColors[uint64(id)%uint64(len(peopleColors))]
}

// askColors asks the terminal for its colors. The answers arrive as messages.
func askColors() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, tea.RequestForegroundColor, tea.RequestCursorColor)
}

func (m *Model) applyTheme() {
	m.palette.apply()

	st := textarea.DefaultDarkStyles()
	for _, s := range []*textarea.StyleState{&st.Focused, &st.Blurred} {
		s.Base, s.CursorLine = sText, sText
		s.Text, s.Placeholder, s.EndOfBuffer = sText, sDim, sDim
		s.Selection = sText.Reverse(true)
	}
	st.Cursor.Color = cAccent
	m.composer.SetStyles(st)

	in := textinput.DefaultDarkStyles()
	for _, s := range []*textinput.StyleState{&in.Focused, &in.Blurred} {
		s.Prompt, s.Text, s.Placeholder = sAccent, sText, sDim
	}
	in.Cursor.Color = cAccent
	m.search.SetStyles(in)
	m.path.SetStyles(in)
	if m.conv.chat != nil {
		m.conv.layout()
	}
}
