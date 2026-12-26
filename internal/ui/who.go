package ui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tuigram/internal/chat"
)

// Lists of chats which were found, with their photos.

func kindName(k chat.Kind) string {
	return map[chat.Kind]string{chat.Bot: tr("bot"), chat.Group: tr("group"), chat.Channel: tr("channel"), chat.User: tr("person")}[k]
}

// rowHeight is the height of an item. All of them are alike.
func (mn *menu) rowHeight() int {
	if len(mn.items) > 0 && mn.items[0].who != nil {
		return chatRowHeight
	}
	return 1
}

// peek shows the profile of a found chat. From there esc leads back.
func (m *Model) peek(i int) tea.Cmd {
	parent := m.menu
	if i < 0 || i >= len(parent.items) || parent.items[i].who == nil {
		return nil
	}
	parent.cursor = i
	c := parent.items[i].who
	m.menu, m.profile = nil, nil
	cmd := m.openProfile(c.ID)
	m.profile.back = parent
	m.profile.data = chat.Profile{ID: c.ID, Name: c.Name, Username: c.Username, Kind: c.Kind, PhotoID: c.PhotoID}
	return cmd
}

func (m *Model) whoRows(c *chat.Chat, note string, selected bool, w int) []string {
	on := func(s lipgloss.Style) lipgloss.Style {
		if selected {
			return s.Background(cRow)
		}
		return s
	}
	top, bottom := on(sText).Render("    "), on(sText).Render("    ")
	if c.PhotoID == 0 || !m.has(avatarKey(c.ID, c.PhotoID)) {
		tint := personColor(c.ID)
		top = lipgloss.NewStyle().Background(tint).Foreground(lipgloss.Color("0")).Bold(true).Render(initials(c.Name))
		bottom = on(fg(tint)).Render("▀▀▀▀")
	}
	about := kindName(c.Kind)
	if c.Username != "" {
		about = at(c.Username) + " · " + about
	}
	if note != "" {
		about = note
	}
	row := func(photo string, style lipgloss.Style, text string) string {
		return on(sText).Render("  ") + photo + style.Render(pad(" "+shownParts(cut(text, w-8)), w-6))
	}
	return []string{row(top, on(sText).Bold(selected), strings.TrimSpace(c.Name)), row(bottom, on(sDim), about)}
}

func (m *Model) whoPlacements() []placement {
	mn := m.menu
	if !m.sharp || mn.rowHeight() == 1 {
		return nil
	}
	side := m.sidebarWidth()
	head, space := m.menuHead(m.width-side, m.bodyHeight())
	var out []placement
	for i := mn.top; i < len(mn.items) && i < mn.top+space; i++ {
		c := mn.items[i].who
		if c == nil || c.PhotoID == 0 {
			continue
		}
		out = append(out, placement{key: avatarKey(c.ID, c.PhotoID),
			load: func(ctx context.Context) ([]byte, error) { return m.backend.Avatar(ctx, c.ID, c.PhotoID, false) },
			x:    side + 4, y: 1 + len(head) + (i-mn.top)*chatRowHeight, w: avatarCols, h: avatarRows, clip: m.inner()})
	}
	return out
}
