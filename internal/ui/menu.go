package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// zone is an area of the screen which reacts to clicks. The view records them
// while drawing, so they always match what is shown.
type zone struct {
	x, y, w int
	act     func() tea.Cmd
	right   func() tea.Cmd // for the right button, may be nil
}

func (m *Model) zone(x, y, w int, act func() tea.Cmd) {
	m.zones = append(m.zones, zone{x: x, y: y, w: w, act: act})
}

func (m *Model) zoneAt(x, y int) (zone, bool) {
	for i := len(m.zones) - 1; i >= 0; i-- {
		if z := m.zones[i]; y == z.y && x >= z.x && x < z.x+z.w {
			return z, true
		}
	}
	return zone{}, false
}

// menu is a list of things to do.
type menu struct {
	title, note string
	items       []menuItem
	cursor, top int
	// With search set, typing narrows down all of them to items.
	search bool
	query  string
	all    []menuItem
}

type menuItem struct {
	label  string
	note   string // shown behind it
	danger bool
	always bool // stays while searching
	// on is set for switches, which keep the menu open.
	on  *bool
	run func() tea.Cmd
}

func (m *Model) showMenu(title, note string, items ...menuItem) tea.Cmd {
	m.menu = &menu{title: title, note: note, items: items}
	return nil
}

// showSearch is a menu which gets shorter while typing.
func (m *Model) showSearch(title, note string, items ...menuItem) tea.Cmd {
	m.menu = &menu{title: title, note: note, items: items, all: items, search: true}
	return nil
}

func (mn *menu) find(query string) {
	mn.query, mn.cursor, mn.top = query, 0, 0
	mn.items = nil
	for _, it := range mn.all {
		if it.always || strings.Contains(strings.ToLower(it.label), strings.ToLower(query)) {
			mn.items = append(mn.items, it)
		}
	}
	// The first match, not what is always there.
	if query != "" && len(mn.items) > 1 && mn.items[0].always {
		mn.cursor = 1
	}
}

func (m *Model) choose(i int) tea.Cmd {
	if i < 0 || i >= len(m.menu.items) {
		return nil
	}
	m.menu.cursor = i
	it := m.menu.items[i]
	if it.on != nil {
		*it.on = !*it.on
		return nil
	}
	m.menu = nil
	if it.run == nil {
		return nil
	}
	return it.run()
}

func (m *Model) keyMenu(k tea.KeyPressMsg) tea.Cmd {
	if mn := m.menu; mn.search {
		switch name := k.String(); {
		case name == "backspace":
			if r := []rune(mn.query); len(r) > 0 {
				mn.find(string(r[:len(r)-1]))
			}
			return nil
		case name == "esc" && mn.query != "":
			mn.find("")
			return nil
		case k.Text != "" && (name != "space" || mn.query != ""):
			mn.find(mn.query + k.Text)
			return nil
		}
	}
	switch k.String() {
	case "j", "down", "tab":
		m.menu.cursor = max(0, min(m.menu.cursor+1, len(m.menu.items)-1))
	case "k", "up", "shift+tab":
		m.menu.cursor = max(m.menu.cursor-1, 0)
	case "enter", "space":
		return m.choose(m.menu.cursor)
	case "esc", "q", "h", "left":
		m.menu = nil
	}
	return nil
}

// confirm asks before something that can't be undone easily. The cursor starts
// on "cancel", so a stray enter does nothing.
func (m *Model) confirm(title, note, yes string, run func() tea.Cmd) tea.Cmd {
	return m.showMenu(title, note, menuItem{label: "cancel"}, menuItem{label: yes, danger: true, run: run})
}

