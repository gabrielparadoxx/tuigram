package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// membersPage is how many members the backend returns at once.
const membersPage = 100

var memberTabs = []string{"all", "admins", "muted", "banned"}

type membersView struct {
	chatID      int64
	filter      chat.MemberFilter
	query       string
	list        []chat.Member
	total       int
	offset      int
	more        bool
	cursor, top int
	loading     bool
	err         error
}

type membersMsg struct {
	view   *membersView
	offset int
	list   []chat.Member
	total  int
	err    error
}

func (m *Model) openMembers(chatID int64) tea.Cmd {
	c := m.chat(chatID)
	if c == nil || (c.Kind != chat.Group && c.Kind != chat.Channel) {
		return m.say("Only groups have members", false)
	}
	return m.listMembers(chatID, chat.AllMembers, "")
}

func (m *Model) listMembers(chatID int64, filter chat.MemberFilter, query string) tea.Cmd {
	m.members = &membersView{chatID: chatID, filter: filter, query: query}
	return m.loadMembers()
}

func (m *Model) loadMembers() tea.Cmd {
	v := m.members
	v.loading = true
	offset := v.offset
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		list, total, err := m.backend.Members(ctx, v.chatID, v.filter, v.query, offset)
		return membersMsg{v, offset, list, total, err}
	}
}

func (m *Model) gotMembers(msg membersMsg) {
	v := msg.view // an old view is changed too, but nobody sees it
	v.loading, v.err = false, msg.err
	if msg.err != nil {
		return
	}
	seen := map[int64]bool{}
	for _, x := range v.list {
		seen[x.ID] = true
	}
	for _, x := range msg.list {
		if !seen[x.ID] {
			v.list = append(v.list, x)
		}
	}
	v.total = max(msg.total, len(v.list))
	v.offset = msg.offset + membersPage
	v.more = len(msg.list) > 0 && v.offset < msg.total
}

func (m *Model) keyMembers(k tea.KeyPressMsg) tea.Cmd {
	v := m.members
	switch k.String() {
	case "esc", "q", "h", "left":
		if v.query != "" {
			return m.listMembers(v.chatID, v.filter, "")
		}
		m.members = nil
		return nil
	case "1", "2", "3", "4":
		return m.listMembers(v.chatID, chat.MemberFilter(k.String()[0]-'1'), "")
	case "/":
		return m.findMembers()
	case "a":
		return m.groupMenu(v.chatID)
	case "ctrl+r":
		return m.listMembers(v.chatID, v.filter, v.query)
	case "j", "down":
		return m.moveMember(1)
	case "k", "up":
		return m.moveMember(-1)
	case "pgdown", "ctrl+d":
		return m.moveMember(10)
	case "pgup", "ctrl+u":
		return m.moveMember(-10)
	case "g", "home":
		return m.moveMember(-len(v.list))
	case "G", "end":
		return m.moveMember(len(v.list))
	case "p":
		if v.cursor < len(v.list) {
			return m.openProfile(v.list[v.cursor].ID)
		}
	case "enter", "m":
		if v.cursor < len(v.list) {
			return m.memberMenu(v.chatID, v.list[v.cursor])
		}
	}
	return nil
}

func (m *Model) moveMember(by int) tea.Cmd {
	v := m.members
	v.cursor = min(max(0, v.cursor+by), max(0, len(v.list)-1))
	if v.more && !v.loading && v.cursor >= len(v.list)-20 {
		return m.loadMembers()
	}
	return nil
}

func (m *Model) findMembers() tea.Cmd {
	v := m.members
	return m.ask("find members", "name or username", v.query, 64, func(q string) tea.Cmd {
		return m.listMembers(v.chatID, v.filter, q)
	})
}

func roleLabel(x chat.Member) string {
	role := map[chat.Role]string{chat.Admin: "admin", chat.Owner: "owner", chat.Muted: "muted", chat.Banned: "banned"}[x.Role]
	if x.Title != "" && role != "" {
		return role + " · " + x.Title
	}
	return role + x.Title
}

