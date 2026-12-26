package ui

import (
	"context"
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
	// back is the menu this one was opened from, or nil.
	back *menu
	// second is set for the second question of confirmTwice.
	second bool
	// colors is set for the square to pick a color in, which has no items.
	colors *spectrum
}

// leave says what esc does.
func (mn *menu) leave() string {
	if mn.back != nil {
		return tr("back")
	}
	return tr("close")
}

// cameFrom makes what was just opened lead back to a menu.
func (m *Model) cameFrom(parent *menu) {
	switch {
	case parent == nil:
	case m.help: // it covers the menu
		m.menu = parent
	case m.prompt != nil:
		m.prompt.back = parent
	case m.menu != nil && m.menu != parent:
		m.menu.back = parent
		if m.menu.second { // saying no to it is a no to both
			m.menu.back = parent.back
		}
	}
}

type menuItem struct {
	label  string
	note   string // shown behind it
	danger bool
	always bool   // stays while searching
	gap    bool   // an empty row or a title, which can't be chosen
	value  string // what a setting is now, in a column of its own
	drawn  bool   // the value is already in the order it's shown in
	// on is set for switches, which keep the menu open.
	on  *bool
	run func() tea.Cmd
	// tint is the color of a dot in front, to pick colors by. nil shows none.
	tint color.Color
	// who is set in lists of chats, which show photos.
	who *chat.Chat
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

// move moves the cursor, past any gaps.
func (mn *menu) move(by int) {
	last := len(mn.items) - 1
	i := min(max(0, mn.cursor+by), last)
	step := 1
	if by < 0 {
		step = -1
	}
	for _, step := range []int{step, -step} { // back again if it ends in one
		for i >= 0 && i <= last && mn.items[i].gap {
			i += step
		}
		i = min(max(0, i), last)
	}
	mn.cursor = max(0, i)
}

func (m *Model) choose(i int) tea.Cmd {
	if i < 0 || i >= len(m.menu.items) || m.menu.items[i].gap {
		return nil
	}
	m.menu.cursor = i
	it := m.menu.items[i]
	if it.on != nil {
		*it.on = !*it.on
		return nil
	}
	parent := m.menu
	if it.run == nil { // cancel
		m.menu = parent.back
		return nil
	}
	m.menu = nil
	cmd := it.run()
	m.cameFrom(parent)
	return cmd
}

func (m *Model) keyMenu(k tea.KeyPressMsg) tea.Cmd {
	if m.menu.colors != nil {
		return m.keySpectrum(k)
	}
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
		m.menu.move(1)
	case "k", "up", "shift+tab":
		m.menu.move(-1)
	case "enter", "space":
		return m.choose(m.menu.cursor)
	case "right":
		return m.peek(m.menu.cursor)
	case "esc", "h", "left":
		m.menu = m.menu.back
	case "q":
		m.menu = nil
	}
	return nil
}

// confirm asks before something that can't be undone easily. The cursor starts
// on "cancel", so a stray enter does nothing.
func (m *Model) confirm(title, note, yes string, run func() tea.Cmd) tea.Cmd {
	return m.showMenu(title, note, menuItem{label: tr("cancel")}, menuItem{label: yes, danger: true, run: run})
}

// confirmTwice is for what would hurt most after a slip of the mouse: it asks
// a second time before running.
func (m *Model) confirmTwice(title, note, yes string, run func() tea.Cmd) tea.Cmd {
	return m.confirm(title, note, yes, m.askAgain(title, note, yes, run))
}

// askAgain asks the second question. The note is the same as in the first one, so
// the rows line up: where its answers were, up to two of them, is now a gap,
// and clicking twice on the same spot does nothing.
func (m *Model) askAgain(title, note, yes string, run func() tea.Cmd) func() tea.Cmd {
	return func() tea.Cmd {
		m.showMenu(trf("really %s", title), note, menuItem{label: tr("cancel")}, menuItem{gap: true}, menuItem{gap: true},
			menuItem{label: trf("yes, %s", yes), danger: true, run: run})
		m.menu.second = true
		return nil
	}
}

