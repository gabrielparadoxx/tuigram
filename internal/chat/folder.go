package chat

import "slices"

// Folder is one the person made in Telegram's apps: a choice of chats, by kind
// or one by one.
type Folder struct {
	ID   int
	Name string
	// Which kinds of chats are in it. Others are people who aren't contacts.
	Contacts, Others, Groups, Channels, Bots bool
	// Which of those are left out.
	NoMuted, NoRead, NoArchived bool
	// Pinned and Include are always in it, Exclude never. Pinned ones are first.
	Pinned, Include, Exclude []int64
}

// ByKind reports whether kinds of chats are in it, rather than only some chosen
// one by one.
func (f *Folder) ByKind() bool { return f.Contacts || f.Others || f.Groups || f.Channels || f.Bots }

// Has reports whether a chat is in the folder.
func (f *Folder) Has(c *Chat) bool {
	switch {
	case slices.Contains(f.Pinned, c.ID) || slices.Contains(f.Include, c.ID):
		return true
	case slices.Contains(f.Exclude, c.ID), f.NoMuted && c.Muted, f.NoRead && c.Unread == 0, f.NoArchived && c.Archived:
		return false
	}
	switch c.Kind {
	case Bot:
		return f.Bots
	case Group:
		return f.Groups
	case Channel:
		return f.Channels
	}
	if c.Contact || c.Self {
		return f.Contacts
	}
	return f.Others
}