func (m *Model) membersPane(width, height int) []string {
	v := m.members
	x := m.sidebarWidth() + 2
	inner := width - 4

	bar, at := "", 0
	put := func(text string, style lipgloss.Style, act func() tea.Cmd) {
		m.zone(x+at, 1, ansi.StringWidth(text), act)
		bar += style.Render(text) + "  "
		at += ansi.StringWidth(text) + 2
	}
	for i, name := range memberTabs {
		style := sDim
		if int(v.filter) == i {
			style = sAccent.Bold(true)
		}
		put(fmt.Sprintf("%d %s", i+1, name), style, func() tea.Cmd { return m.listMembers(v.chatID, chat.MemberFilter(i), "") })
	}
	put("/ find", sDim, m.findMembers)
	put("a group", sDim, func() tea.Cmd { return m.groupMenu(v.chatID) })
	rows := []string{cut(bar, inner), ""}
	if v.query != "" {
		rows[1] = sSubtext.Render(cut("matching “"+v.query+"”, esc shows all", inner))
	}

	space := max(1, height-2-len(rows))
	v.top = max(min(v.top, v.cursor), v.cursor-space+1)
	m.paneBar("members", 1+len(rows), space, len(v.list), space, v.top, func(top int) tea.Cmd {
		v.top, v.cursor = top, within(v.cursor, top, 1, space, len(v.list))
		return m.moveMember(0) // loads more near the end
	})
	for i := v.top; i < len(v.list) && i < v.top+space; i++ {
		p := v.list[i]
		dot, name := sDim.Render("○ "), sText
		if p.Online {
			dot = sGreen.Render("● ")
		}
		role := sDim
		switch p.Role {
		case chat.Owner:
			name, role = sYellow.Bold(true), sYellow
		case chat.Admin:
			name, role = sAccent.Bold(true), sAccent
		case chat.Muted, chat.Banned:
			role = sRed
		}
		right := role.Render(cut(roleLabel(p), inner/2))
		left := dot + name.Render(p.Name)
		if p.Username != "" {
			left += sDim.Render("  @" + p.Username)
		}
		if p.Role == chat.Regular && !p.Online {
			left += sLine.Render("  " + p.Status)
		}
		line := between(left, right, inner-2)
		if i == v.cursor {
			line = sAccent.Render("▌ ") + line
		} else {
			line = "  " + line
		}
		m.zone(x, 1+len(rows), inner, func() tea.Cmd {
			if again := v.cursor == i; !again {
				v.cursor = i
				return nil
			}
			return m.memberMenu(v.chatID, p)
		})
		rows = append(rows, line)
	}
	switch {
	case v.loading && len(v.list) == 0:
		rows = append(rows, sDim.Render("  loading…"))
	case v.err != nil:
		rows = append(rows, sRed.Render(cut("  "+chat.CleanLine(v.err.Error()), inner)))
	case len(v.list) == 0:
		rows = append(rows, sDim.Render("  nobody"))
	}
	name := "members"
	if c := m.chat(v.chatID); c != nil {
		name = c.Name
	}
	status := ""
	if v.total > 0 {
		status = fmt.Sprintf("%d %s", v.total, map[bool]string{true: "members", false: memberTabs[v.filter]}[v.filter == chat.AllMembers])
	}
	return box(rows, name, status, width, height, cAccent)
}

// again reloads the members if they are shown, after something changed.
func (m *Model) again() tea.Cmd {
	if v := m.members; v != nil {
		return m.listMembers(v.chatID, v.filter, v.query)
	}
	return nil
}