// menuHead is what is above the items. It also says how many of them fit, and
// scrolls to the cursor.
func (m *Model) menuHead(width, height int) (rows []string, space int) {
	mn := m.menu
	rows = []string{""}
	if mn.note != "" {
		for _, l := range wrapShown(mn.note, width-6) {
			rows = append(rows, " "+sSubtext.Render(l))
		}
		rows = append(rows, "")
	}
	rows = rows[:min(len(rows), max(1, height-5))]
	if mn.search {
		if mn.query == "" {
			rows = append(rows, "  "+sDim.Render(shown(tr("type to search"))))
		} else {
			rows = append(rows, "  "+sAccent.Render(icons.search+" ")+sText.Render(shown(mn.query))+sAccent.Render("▏"))
		}
	}
	space = max(1, (height-2-len(rows))/mn.rowHeight())
	first := min(mn.cursor, max(0, len(mn.items)-1))
	for first > 0 && mn.items[first-1].gap { // its title should be there too
		first--
	}
	mn.top = max(min(mn.top, first), mn.cursor-space+1)
	return rows, space
}

func (m *Model) menuPane(width, height int) []string {
	mn := m.menu
	if mn.colors != nil {
		return m.spectrumPane(width, height)
	}
	rows, space := m.menuHead(width, height)
	m.paneBar("menu", 1+len(rows), space*mn.rowHeight(), len(mn.items), space, mn.top, func(top int) tea.Cmd {
		mn.top, mn.cursor = top, within(mn.cursor, top, 1, space, len(mn.items))
		mn.move(0)
		return nil
	})
	m.statusZones(0, trf("esc: %s", mn.leave()))
	column := 0 // where the values start
	for _, it := range mn.items {
		if it.value != "" {
			column = max(column, ansi.StringWidth(it.label))
		}
	}
	column = min(column, max(8, (width-12)/2))
	for i := mn.top; i < len(mn.items) && i < mn.top+space; i++ {
		it := mn.items[i]
		if it.who != nil {
			for y := range chatRowHeight {
				m.zone(m.sidebarWidth()+1, 1+len(rows)+y, width-2, func() tea.Cmd { return m.choose(i) })
				m.zones[len(m.zones)-1].right = func() tea.Cmd { return m.peek(i) }
			}
			rows = append(rows, m.whoRows(it.who, it.note, i == mn.cursor, width-4)...)
			continue
		}
		// Also where nothing can be chosen, or a click there would close it.
		m.zone(m.sidebarWidth()+1, 1+len(rows), width-2, func() tea.Cmd { return m.choose(i) })
		if it.gap {
			rows = append(rows, "  "+sAccent.Bold(true).Render(fit(it.label, width-6)))
			continue
		}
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
		room := width - 8
		if it.value != "" {
			room = column
		}
		line := "  " + mark + fitIn(&room, it.label)
		if it.note != "" && room > 2 {
			line += "  " + shownParts(cut(it.note, room-2))
		}
		value, quiet := "", sSubtext
		if it.value != "" {
			line = pad(line, column+4)
			if value = cut(it.value, width-4-column-4-3); !it.drawn {
				value = shown(value)
			}
			value = pad("   "+value, width-4-column-4)
		} else {
			line = pad(line, width-4)
		}
		if i == mn.cursor {
			style, quiet = style.Background(cRow).Bold(true), quiet.Background(cRow)
		}
		row := style.Render(line)
		if it.tint != nil { // the dot takes the place of the mark
			row = style.Render("  ") + style.Foreground(it.tint).Render("●") + style.Render(ansi.TruncateLeft(line, 3, ""))
		}
		if value != "" {
			row += quiet.Render(value)
		}
		rows = append(rows, row)
	}
	return box(rows, mn.title, trf("esc: %s", mn.leave()), width, height, cAccent)
}

