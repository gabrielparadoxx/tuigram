package ui

import (
	"context"
	"errors"
	"net/url"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// manages reports whether groupMenu has something to change.
func manages(c *chat.Chat) bool {
	return (c.Kind == chat.Group || c.Kind == chat.Channel) && (c.Can(chat.ChangeInfo) || c.Can(chat.InviteUsers))
}

// removals are the ways to get rid of a chat. Each asks twice before doing anything.
func (m *Model) removals(c *chat.Chat) []menuItem {
	id, name := c.ID, c.Name
	if c.Self {
		name = tr("your Saved Messages")
	}
	clear := func(everyone bool) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do(tr("Couldn't clear the chat"), tr("Chat cleared"), func(ctx context.Context) error {
				return m.backend.ClearHistory(ctx, id, everyone)
			}, func() tea.Cmd { return m.emptied(id) })
		}
	}
	remove := func(everyone bool) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do(tr("Couldn't delete the chat"), tr("Chat deleted"), func(ctx context.Context) error {
				return m.backend.DeleteChat(ctx, id, everyone)
			}, func() tea.Cmd { return m.forget(id) })
		}
	}
	// With one person, both sides can lose the messages.
	ask := func(title, note string, run func(bool) func() tea.Cmd) func() tea.Cmd {
		return func() tea.Cmd {
			items := []menuItem{{label: tr("cancel")}, {label: tr("only for me"), danger: true, run: m.askAgain(title, note, tr("only for me"), run(false))}}
			if c.Kind == chat.User && !c.Self {
				both := trf("for me and %s", name)
				items = append(items, menuItem{label: both, danger: true, run: m.askAgain(title, note, both, run(true))})
			}
			return m.showMenu(title, note, items...)
		}
	}
	gone := tr("This can't be undone.")

	var out []menuItem
	if c.Outside {
		return nil
	}
	if c.Kind != chat.Channel {
		out = append(out, menuItem{label: tr("clear chat…"), danger: true,
			run: ask(trf("clear %s?", name), trf("All messages go away, the chat stays in your list. %s", gone), clear)})
	}
	if c.Kind == chat.User || c.Kind == chat.Bot {
		label, title := tr("delete chat…"), trf("delete %s?", name)
		if c.Secret != nil && c.Secret.State == chat.SecretReady { // it can't go on without us
			label, title = tr("end the secret chat…"), trf("end the secret chat with %s?", name)
		}
		return append(out, menuItem{label: label, danger: true,
			run: ask(title, trf("All messages go away, and the chat leaves your list. %s", gone), remove)})
	}

	leaving := tr("leave group…")
	if c.Kind == chat.Channel {
		leaving = tr("leave channel…")
	}
	note := tr("You stop getting its messages.")
	if c.Owner {
		note = tr("You own it. It goes on without you, and you may not get control of it back.")
	}
	leave := func() tea.Cmd {
		return m.do(tr("Couldn't leave"), trf("You left %s", name), func(ctx context.Context) error { return m.backend.Leave(ctx, id) },
			func() tea.Cmd { return m.forget(id) })
	}
	if chat.OwnIDSpace(id) {
		return append(out, menuItem{label: leaving, danger: true,
			run: func() tea.Cmd { return m.confirmTwice(trf("leave %s?", name), note, tr("leave"), leave) }})
	}
	// A small group stays in the list after leaving, unless it's deleted too.
	stay := func() tea.Cmd {
		return m.do(tr("Couldn't leave"), trf("You left %s", name), func(ctx context.Context) error { return m.backend.Leave(ctx, id) }, m.reload)
	}
	return append(out,
		menuItem{label: tr("leave group…"), danger: true, run: func() tea.Cmd {
			return m.confirmTwice(trf("leave %s?", name), trf("%s The old messages stay in your list.", note), tr("leave"), stay)
		}},
		menuItem{label: tr("delete chat…"), danger: true, run: func() tea.Cmd {
			return m.confirmTwice(trf("leave and delete %s?", name), trf("%s The messages go away for you. %s", note, gone), tr("leave and delete"), remove(false))
		}})
}