func (m *Model) menuPane(width, height int) []string {
	mn := m.menu
	rows := []string{""}
	if mn.note != "" {
		for _, l := range wrap(mn.note, width-6) {
			rows = append(rows, " "+sSubtext.Render(l))
		}
		rows = append(rows, "")
	}
	rows = rows[:min(len(rows), max(1, height-5))]
	if mn.search {
		if mn.query == "" {
			rows = append(rows, "  "+sDim.Render("type to search"))
		} else {
			rows = append(rows, "  "+sAccent.Render(icons.search+" ")+sText.Render(mn.query)+sAccent.Render("▏"))
		}
	}
	space := max(1, height-2-len(rows))
	mn.top = max(min(mn.top, mn.cursor), mn.cursor-space+1)
	m.paneBar("menu", 1+len(rows), space, len(mn.items), space, mn.top, func(top int) tea.Cmd {
		mn.top, mn.cursor = top, within(mn.cursor, top, 1, space, len(mn.items))
		return nil
	})
	m.statusZones(0, "esc: close")
	for i := mn.top; i < len(mn.items) && i < mn.top+space; i++ {
		it := mn.items[i]
		style, mark := sText, "  "
		if it.danger {
			style = sRed
		}
		if it.on != nil {
			mark = "○ "
			if *it.on {
				mark = "● "
			}
		}
		line := "  " + mark + it.label
		if it.note != "" {
			line += "  " + it.note
		}
		line = pad(line, width-4)
		if i == mn.cursor {
			style = style.Background(cRow).Bold(true)
		}
		m.zone(m.sidebarWidth()+1, 1+len(rows), width-2, func() tea.Cmd { return m.choose(i) })
		rows = append(rows, style.Render(line))
	}
	return box(rows, mn.title, "esc: close", width, height, cAccent)
}

// prompt asks for a line of text.
type prompt struct {
	title, note string
	input       textinput.Model
	path        bool // tab completes
	done        func(string) tea.Cmd
}

func (m *Model) ask(title, note, value string, limit int, done func(string) tea.Cmd) tea.Cmd {
	in := textinput.New()
	in.Prompt = "> "
	in.CharLimit = limit
	in.SetVirtualCursor(false)
	in.SetStyles(m.path.Styles())
	in.SetValue(value)
	in.CursorEnd()
	m.prompt = &prompt{title: title, note: note, input: in, done: done}
	return m.prompt.input.Focus()
}

func (m *Model) keyPrompt(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.prompt = nil
		return nil
	case "tab":
		if m.prompt.path {
			m.prompt.input.SetValue(complete(m.prompt.input.Value()))
			m.prompt.input.CursorEnd()
			return nil
		}
	case "enter":
		p := m.prompt
		m.prompt = nil
		return p.done(strings.TrimSpace(p.input.Value()))
	}
	return m.input(k)
}

func (m *Model) promptPane(width, height int) []string {
	p := m.prompt
	p.input.SetWidth(width - 8)
	m.statusZones(0, "enter: ok · esc: cancel")
	return box([]string{"", " " + sSubtext.Render(cut(p.note, width-6)), "", " " + p.input.View()},
		p.title, "enter: ok · esc: cancel", width, height, cAccent)
}

// doneMsg is the result of an action on the server.
type doneMsg struct {
	problem, ok string
	err         error
	after       func() tea.Cmd
}

// do runs an action in the background and reports how it went. after runs on
// success, and may change the model.
func (m *Model) do(problem, ok string, f func(context.Context) error, after func() tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		return doneMsg{problem, ok, f(ctx), after}
	}
}

func (m *Model) gotDone(msg doneMsg) tea.Cmd {
	if msg.err != nil {
		return m.fail(msg.problem, msg.err)
	}
	var cmds []tea.Cmd
	if msg.ok != "" {
		cmds = append(cmds, m.say(msg.ok, false))
	}
	if msg.after != nil {
		cmds = append(cmds, msg.after())
	}
	return tea.Batch(cmds...)
}

// covered reports whether something is shown instead of the conversation.
func (m *Model) covered() bool {
	return m.finder != nil || m.help || m.viewer != nil || m.packs != nil || m.shared != nil || m.profile != nil || m.members != nil || m.menu != nil || m.prompt != nil
}

func (m *Model) uncover() {
	m.packs, m.finder = nil, nil
	m.help, m.viewer, m.shared, m.profile, m.members, m.menu, m.prompt = false, nil, nil, nil, nil, nil, nil
}

// Actions on messages.

func canEdit(msg *chat.Message) bool {
	if !msg.Out || msg.Pending || msg.Service || msg.Forward != "" {
		return false
	}
	return msg.File == nil || (msg.File.Kind != chat.Sticker && msg.File.Kind != chat.Voice)
}