// prompt asks for a line of text.
type prompt struct {
	title, note string
	input       textinput.Model
	path        bool        // tab completes
	tips        [][2]string // what can be written, and what it means
	done        func(string) tea.Cmd
	back        *menu // where it was opened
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
		m.menu, m.prompt = m.prompt.back, nil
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
		cmd := p.done(strings.TrimSpace(p.input.Value()))
		m.cameFrom(p.back)
		return cmd
	}
	return m.input(k)
}

func (m *Model) promptPane(width, height int) []string {
	p := m.prompt
	p.input.SetWidth(width - 8)
	m.statusZones(0, tr("enter: ok · esc: cancel"))
	rows := []string{"", " " + sSubtext.Render(fit(p.note, width-6)), "", " " + p.input.View()}
	if len(p.tips) > 0 {
		column := 0
		for _, tip := range p.tips {
			column = max(column, ansi.StringWidth(tip[0]))
		}
		rows = append(rows, "")
		for _, tip := range p.tips {
			rows = append(rows, " "+sAccent.Render(pad(tip[0], column))+"  "+sDim.Render(fit(tip[1], width-7-column)))
		}
	}
	return box(rows, p.title, tr("enter: ok · esc: cancel"), width, height, cAccent)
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
	return m.keyShown != nil || m.finder != nil || m.help || m.viewer != nil || m.packs != nil || m.shared != nil || m.profile != nil || m.members != nil || m.menu != nil || m.prompt != nil
}

func (m *Model) uncover() {
	m.packs, m.finder, m.keyShown = nil, nil, nil
	m.help, m.viewer, m.shared, m.profile, m.members, m.menu, m.prompt = false, nil, nil, nil, nil, nil, nil
}

// Actions on messages.

func canEdit(msg *chat.Message) bool {
	if !msg.Out || msg.Pending || msg.Service || msg.Forward != "" || chat.IsSecret(msg.ChatID) {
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
		return m.say(tr("Pick a message with j and k first"), false)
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
		add(tr("reply"), false, func() tea.Cmd { m.replyTo, m.quote = msg.ID, nil; return m.compose() })
	}
	if canReact(&msg) {
		add(tr("react…"), false, m.reactMenu)
	}
	if canSeeReaders(&msg, c) {
		add(tr("who has seen it…"), false, func() tea.Cmd { return m.showReaders(&msg) })
	}
	if msg.Poll != nil && !msg.Poll.Closed {
		add(tr("vote…"), false, func() tea.Cmd { return m.voteMenu(msg) })
	}
	if len(msg.Buttons) > 0 {
		add(tr("press a button…"), false, func() tea.Cmd { return m.buttonMenu(msg) })
	}
	if msg.Place != nil {
		add(tr("show on a map…"), false, func() tea.Cmd { return m.openPlace(msg) })
	}
	if links := linksIn(msg); len(links) > 0 {
		add(tr("open a link…"), false, func() tea.Cmd { return m.linkMenu(links) })
	}
	if hidesSomething(&msg) {
		add(tr("show or hide the hidden part"), false, func() tea.Cmd { m.reveal(msg.ID); return nil })
	}
	if msg.ReplyTo != 0 {
		add(tr("go to the message it answers"), false, func() tea.Cmd {
			return m.jump(chat.Message{ChatID: msg.ChatID, ID: msg.ReplyTo, Topic: msg.Topic})
		})
	}
	if !msg.Service {
		if c.Secret == nil {
			add(tr("forward…"), false, m.forward)
		}
		add(tr("mark, to pick several"), false, m.mark)
	}
	if msg.File != nil {
		if msg.File.Kind != chat.Document {
			add(tr("open"), false, func() tea.Cmd { return m.openFile(msg) })
		}
		if isMovie(&msg) {
			add(tr("open in a window"), false, func() tea.Cmd { return m.watchOutside(msg, 0) })
		}
		add(trf("save to %s", short(m.saveDir())), false, func() tea.Cmd { return m.save(msg) })
		add(tr("save to another folder…"), false, func() tea.Cmd { return m.saveElsewhere(msg) })
	}
	if f := msg.File; f != nil && f.Kind == chat.Sticker {
		items = append(items, m.stickerItems(*f)...)
	} else if f != nil && f.Kind == chat.Video && f.Motion != "" && !f.Private {
		items = append(items, m.gifItems(*f)...)
	}
	if msg.Text != "" {
		add(tr("copy text"), false, func() tea.Cmd { return tea.Batch(tea.SetClipboard(msg.Text), m.say(tr("Copied"), false)) })
	}
	for i, code := range codeIn(msg) {
		label := tr("copy the code")
		if i > 0 {
			label = trf("copy the code (block %d)", i+1)
		}
		add(label, false, func() tea.Cmd { return m.copyCode(code) })
	}
	if canEdit(&msg) {
		add(tr("edit"), false, func() tea.Cmd { return m.startEdit(msg) })
	}
	if private := c.Kind == chat.User || c.Kind == chat.Bot; !msg.Service && c.Secret == nil && (private || c.Can(chat.PinMessages)) {
		label := tr("pin")
		if msg.Pinned {
			label = tr("unpin")
		}
		add(label, false, func() tea.Cmd { return m.pin(msg) })
	}
	if !msg.Out && msg.SenderID > 0 {
		add(trf("profile of %s", msg.Sender), false, func() tea.Cmd { return m.openProfile(msg.SenderID) })
		if c.Kind == chat.Group && c.Can(chat.BanUsers) {
			add(trf("moderate %s…", msg.Sender), false, func() tea.Cmd {
				return m.memberMenu(c.ID, chat.Member{ID: msg.SenderID, Name: msg.Sender})
			})
		}
	}
	if m.canDelete(&msg) {
		add(tr("delete…"), true, func() tea.Cmd { return m.askDelete(msg) })
	}
	return m.showMenu(tr("message"), cut(msg.Summary(), 200), items...)
}

