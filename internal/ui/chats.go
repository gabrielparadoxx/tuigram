package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// manages reports whether groupMenu has something to change.
func manages(c *chat.Chat) bool {
	return (c.Kind == chat.Group || c.Kind == chat.Channel) && (c.Can(chat.ChangeInfo) || c.Can(chat.InviteUsers))
}

// removals are the ways to get rid of a chat. Each asks before doing anything.
func (m *Model) removals(c *chat.Chat) []menuItem {
	id, name := c.ID, c.Name
	if c.Self {
		name = "your Saved Messages"
	}
	clear := func(everyone bool) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do("Couldn't clear the chat", "Chat cleared", func(ctx context.Context) error {
				return m.backend.ClearHistory(ctx, id, everyone)
			}, func() tea.Cmd { return m.emptied(id) })
		}
	}
	remove := func(everyone bool) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do("Couldn't delete the chat", "Chat deleted", func(ctx context.Context) error {
				return m.backend.DeleteChat(ctx, id, everyone)
			}, func() tea.Cmd { return m.forget(id) })
		}
	}
	// With one person, both sides can lose the messages.
	ask := func(title, note string, run func(bool) func() tea.Cmd) func() tea.Cmd {
		return func() tea.Cmd {
			items := []menuItem{{label: "cancel"}, {label: "only for me", danger: true, run: run(false)}}
			if c.Kind == chat.User && !c.Self {
				items = append(items, menuItem{label: "for me and " + name, danger: true, run: run(true)})
			}
			return m.showMenu(title, note, items...)
		}
	}
	const gone = "This can't be undone."

	var out []menuItem
	if c.Outside {
		return nil
	}
	if c.Kind != chat.Channel {
		out = append(out, menuItem{label: "clear chat…", danger: true,
			run: ask("clear "+name+"?", "All messages go away, the chat stays in your list. "+gone, clear)})
	}
	if c.Kind == chat.User || c.Kind == chat.Bot {
		return append(out, menuItem{label: "delete chat…", danger: true,
			run: ask("delete "+name+"?", "All messages go away, and the chat leaves your list. "+gone, remove)})
	}

	what := "group"
	if c.Kind == chat.Channel {
		what = "channel"
	}
	note := "You stop getting its messages."
	if c.Owner {
		note = "You own this " + what + ". It goes on without you, and you may not get control of it back."
	}
	leave := func() tea.Cmd {
		return m.do("Couldn't leave", "You left "+name, func(ctx context.Context) error { return m.backend.Leave(ctx, id) },
			func() tea.Cmd { return m.forget(id) })
	}
	if chat.OwnIDSpace(id) {
		return append(out, menuItem{label: "leave " + what + "…", danger: true,
			run: func() tea.Cmd { return m.confirm("leave "+name+"?", note, "leave", leave) }})
	}
	// A small group stays in the list after leaving, unless it's deleted too.
	stay := func() tea.Cmd {
		return m.do("Couldn't leave", "You left "+name, func(ctx context.Context) error { return m.backend.Leave(ctx, id) }, m.reload)
	}
	return append(out,
		menuItem{label: "leave group…", danger: true, run: func() tea.Cmd {
			return m.confirm("leave "+name+"?", note+" The old messages stay in your list.", "leave", stay)
		}},
		menuItem{label: "delete chat…", danger: true, run: func() tea.Cmd {
			return m.confirm("leave and delete "+name+"?", note+" The messages go away for you. "+gone, "leave and delete", remove(false))
		}})
}

// emptied shows a chat without its messages.
func (m *Model) emptied(id int64) tea.Cmd {
	if c := m.chat(id); c != nil {
		c.Preview, c.Unread = "", 0
	}
	if c := m.conv.chat; c != nil && c.ID == id {
		m.stopEdit()
		m.open++ // messages still on their way are old
		m.replyTo = 0
		m.conv = conversation{chat: c, follow: true, exhausted: true, cell: m.cell, play: m.play}
		for _, o := range m.outbox {
			if o.chatID == id {
				m.conv.put(o.message())
			}
		}
		m.resize()
		m.conv.layout()
	}
	return m.reload()
}

