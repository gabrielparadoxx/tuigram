package ui

import (
	"context"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// folder is a part of the chat list: one of ours, or one from Telegram.
type folder struct {
	name string
	has  func(*chat.Chat) bool
	from *chat.Folder // nil for ours
}

// label is the name to show. Those from Telegram are what the person wrote.
func (f folder) label() string {
	if f.from != nil {
		return f.name
	}
	return tr(f.name)
}

const unreadFolder = 1

// folders are ours, which come first.
var folders = []folder{
	{name: "all", has: func(c *chat.Chat) bool { return !c.Archived }},
	{name: "unread", has: func(c *chat.Chat) bool { return !c.Archived && c.Unread > 0 }},
	{name: "people", has: func(c *chat.Chat) bool { return !c.Archived && (c.Kind == chat.User || c.Kind == chat.Bot) }},
	{name: "groups", has: func(c *chat.Chat) bool { return !c.Archived && c.Kind == chat.Group }},
	{name: "channels", has: func(c *chat.Chat) bool { return !c.Archived && c.Kind == chat.Channel }},
	{name: "archived", has: func(c *chat.Chat) bool { return c.Archived }},
}

// setFolders puts those from Telegram after ours, and stays in the same one.
func (m *Model) setFolders(list []chat.Folder) {
	was := m.folders[m.folder]
	m.folders = slices.Clone(folders)
	for _, f := range list {
		m.folders = append(m.folders, folder{f.Name, f.Has, &f})
	}
	if was.from != nil {
		m.folder = max(0, slices.IndexFunc(m.folders, func(f folder) bool { return f.from != nil && f.from.ID == was.from.ID }))
	}
}

// shows reports whether a chat is listed in the current folder. The open one
// stays when it was only there for being unread.
func (m *Model) shows(c *chat.Chat) bool {
	f := m.folders[m.folder]
	if f.has(c) {
		return true
	}
	if c != m.conv.chat {
		return false
	}
	unread := *c
	unread.Unread = 1
	return m.folder == unreadFolder || f.from != nil && f.from.NoRead && f.has(&unread)
}

// inFolderOrder sorts chats the way a folder from Telegram does, which has
// pinned chats of its own.
func (m *Model) inFolderOrder(list []*chat.Chat) {
	f := m.folders[m.folder].from
	if f == nil {
		return
	}
	place := func(c *chat.Chat) int {
		if i := slices.Index(f.Pinned, c.ID); i >= 0 {
			return i
		}
		return len(f.Pinned)
	}
	slices.SortStableFunc(list, func(a, b *chat.Chat) int {
		if by := place(a) - place(b); by != 0 {
			return by
		}
		return b.Last.Compare(a.Last)
	})
}

// pinnedHere reports whether a chat is pinned in what the sidebar shows.
func (m *Model) pinnedHere(c *chat.Chat) bool {
	if f := m.folders[m.folder].from; f != nil && m.search.Value() == "" {
		return slices.Contains(f.Pinned, c.ID)
	}
	return c.Pinned
}

func (m *Model) chooseFolder(i int) tea.Cmd {
	if i < 0 || i >= len(m.folders) {
		return nil
	}
	m.folder, m.listTop = i, 0
	m.search.Reset()
	if l := m.listed(); len(l) > 0 && !slices.ContainsFunc(l, func(c *chat.Chat) bool { return c.ID == m.cursor }) {
		m.cursor = l[0].ID
	}
	return nil
}

func (m *Model) unreadIn(f folder) int {
	n := 0
	for _, c := range m.chats {
		if c.Unread > 0 && f.has(c) {
			n++
		}
	}
	return n
}

func (m *Model) folderMenu() tea.Cmd {
	var items []menuItem
	for i, f := range m.folders {
		label := f.label()
		if n := m.unreadIn(f); n > 0 {
			label += fmt.Sprintf(" (%d)", n)
		}
		items = append(items, menuItem{label: label, run: func() tea.Cmd {
			m.uncover()
			return tea.Batch(m.chooseFolder(i), m.setFocus(onSidebar))
		}})
	}
	cmd := m.showMenu(tr("folders"), tr("Make and change your own in Telegram's apps."), items...)
	m.menu.cursor = m.folder
	return cmd
}

// folderRows is how many rows the unfolded folders take. With many of them the
// last row leads to the menu, so that there's room for chats.
func (m *Model) folderRows() int {
	return min(len(m.folders), max(len(folders), m.bodyHeight()/2-2))
}

// withFolders adds the folders from Telegram, and the chats chosen for them
// which are too old to be in the list.
func (m *Model) withFolders(ctx context.Context, msg chatsMsg) chatsMsg {
	msg.folders, msg.foldersErr = m.backend.Folders(ctx)
	if msg.all || msg.foldersErr != nil {
		return msg
	}
	have := map[int64]bool{}
	for _, c := range msg.chats {
		have[c.ID] = true
	}
	var missing []int64
	for _, f := range msg.folders {
		for _, id := range slices.Concat(f.Pinned, f.Include) {
			if !have[id] {
				have[id] = true
				missing = append(missing, id)
			}
		}
	}
	if len(missing) == 0 {
		return msg
	}
	// Without them the list still works, and scrolling loads them too.
	more, _ := m.backend.ChatsOf(ctx, missing)
	for _, c := range more {
		if c.LastID != 0 {
			msg.chats = append(msg.chats, c)
		}
	}
	return msg
}