func (m *Model) pin(msg chat.Message) tea.Cmd {
	ok := tr("Pinned")
	if msg.Pinned {
		ok = tr("Unpinned")
	}
	return m.do(tr("Couldn't change the pin"), ok, func(ctx context.Context) error {
		return m.backend.Pin(ctx, msg.ChatID, msg.ID, !msg.Pinned)
	}, func() tea.Cmd {
		if i, found := m.conv.find(msg.ID); found && m.conv.chat.ID == msg.ChatID {
			m.conv.msgs[i].Pinned = !msg.Pinned
			m.conv.layout()
		}
		return m.loadPins()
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
			return m.do(tr("Couldn't delete"), tr("Deleted"), func(ctx context.Context) error {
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
	items := []menuItem{{label: tr("cancel")}}
	title, note := tr("delete this message?"), cut(list[0].Summary(), 200)
	if len(list) > 1 {
		title = trf("delete %s?", plural(len(list), "message"))
	}
	group := c.Kind == chat.Group && !chat.OwnIDSpace(c.ID)
	if c.Secret != nil && c.Secret.State == chat.SecretEnded { // they can't be told any more
		items = append(items, menuItem{label: tr("delete only for me"), danger: true, run: remove(false)})
	} else if !group || ours || c.Owner || c.Rights != 0 {
		items = append(items, menuItem{label: tr("delete for everyone"), danger: true, run: remove(true)})
	}
	if !chat.OwnIDSpace(c.ID) {
		items = append(items, menuItem{label: tr("delete only for me"), danger: true, run: remove(false)})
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
		return m.say(tr("That message is gone"), true)
	}
	msg := m.conv.msgs[i]
	if text == "" && msg.File == nil {
		return m.say(tr("An empty message can't be saved; delete it instead"), true)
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
		return m.fail(tr("Couldn't edit"), msg.err)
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
