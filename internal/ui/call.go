package ui

import (
	"context"
	"image"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/notify"
)

// callHeight is how much of the top a call covers.
const callHeight = 4

type (
	callerMsg struct {
		id   int64
		data chat.Profile
	}
	callOverMsg int64
)

// ringing is the call to show, or nil. Others wait behind it.
func (m *Model) ringing() *chat.Call {
	if len(m.calls) == 0 {
		return nil
	}
	return &m.calls[0]
}

func (m *Model) gotCall(c chat.Call) tea.Cmd {
	if slices.ContainsFunc(m.calls, func(x chat.Call) bool { return x.ID == c.ID }) {
		return nil
	}
	m.calls = append(m.calls, c)
	cmds := []tea.Cmd{tea.Tick(chat.RingTime, func(time.Time) tea.Msg { return callOverMsg(c.ID) })}
	if c.From.Phone == "" {
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			data, err := m.backend.Profile(ctx, c.From.ID)
			if err != nil {
				return nil // the name has to do
			}
			return callerMsg{c.ID, data}
		})
	}
	if n, how := m.opts.Notify, m.opts.Settings.Notify; n != nil && how != notify.Off && !m.termFocused {
		cmds = append(cmds, func() tea.Msg { n.Tell(notify.Calling(c, how)); return nil })
	}
	return tea.Batch(cmds...)
}

func (m *Model) gotCaller(msg callerMsg) {
	for i := range m.calls {
		if f := &m.calls[i].From; m.calls[i].ID == msg.id {
			f.Phone, f.Username = msg.data.Phone, msg.data.Username
			if f.PhotoID == 0 {
				f.PhotoID = msg.data.PhotoID
			}
		}
	}
}

func (m *Model) endCall(id int64) {
	m.calls = slices.DeleteFunc(m.calls, func(c chat.Call) bool { return c.ID == id })
}

func (m *Model) decline() tea.Cmd {
	c := m.ringing()
	if c == nil {
		return nil
	}
	id, name := c.ID, c.From.Name
	m.endCall(id)
	return m.do(tr("Couldn't decline the call"), trf("Declined the call from %s", name), func(ctx context.Context) error { return m.backend.Decline(ctx, id) }, nil)
}

// callPlacement is the photo of who is calling.
func (m *Model) callPlacement() (placement, bool) {
	c := m.ringing()
	if c == nil || c.From.PhotoID == 0 || !m.sharp {
		return placement{}, false
	}
	id, photo := c.From.ID, c.From.PhotoID
	return placement{key: avatarKey(id, photo),
		load: func(ctx context.Context) ([]byte, error) { return m.backend.Avatar(ctx, id, photo, false) },
		x:    2, y: 1, w: avatarCols, h: avatarRows, clip: image.Rect(1, 1, m.width-1, callHeight-1)}, true
}

// callBox says who is calling, over whatever is at the top of the window.
func (m *Model) callBox() []string {
	c := m.ringing()
	for y := range callHeight { // nothing below it can be clicked
		m.zone(0, y, m.width, func() tea.Cmd { return nil })
		m.zones[len(m.zones)-1].right = func() tea.Cmd { return nil }
	}
	top, bottom := "    ", "    "
	if c.From.PhotoID == 0 || !m.has(avatarKey(c.From.ID, c.From.PhotoID)) {
		tint := personColor(c.From.ID)
		top = lipgloss.NewStyle().Background(tint).Foreground(lipgloss.Color("0")).Bold(true).Render(initials(c.From.Name))
		bottom = fg(tint).Render("▀▀▀▀")
	}
	button := shown(tr(" ✕ decline "))
	x := m.width - 2 - ansi.StringWidth(button)
	m.zone(x, 1, ansi.StringWidth(button), m.decline)
	kind := tr(" is calling")
	if c.Video {
		kind = tr(" is calling with video")
	}
	var about []string
	for _, s := range []string{c.From.Phone, at(c.From.Username), tr("answer on your phone")} {
		if s != "" {
			about = append(about, s)
		}
	}
	hint := ""
	if m.width >= narrow {
		hint = sAccent.Render("alt+d") + "   "
	}
	// The name may be cut, but not the button.
	name := fit(c.From.Name, x-8)
	return box([]string{
		between(top+" "+sText.Bold(true).Render(name)+sSubtext.Render(shownAfter(kind)), lipgloss.NewStyle().Background(cRed).Foreground(lipgloss.Color("0")).Bold(true).Render(button), m.width-4),
		between(bottom+" "+sDim.Render(shownParts(strings.Join(about, " · "))), hint, m.width-4),
	}, "", "", m.width, callHeight, cGreen)
}

func at(username string) string {
	if username == "" {
		return ""
	}
	return "@" + username
}