func (m *Model) canDelete(msg *chat.Message) bool {
	c := m.conv.chat
	private := c.Kind == chat.User || c.Kind == chat.Bot
	return !msg.Pending && (msg.Out || private || c.Can(chat.DeleteMessages) || !chat.OwnIDSpace(c.ID))
}

func (m *Model) messageMenu() tea.Cmd {
	sel := m.selected()
	if sel == nil {
		return m.say("Pick a message with j and k first", false)
	}
	msg, c := *sel, m.conv.chat
	if msg.Pending {
		return nil
	}
	var items []menuItem
	add := func(label string, danger bool, run func() tea.Cmd) {
		items = append(items, menuItem{label: label, danger: danger, run: run})
	}
	if c.CanSend && !msg.Service {
		add("reply", false, func() tea.Cmd { m.replyTo = msg.ID; return m.compose() })
	}
	if msg.Poll != nil && !msg.Poll.Closed {
		add("vote…", false, func() tea.Cmd { return m.voteMenu(msg) })
	}
	if len(msg.Buttons) > 0 {
		add("press a button…", false, func() tea.Cmd { return m.buttonMenu(msg) })
	}
	if msg.Place != nil {
		add("show on a map…", false, func() tea.Cmd { return m.openPlace(msg) })
	}
	if links := linksIn(msg); len(links) > 0 {
		add("open a link…", false, func() tea.Cmd { return m.linkMenu(links) })
	}
	if hidesSomething(&msg) {
		add("show or hide the hidden part", false, func() tea.Cmd { m.reveal(msg.ID); return nil })
	}
	if msg.ReplyTo != 0 {
		add("go to the message it answers", false, func() tea.Cmd {
			return m.jump(chat.Message{ChatID: msg.ChatID, ID: msg.ReplyTo, Topic: msg.Topic})
		})
	}
	if !msg.Service {
		add("forward…", false, m.forward)
		add("mark, to pick several", false, m.mark)
	}
	if msg.File != nil {
		if msg.File.Kind != chat.Document {
			add("open", false, func() tea.Cmd { return m.openFile(msg) })
		}
		if isMovie(&msg) {
			add("open in a window", false, func() tea.Cmd { return m.watchOutside(msg, 0) })
		}
		add("save to "+short(m.saveDir()), false, func() tea.Cmd { return m.save(msg) })
		add("save to another folder…", false, func() tea.Cmd { return m.saveElsewhere(msg) })
	}
	if f := msg.File; f != nil && f.Kind == chat.Sticker {
		items = append(items, m.stickerItems(*f)...)
	} else if f != nil && f.Kind == chat.Video && f.Motion != "" {
		items = append(items, m.gifItems(*f)...)
	}
	if msg.Text != "" {
		add("copy text", false, func() tea.Cmd { return tea.Batch(tea.SetClipboard(msg.Text), m.say("Copied", false)) })
	}
	for i, code := range codeIn(msg) {
		label := "copy the code"
		if i > 0 {
			label = fmt.Sprintf("copy the code (block %d)", i+1)
		}
		add(label, false, func() tea.Cmd { return m.copyCode(code) })
	}
	if canEdit(&msg) {
		add("edit", false, func() tea.Cmd { return m.startEdit(msg) })
	}
	if private := c.Kind == chat.User || c.Kind == chat.Bot; !msg.Service && (private || c.Can(chat.PinMessages)) {
		label := "pin"
		if msg.Pinned {
			label = "unpin"
		}
		add(label, false, func() tea.Cmd { return m.pin(msg) })
	}
	if !msg.Out && msg.SenderID > 0 {
		add("profile of "+msg.Sender, false, func() tea.Cmd { return m.openProfile(msg.SenderID) })
		if c.Kind == chat.Group && c.Can(chat.BanUsers) {
			add("moderate "+msg.Sender+"…", false, func() tea.Cmd {
				return m.memberMenu(c.ID, chat.Member{ID: msg.SenderID, Name: msg.Sender})
			})
		}
	}
	if m.canDelete(&msg) {
		add("delete…", true, func() tea.Cmd { return m.askDelete(msg) })
	}
	return m.showMenu("message", cut(msg.Summary(), 200), items...)
}