func (m *Model) memberMenu(chatID int64, who chat.Member) tea.Cmd {
	c := m.chat(chatID)
	if c == nil {
		return nil
	}
	var items []menuItem
	add := func(label string, danger bool, run func() tea.Cmd) {
		items = append(items, menuItem{label: label, danger: danger, run: run})
	}
	add("profile", false, func() tea.Cmd { return m.openProfile(who.ID) })

	small := !chat.OwnIDSpace(chatID) // a basic group, with fewer options
	untouchable := who.Self || who.Role == chat.Owner || (who.Role == chat.Admin && !who.CanEdit && !c.Owner)
	if !untouchable {
		if c.Can(chat.AddAdmins) && who.Role != chat.Banned && who.Role != chat.Muted && (!small || c.Owner) {
			switch {
			case small && who.Role == chat.Admin:
				add("remove as admin…", true, func() tea.Cmd { return m.demote(c, who) })
			case small:
				add("make admin…", false, func() tea.Cmd {
					return m.confirm("make "+who.Name+" an admin?", "They will be able to manage this group.", "make admin", func() tea.Cmd {
						return m.setAdmin(c, who, chat.UsualRights, "")
					})
				})
			case who.Role == chat.Admin:
				add("change admin rights…", false, func() tea.Cmd { return m.rightsMenu(c, who) })
				add("remove as admin…", true, func() tea.Cmd { return m.demote(c, who) })
			default:
				add("make admin…", false, func() tea.Cmd { return m.rightsMenu(c, who) })
			}
		}
		if c.Can(chat.BanUsers) {
			name := who.Name
			if !small && who.Role != chat.Admin && who.Role != chat.Banned && c.Kind == chat.Group {
				add("mute for an hour", false, func() tea.Cmd { return m.restrict(chatID, who, chat.Mute, forHours(1), "Muted "+name+" for an hour") })
				add("mute for a day", false, func() tea.Cmd { return m.restrict(chatID, who, chat.Mute, forHours(24), "Muted "+name+" for a day") })
				add("mute until you unmute", false, func() tea.Cmd { return m.restrict(chatID, who, chat.Mute, time.Time{}, "Muted "+name) })
			}
			switch who.Role {
			case chat.Muted:
				add("unmute", false, func() tea.Cmd { return m.restrict(chatID, who, chat.Lift, time.Time{}, "Unmuted "+name) })
			case chat.Banned:
				add("lift the ban", false, func() tea.Cmd { return m.restrict(chatID, who, chat.Lift, time.Time{}, "Lifted the ban of "+name) })
			}
			if who.Role != chat.Banned {
				add("remove from the group…", true, func() tea.Cmd {
					return m.confirm("remove "+name+"?", "They can join again if they have a link.", "remove", func() tea.Cmd {
						return m.restrict(chatID, who, chat.Kick, time.Time{}, "Removed "+name)
					})
				})
				if !small {
					add("ban…", true, func() tea.Cmd {
						return m.confirm("ban "+name+"?", "They are removed and can't come back until you lift the ban.", "ban", func() tea.Cmd {
							return m.restrict(chatID, who, chat.Ban, time.Time{}, "Banned "+name)
						})
					})
				}
			}
		}
	}
	if who.Role != chat.Banned && (c.Owner || (!untouchable && c.Can(chat.ManageTitles|chat.AddAdmins)) || (who.Self && c.Can(chat.ManageTitles))) && c.Kind == chat.Group {
		add("change title…", false, func() tea.Cmd {
			return m.ask("title of "+who.Name, "shown next to their name, up to 16 letters; empty removes it", who.Title, 16, func(title string) tea.Cmd {
				return m.do("Couldn't change the title", "Title changed", func(ctx context.Context) error {
					return m.backend.SetTitle(ctx, chatID, who, title)
				}, m.again)
			})
		})
	}
	return m.showMenu(who.Name, strings.TrimSpace(roleLabel(who)+"  "+who.Status), items...)
}

func (m *Model) restrict(chatID int64, who chat.Member, what chat.Restriction, until time.Time, ok string) tea.Cmd {
	return m.do("That didn't work", ok, func(ctx context.Context) error {
		return m.backend.Restrict(ctx, chatID, who.ID, what, until)
	}, m.again)
}

func (m *Model) setAdmin(c *chat.Chat, who chat.Member, rights chat.Right, title string) tea.Cmd {
	id := c.ID
	ok := who.Name + " is an admin now"
	if rights == 0 {
		ok = who.Name + " is no longer an admin"
	} else if who.Role == chat.Admin {
		ok = "Rights changed"
	}
	return m.do("Couldn't change the admin", ok, func(ctx context.Context) error {
		return m.backend.SetAdmin(ctx, id, who, rights, title)
	}, m.again)
}

func (m *Model) demote(c *chat.Chat, who chat.Member) tea.Cmd {
	return m.confirm("remove "+who.Name+" as admin?", "They stay in the group.", "remove as admin", func() tea.Cmd {
		return m.setAdmin(c, who, 0, "")
	})
}