// forget removes a chat from the screen.
func (m *Model) forget(id int64) tea.Cmd {
	list := m.listed()
	for i, c := range list {
		if c.ID == id && m.cursor == id {
			if i+1 < len(list) {
				m.cursor = list[i+1].ID
			} else if i > 0 {
				m.cursor = list[i-1].ID
			}
		}
	}
	if m.conv.chat != nil && m.conv.chat.ID == id {
		m.stopEdit()
		m.open++
		m.replyTo = 0
		m.conv = conversation{follow: true, cell: m.cell, play: m.play}
		m.composer.Reset()
		m.uncover()
		m.setFocus(onSidebar)
	}
	if m.profile != nil && m.profile.id == id {
		m.profile = nil
	}
	delete(m.drafts, id)
	delete(m.attachments, id)
	for i, c := range m.chats {
		if c.ID == id {
			m.chats = append(m.chats[:i:i], m.chats[i+1:]...)
			break
		}
	}
	return m.reload()
}

// Contacts.

// profileItems is the list below the facts of a profile.
func (m *Model) profileItems() []menuItem {
	p, d := m.profile, m.profile.data
	var items []menuItem
	add := func(label string, danger bool, run func() tea.Cmd) {
		items = append(items, menuItem{label: label, danger: danger, run: run})
	}
	c := m.chat(p.id)
	if c != nil {
		add("open chat", false, func() tea.Cmd { return m.openChat(p.id) })
		if c.Outside {
			add("join", false, func() tea.Cmd {
				return m.askJoin(chat.Invite{Chat: c, Name: c.Name, Kind: c.Kind, Members: d.Members})
			})
		}
		add("search in this chat…", false, func() tea.Cmd { return m.askSearch(p.id) })
		if !c.Self && !c.Outside {
			label := "mute…"
			if c.Muted {
				label = "unmute"
			}
			add(label, false, func() tea.Cmd { return m.muteMenu(c) })
			label = "archive"
			if c.Archived {
				label = "move out of the archive"
			}
			add(label, false, func() tea.Cmd { return m.toggleArchive(c) })
		}
		if c.Kind == chat.Group {
			add("members", false, m.openProfileMembers)
		}
		if manages(c) {
			if c.Can(chat.ChangeInfo) {
				add("change photo…", false, func() tea.Cmd { return m.changePhoto(p.id, d.Name) })
			}
			add("manage…", false, func() tea.Cmd { return m.groupMenu(p.id) })
		}
	} else if !p.loading && p.err == nil {
		add("open chat", false, func() tea.Cmd { return m.visit(p.id, nil) })
	}
	if d.Self && !p.loading {
		items = append(items, m.ownItems()...)
	}
	for kind := range chat.SharedKind(chat.SharedKinds) {
		if n := p.counts[kind]; n > 0 {
			add(sharedLabel(kind, n), false, func() tea.Cmd { return m.openShared(p.id, d.Name, kind) })
		}
	}
	if d.Common > 0 {
		add(plural(d.Common, "group")+" in common", false, m.commonChats)
	}
	if (d.Kind == chat.User || d.Kind == chat.Bot) && !p.loading && p.err == nil && !d.Self {
		if d.Kind == chat.User {
			if d.Phone != "" {
				add("share this contact…", false, m.shareContact)
			}
			if d.Contact {
				add("edit contact…", false, m.editContact)
				add("delete contact…", true, func() tea.Cmd {
					return m.confirm("delete the contact "+d.Name+"?", "Your chat with them stays.", "delete contact", func() tea.Cmd {
						return m.change(p.id, "Couldn't delete the contact", "Contact deleted", func(ctx context.Context) error {
							return m.backend.DeleteContact(ctx, p.id)
						})
					})
				})
			} else {
				add("add to contacts…", false, m.editContact)
			}
		}
		block := func(on bool, ok string) tea.Cmd {
			return m.change(p.id, "That didn't work", ok, func(ctx context.Context) error { return m.backend.SetBlocked(ctx, p.id, on) })
		}
		if d.Blocked {
			add("unblock", false, func() tea.Cmd { return block(false, "Unblocked "+d.Name) })
		} else {
			add("block…", true, func() tea.Cmd {
				return m.confirm("block "+d.Name+"?", "They can't message or call you until you unblock them.", "block", func() tea.Cmd {
					return block(true, "Blocked "+d.Name)
				})
			})
		}
	}
	if c != nil && !p.loading { // not while the list still moves
		items = append(items, m.removals(c)...)
	}
	return items
}