func (m *Model) pin(msg chat.Message) tea.Cmd {
	ok := "Pinned"
	if msg.Pinned {
		ok = "Unpinned"
	}
	return m.do("Couldn't change the pin", ok, func(ctx context.Context) error {
		return m.backend.Pin(ctx, msg.ChatID, msg.ID, !msg.Pinned)
	}, func() tea.Cmd {
		if i, found := m.conv.find(msg.ID); found && m.conv.chat.ID == msg.ChatID {
			m.conv.msgs[i].Pinned = !msg.Pinned
			m.conv.layout()
		}
		return nil
	})
}

func (m *Model) askDelete(list ...chat.Message) tea.Cmd {
	if len(list) == 0 {
		return nil
	}
	id := list[0].ChatID
	var ids []int
	ours := true
	for _, msg := range list {
		ids = append(ids, msg.ID)
		ours = ours && msg.Out
	}
	remove := func(everyone bool) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do("Couldn't delete", "Deleted", func(ctx context.Context) error {
				return m.backend.Delete(ctx, id, ids, everyone)
			}, func() tea.Cmd {
				if m.conv.chat != nil && m.conv.chat.ID == id {
					m.conv.marked = nil
				}
				return m.event(chat.Deleted{ChatID: id, IDs: ids})
			})
		}
	}
	c := m.chat(id)
	if c == nil {
		return nil
	}
	items := []menuItem{{label: "cancel"}}
	title, note := "delete this message?", cut(list[0].Summary(), 200)
	if len(list) > 1 {
		title = "delete " + plural(len(list), "message") + "?"
	}
	group := c.Kind == chat.Group && !chat.OwnIDSpace(c.ID)
	if !group || ours || c.Owner || c.Rights != 0 {
		items = append(items, menuItem{label: "delete for everyone", danger: true, run: remove(true)})
	}
	if !chat.OwnIDSpace(c.ID) {
		items = append(items, menuItem{label: "delete only for me", danger: true, run: remove(false)})
	}
	return m.showMenu(title, note, items...)
}

func (m *Model) startEdit(msg chat.Message) tea.Cmd {
	if m.editing == 0 {
		m.beforeEdit = m.composer.Value()
	}
	m.editing, m.replyTo = msg.ID, 0
	m.composer.SetValue(chat.ToMarkdown(msg.Text, msg.Entities))
	m.composer.MoveToEnd()
	return m.compose()
}

// stopEdit puts back what was being written before.
func (m *Model) stopEdit() {
	if m.editing != 0 {
		m.editing = 0
		m.composer.SetValue(m.beforeEdit)
		m.composer.MoveToEnd()
	}
}

func (m *Model) finishEdit(text string) tea.Cmd {
	i, ok := m.conv.find(m.editing)
	if !ok {
		m.stopEdit()
		return m.say("That message is gone", true)
	}
	msg := m.conv.msgs[i]
	if text == "" && msg.File == nil {
		return m.say("An empty message can't be saved; delete it instead", true)
	}
	m.stopEdit()
	if text == chat.ToMarkdown(msg.Text, msg.Entities) {
		return nil
	}
	plain, ents := chat.ParseMarkdown(text)
	id := msg.ChatID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		return editedMsg{id, msg.ID, text, m.backend.Edit(ctx, id, msg.ID, plain, ents)}
	}
}

type editedMsg struct {
	chatID int64
	id     int
	text   string
	err    error
}

func (m *Model) gotEdited(msg editedMsg) tea.Cmd {
	i, found := -1, false
	if m.conv.chat != nil && m.conv.chat.ID == msg.chatID {
		i, found = m.conv.find(msg.id)
	}
	if msg.err != nil {
		if found && m.editing == 0 { // give the new text back
			m.startEdit(m.conv.msgs[i])
			m.composer.SetValue(msg.text)
			m.composer.MoveToEnd()
		}
		return m.fail("Couldn't edit", msg.err)
	}
	if found {
		x := m.conv.msgs[i]
		x.Text, x.Entities = chat.ParseMarkdown(chat.Clean(msg.text))
		x.Edited = true
		return m.event(chat.EditedMessage{Message: x})
	}
	return nil
}

func forHours(h int) time.Time { return time.Now().Add(time.Duration(h) * time.Hour) }