// emptied shows a chat without its messages.
func (m *Model) emptied(id int64) tea.Cmd {
	if c := m.chat(id); c != nil {
		c.Preview, c.Unread, c.Mentions = "", 0, 0
	}
	if c := m.conv.chat; c != nil && c.ID == id {
		m.stopEdit()
		m.open++ // messages still on their way are old
		m.replyTo = 0
		m.conv = conversation{chat: c, follow: true, exhausted: true, cell: m.cell, play: m.play, sharp: m.sharp, previews: m.opts.Settings.Previews}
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
		m.conv = conversation{follow: true, cell: m.cell, play: m.play, sharp: m.sharp, previews: m.opts.Settings.Previews}
		m.composer.Reset()
		m.uncover()
		m.setFocus(onSidebar)
	}
	if m.profile != nil && m.profile.id == id {
		m.profile = nil
	}
	delete(m.drafts, id)
	delete(m.sync.saved, id)
	delete(m.sync.queue, id)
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
		add(tr("open chat"), false, func() tea.Cmd { return m.openChat(p.id) })
		if c.Outside {
			add(tr("join"), false, func() tea.Cmd {
				return m.askJoin(chat.Invite{Chat: c, Name: c.Name, Kind: c.Kind, Members: d.Members})
			})
		}
		add(tr("search in this chat…"), false, func() tea.Cmd { return m.askSearch(p.id) })
		if !c.Self && !c.Outside {
			label := tr("mute…")
			if c.Muted {
				label = tr("unmute")
			}
			add(label, false, func() tea.Cmd { return m.muteMenu(c) })
			label = tr("archive")
			if c.Archived {
				label = tr("move out of the archive")
			}
			add(label, false, func() tea.Cmd { return m.toggleArchive(c) })
		}
		if !c.Outside && c.Secret == nil {
			label := tr("pin chat to the top")
			if c.Pinned {
				label = tr("unpin chat")
			}
			add(label, false, func() tea.Cmd { return m.togglePinned(c) })
			label = tr("mark as unread")
			if c.New() {
				label = tr("mark as read")
			}
			add(label, false, func() tea.Cmd { return m.toggleRead(c) })
		}
		if c.Kind == chat.Group {
			add(tr("members"), false, m.openProfileMembers)
		}
		if manages(c) {
			if c.Can(chat.ChangeInfo) {
				add(tr("change photo…"), false, func() tea.Cmd { return m.changePhoto(p.id, d.Name) })
			}
			add(tr("manage…"), false, func() tea.Cmd { return m.groupMenu(p.id) })
		}
	} else if !p.loading && p.err == nil {
		add(tr("open chat"), false, func() tea.Cmd { return m.visit(p.id, nil) })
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
		add(trf("%s in common", plural(d.Common, "group")), false, m.commonChats)
	}
	if (d.Kind == chat.User || d.Kind == chat.Bot) && !p.loading && p.err == nil && !d.Self {
		if d.Kind == chat.User {
			add(tr("start a secret chat…"), false, func() tea.Cmd { return m.askSecret(p.id, d.Name) })
			if d.Phone != "" {
				add(tr("share this contact…"), false, m.shareContact)
			}
			if d.Contact {
				add(tr("edit contact…"), false, m.editContact)
				add(tr("delete contact…"), true, func() tea.Cmd {
					return m.confirmTwice(trf("delete the contact %s?", d.Name), tr("Your chat with them stays."), tr("delete contact"), func() tea.Cmd {
						return m.change(p.id, tr("Couldn't delete the contact"), tr("Contact deleted"), func(ctx context.Context) error {
							return m.backend.DeleteContact(ctx, p.id)
						})
					})
				})
			} else {
				add(tr("add to contacts…"), false, m.editContact)
			}
		}
		block := func(on bool, ok string) tea.Cmd {
			return m.change(p.id, tr("That didn't work"), ok, func(ctx context.Context) error { return m.backend.SetBlocked(ctx, p.id, on) })
		}
		if d.Blocked {
			add(tr("unblock"), false, func() tea.Cmd { return block(false, trf("Unblocked %s", d.Name)) })
		} else {
			add(tr("block…"), true, func() tea.Cmd {
				return m.confirmTwice(trf("block %s?", d.Name), tr("They can't message or call you until you unblock them."), tr("block"), func() tea.Cmd {
					return block(true, trf("Blocked %s", d.Name))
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
	title := tr("add to contacts")
	if d.Contact {
		title = tr("edit contact")
	}
	return m.ask(title, tr("first name"), d.First, 64, func(first string) tea.Cmd {
		if first == "" {
			return m.say(tr("A contact needs a first name"), true)
		}
		return m.ask(title, tr("last name, may be empty"), d.Last, 64, func(last string) tea.Cmd {
			return m.change(id, tr("Couldn't save the contact"), tr("Contact saved"), func(ctx context.Context) error {
				return m.backend.SetContact(ctx, id, first, last)
			})
		})
	})
}

func (m *Model) shareContact() tea.Cmd {
	id, name := m.profile.id, m.profile.data.Name
	return m.chooseChat(trf("send %s's contact to", name), tr("Their name and number."), func(to *chat.Chat) tea.Cmd {
		var msg chat.Message
		return m.do(tr("Couldn't share the contact"), trf("Sent to %s", to.Name), func(ctx context.Context) (err error) {
			msg, err = m.backend.ShareContact(ctx, id, to.ID)
			return err
		}, func() tea.Cmd { return m.event(chat.NewMessage{Message: msg}) })
	})
}

func (m *Model) commonChats() tea.Cmd {
	id, name := m.profile.id, m.profile.data.Name
	var list []chat.Chat
	return m.do(tr("Couldn't load the groups"), "", func(ctx context.Context) (err error) {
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
		return m.showMenu(trf("in common with %s", name), "", items...)
	})
}

// kindTitle is the heading of a list of what was shared.
func kindTitle(kind chat.SharedKind) string {
	return map[chat.SharedKind]string{
		chat.SavedMessages: tr("saved messages"), chat.Photos: tr("photos"), chat.Videos: tr("videos"), chat.Files: tr("files"),
		chat.Music: tr("audio files"), chat.Links: tr("shared links"), chat.Voices: tr("voice messages"), chat.GIFs: tr("GIFs"),
	}[kind]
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
		return m.say(tr("This isn't a web address"), true)
	}
	return func() tea.Msg { return inBrowser(link) }
}

func inBrowser(link string) tea.Msg {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return doneMsg{problem: tr("Couldn't open the link"), err: errors.New(tr("this isn't a web address"))}
	}
	cmd := exec.Command("xdg-open", u.String())
	err = cmd.Start()
	if errors.Is(err, exec.ErrNotFound) {
		err = errors.New(tr("xdg-open isn't installed"))
	}
	if err == nil {
		go cmd.Wait()
	}
	return doneMsg{problem: tr("Couldn't open the link"), ok: trf("Opened %s in your browser", u.Host), err: err}
}