// change does something to a person and shows the profile anew.
func (m *Model) change(id int64, problem, ok string, f func(context.Context) error) tea.Cmd {
	return m.do(problem, ok, f, func() tea.Cmd {
		var show tea.Cmd
		if m.profile != nil && m.profile.id == id {
			show = m.openProfile(id)
		}
		return tea.Batch(show, m.reload())
	})
}

func (m *Model) editContact() tea.Cmd {
	id, d := m.profile.id, m.profile.data
	title := "add to contacts"
	if d.Contact {
		title = "edit contact"
	}
	return m.ask(title, "first name", d.First, 64, func(first string) tea.Cmd {
		if first == "" {
			return m.say("A contact needs a first name", true)
		}
		return m.ask(title, "last name, may be empty", d.Last, 64, func(last string) tea.Cmd {
			return m.change(id, "Couldn't save the contact", "Contact saved", func(ctx context.Context) error {
				return m.backend.SetContact(ctx, id, first, last)
			})
		})
	})
}

func (m *Model) shareContact() tea.Cmd {
	id, name := m.profile.id, m.profile.data.Name
	return m.chooseChat("send "+name+"'s contact to", "Their name and number.", func(to *chat.Chat) tea.Cmd {
		var msg chat.Message
		return m.do("Couldn't share the contact", "Sent to "+to.Name, func(ctx context.Context) (err error) {
			msg, err = m.backend.ShareContact(ctx, id, to.ID)
			return err
		}, func() tea.Cmd { return m.event(chat.NewMessage{Message: msg}) })
	})
}

func (m *Model) commonChats() tea.Cmd {
	id, name := m.profile.id, m.profile.data.Name
	var list []chat.Chat
	return m.do("Couldn't load the groups", "", func(ctx context.Context) (err error) {
		list, err = m.backend.CommonChats(ctx, id)
		return err
	}, func() tea.Cmd {
		if m.profile == nil || m.profile.id != id {
			return nil // closed meanwhile
		}
		var items []menuItem
		for _, c := range list {
			items = append(items, menuItem{label: c.Name, run: func() tea.Cmd {
				return m.visit(c.ID, nil)
			}})
		}
		return m.showMenu("in common with "+name, "", items...)
	})
}

func plural(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func sharedLabel(kind chat.SharedKind, n int) string {
	return plural(n, map[chat.SharedKind]string{
		chat.SavedMessages: "saved message", chat.Photos: "photo", chat.Videos: "video", chat.Files: "file",
		chat.Music: "audio file", chat.Links: "shared link", chat.Voices: "voice message", chat.GIFs: "GIF",
	}[kind])
}

// openLink opens a web address in the browser, or what it's about here.
func (m *Model) openLink(link string) tea.Cmd {
	if onTelegram(link) {
		return m.resolve(link)
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return m.say("This isn't a web address", true)
	}
	return func() tea.Msg { return inBrowser(link) }
}

func inBrowser(link string) tea.Msg {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return doneMsg{problem: "Couldn't open the link", err: errors.New("this isn't a web address")}
	}
	cmd := exec.Command("xdg-open", u.String())
	err = cmd.Start()
	if errors.Is(err, exec.ErrNotFound) {
		err = errors.New("xdg-open isn't installed")
	}
	if err == nil {
		go cmd.Wait()
	}
	return doneMsg{problem: "Couldn't open the link", ok: "Opened " + u.Host + " in your browser", err: err}
}