// rightsMenu shows the rights we are able to give as switches.
func (m *Model) rightsMenu(c *chat.Chat, who chat.Member) tea.Cmd {
	have := who.Rights
	if who.Role != chat.Admin {
		have = chat.UsualRights
	}
	on := map[chat.Right]*bool{}
	var items []menuItem
	for _, r := range chat.Rights {
		if !c.Can(r.Right) || (r.ChannelOnly && c.Kind != chat.Channel) || (r.GroupOnly && c.Kind == chat.Channel) {
			continue
		}
		v := have&r.Right != 0
		on[r.Right] = &v
		items = append(items, menuItem{label: r.Name, on: &v})
	}
	save := func() tea.Cmd {
		rights := who.Rights
		for r, v := range on {
			rights &^= r
			if *v {
				rights |= r
			}
		}
		if rights == 0 {
			return m.say("Pick at least one right, or use \"remove as admin\"", true)
		}
		return m.setAdmin(c, who, rights, who.Title)
	}
	items = append(items, menuItem{label: "save", run: save}, menuItem{label: "cancel"})
	return m.showMenu("what may "+who.Name+" do?", "Space switches a right on or off.", items...)
}

func (m *Model) groupMenu(chatID int64) tea.Cmd {
	c := m.chat(chatID)
	if c == nil {
		return nil
	}
	var items []menuItem
	add := func(label string, run func() tea.Cmd) { items = append(items, menuItem{label: label, run: run}) }
	add("profile", func() tea.Cmd { return m.openProfile(chatID) })
	if m.members == nil && c.Kind == chat.Group {
		add("members", func() tea.Cmd { return m.openMembers(chatID) })
	}
	if c.Can(chat.InviteUsers) {
		add("new invite link", func() tea.Cmd {
			var link string
			return m.do("Couldn't make a link", "", func(ctx context.Context) (err error) {
				link, err = m.backend.InviteLink(ctx, chatID)
				return err
			}, func() tea.Cmd { return tea.Batch(tea.SetClipboard(link), m.say("Copied "+link, false)) })
		})
	}
	if c.Can(chat.ChangeInfo) {
		add("change photo…", func() tea.Cmd { return m.changePhoto(chatID, c.Name) })
		if c.PhotoID != 0 {
			add("remove photo…", func() tea.Cmd { return m.removePhoto(chatID, c.Name) })
		}
		add("rename…", func() tea.Cmd {
			return m.ask("rename", "new name", c.Name, 128, func(name string) tea.Cmd {
				if name == "" || name == c.Name {
					return nil
				}
				return m.do("Couldn't rename", "Renamed", func(ctx context.Context) error { return m.backend.Rename(ctx, chatID, name) }, m.reload)
			})
		})
		add("change description…", func() tea.Cmd {
			return m.ask("description", "replaces the current one; empty removes it", "", 255, func(about string) tea.Cmd {
				save := func() tea.Cmd {
					return m.do("Couldn't change it", "Description changed", func(ctx context.Context) error {
						return m.backend.SetAbout(ctx, chatID, about)
					}, nil)
				}
				if about == "" {
					return m.confirm("remove the description?", "", "remove", save)
				}
				return save()
			})
		})
	}
	if c.Kind == chat.Group && chat.OwnIDSpace(chatID) && c.Can(chat.BanUsers) {
		add("slow mode…", func() tea.Cmd {
			var choices []menuItem
			for _, s := range []struct {
				label   string
				seconds int
			}{{"off", 0}, {"10 seconds", 10}, {"30 seconds", 30}, {"1 minute", 60}, {"5 minutes", 300}, {"15 minutes", 900}, {"1 hour", 3600}} {
				choices = append(choices, menuItem{label: s.label, run: func() tea.Cmd {
					return m.do("Couldn't change slow mode", "Slow mode: "+s.label, func(ctx context.Context) error {
						return m.backend.SetSlowMode(ctx, chatID, s.seconds)
					}, nil)
				}})
			}
			return m.showMenu("slow mode", "How long members wait between messages.", choices...)
		})
	}
	return m.showMenu(c.Name, "", items...)
}
