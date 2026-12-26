package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/rtl"
)

const (
	// Below this width only the sidebar or the chat is shown, not both.
	narrow = 64

	minWidth, minHeight = 30, 12

	chatRowHeight = 2
	// toolbarWidth is for the buttons next to the text field.
	toolbarWidth = 13
)

// Rows of the sidebar, which depend on whether the folders are folded away.
func (m *Model) searchRow() int {
	if m.hideFolders {
		return 2
	}
	return m.folderRows() + 2
}

func (m *Model) listTopRow() int {
	if m.search.Value() != "" {
		return m.searchRow() + 2 // below the offer to look on Telegram
	}
	return m.searchRow() + 1
}

func (m *Model) sidebarFocused() bool { return m.focus == onSidebar || m.focus == onSearch }

// sidebarWidth includes the separator.
func (m *Model) sidebarWidth() int {
	switch {
	case m.width < narrow:
		if m.sidebarFocused() && !m.covered() {
			return m.width
		}
		return 0
	case m.hideSidebar:
		return 0
	}
	return min(max(26, m.width*3/10), 38)
}

func (m *Model) paneVisible() bool {
	return m.width-m.sidebarWidth() > 0 && m.width >= minWidth && m.height >= minHeight
}

// listRows is how many chats fit in the sidebar.
func (m *Model) listRows() int { return max(1, (m.bodyHeight()-m.listTopRow())/chatRowHeight) }

// resize fits the parts to the window and the size of the draft.
func (m *Model) resize() {
	if m.width == 0 {
		return
	}
	m.keepCursorVisible()
	inner := m.width - m.sidebarWidth() - 2
	if inner < 4 {
		return // hidden
	}
	m.composer.MaxHeight = max(1, min(8, m.height/3))
	if w := max(4, inner-2-toolbarWidth); m.composer.Width() != w {
		m.composer.SetWidth(w)
	}
	if m.pick != nil && m.pickerHeight() < 5 { // the window shrank
		m.pick = nil
		m.setFocus(onComposer)
	}
	m.path.SetWidth(max(4, inner-10))
	// Borders take two rows each, and the hints one.
	height := max(1, m.bodyHeight()-2-2-m.inputRows()-m.pickerHeight()-m.suggestHeight())
	if c := &m.conv; c.width != inner-2 || c.height != height {
		c.width, c.height = inner-2, height
		if c.chat != nil {
			c.layout()
		}
	}
}

// inputRows is the height of the composer with what is shown above it.
func (m *Model) inputRows() int {
	if m.record != nil || m.focus == onPath {
		return 1
	}
	rows := m.composer.Height()
	if m.replyTo != 0 || m.editing != 0 {
		rows++
	}
	if _, ok := m.attached(); ok {
		rows++
	}
	return rows
}

func (m *Model) keepCursorVisible() {
	l := m.listed()
	rows := m.listRows()
	m.search.SetWidth(max(4, m.sidebarWidth()-6))
	if m.cursor != m.lastCursor {
		m.lastCursor = m.cursor
		for i, c := range l {
			if c.ID == m.cursor {
				m.listTop = min(max(m.listTop, i-rows+1), i)
			}
		}
	}
	m.listTop = min(m.listTop, max(0, len(l)-rows))
}

// View draws the whole window from the state of the model.
func (m *Model) View() tea.View {
	if m.width == 0 {
		return tea.NewView("")
	}
	if m.width < minWidth || m.height < minHeight {
		v := tea.NewView(fit(tr("window too small"), m.width))
		v.AltScreen = true
		v.ReportFocus = true
		return v
	}
	m.zones, m.bars = m.zones[:0], m.bars[:0]
	var columns []string
	if w := m.sidebarWidth(); w > 0 {
		columns = append(columns, strings.Join(m.drawBars(m.sidebar(w), 0), "\n"))
	}
	if m.paneVisible() {
		from := len(m.bars)
		columns = append(columns, strings.Join(m.drawBars(m.pane(m.width-m.sidebarWidth()), from), "\n"))
	}
	content := lipgloss.JoinHorizontal(lipgloss.Top, columns...) + "\n"
	if m.playerRows() > 0 {
		content += m.player() + "\n"
	}
	content += m.hints()
	if m.ringing() != nil {
		lines := strings.Split(content, "\n")
		copy(lines, m.callBox())
		content = strings.Join(lines, "\n")
	}
	content = steady(content, m.joinedLetters)
	if !m.joined {
		content = plainEmojis(content)
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = m.windowTitle()
	if c := m.cursorAt(); c != nil && (m.ringing() == nil || c.Y >= callHeight) {
		v.Cursor = c
	}
	v.Images = m.images()
	return v
}

func (m *Model) windowTitle() string {
	unread := 0
	for _, c := range m.chats {
		if c.New() && !c.Muted {
			unread++
		}
	}
	if unread > 0 {
		return trf("tuigram (%d)", unread)
	}
	return "tuigram"
}

func (m *Model) cursorAt() *tea.Cursor {
	var c *tea.Cursor
	switch {
	case m.prompt != nil:
		if c = m.prompt.input.Cursor(); c != nil {
			c.X += m.sidebarWidth() + 3
			c.Y += 4
		}
	case m.covered(), m.record != nil:
	case m.focus == onSearch:
		if c = m.search.Cursor(); c != nil {
			c.X++
			c.Y += m.searchRow()
		}
	case m.focus == onComposer || m.focus == onPicker:
		if c = m.composer.Cursor(); c != nil {
			c.X += m.sidebarWidth() + 2
			c.Y += m.bodyHeight() - 1 - m.composer.Height()
		}
	case m.focus == onPath:
		if c = m.path.Cursor(); c != nil {
			c.X += m.sidebarWidth() + 2
			c.Y += m.bodyHeight() - 2
		}
	}
	return c
}

// Sidebar.

func (m *Model) sidebar(width int) []string {
	w := width
	edge := ""
	if width < m.width {
		w, edge = width-1, sLine.Render("│")
	}
	var rows []string
	add := func(s string) { rows = append(rows, pad(s, w)+edge) }

	arrow, current := "▾ ", ""
	if m.hideFolders {
		arrow, current = "▸ ", " · "+fit(m.folders[m.folder].label(), w-14-ansi.StringWidth(tr("folders")))
	}
	m.zone(0, 0, w-3, func() tea.Cmd { m.toggleFolders(); return nil })
	m.zone(w-3, 0, 3, m.toggleSidebar)
	m.zone(w-7, 0, 4, m.settingsMenu)
	add(between(" "+sAccent.Render(arrow)+sHeading.Render(shown(tr("folders")))+sDim.Render(current), sAccent.Render(icons.settings+"   «"), w-1))
	fits := m.folderRows()
	for i, f := range m.folders {
		if m.hideFolders || i == fits {
			break
		}
		if i == fits-1 && fits < len(m.folders) { // no room for all
			m.zone(0, len(rows), w, m.folderMenu)
			more := " " + sDim.Render(shown(trf("… %d more", len(m.folders)-i)))
			if m.folder >= i {
				more = " " + sAccent.Render("●") + " " + sText.Bold(true).Render(fit(m.folders[m.folder].label(), w-8-ansi.StringWidth(tr("all"))))
			}
			add(between(more, sLine.Render(m.opts.Keys.label("F", false)+" "+shown(tr("all"))), w-1))
			break
		}
		m.zone(0, len(rows), w, func() tea.Cmd {
			m.uncover()
			return tea.Batch(m.chooseFolder(i), m.setFocus(onSidebar))
		})
		unread := m.unreadIn(f)
		mark, style := sDim.Render("○"), sSubtext
		if i == m.folder {
			mark, style = sAccent.Render("●"), sText.Bold(true)
		}
		count := ""
		if unread > 0 {
			count = sDim.Render(fmt.Sprint(unread))
		}
		add(between(" "+mark+" "+style.Render(fit(f.label(), w-5-ansi.StringWidth(count))), count, w-1))
	}
	add("")
	m.zone(0, len(rows), w, func() tea.Cmd { m.uncover(); return m.setFocus(onSearch) })
	if m.focus == onSearch || m.search.Value() != "" {
		add(" " + m.search.View())
	} else {
		add(between(" "+sHeading.Render(shown(tr("chats"))), sLine.Render(shown(tr("/ find"))), w-1))
	}

	l := m.listed()
	if m.search.Value() != "" {
		key := "tab"
		if len(l) == 0 {
			key = "enter"
		}
		m.zone(0, len(rows), w, m.lookFurther)
		add(" " + sAccent.Render(key) + sDim.Render(shownAfter(tr(": look on Telegram"))))
	}
	switch {
	case !m.chatsLoaded:
		add(" " + sDim.Render(shown(tr("loading…"))))
	case len(l) == 0 && m.search.Value() == "":
		add(" " + sDim.Render(shown(tr("nothing here"))))
	}
	m.bar(scrollbar{tr("chats"), width - 1, m.listTopRow(), m.listRows() * chatRowHeight, len(l), m.listRows(), m.listTop, func(top int) tea.Cmd {
		m.listTop = top
		return nil
	}})
	for i := m.listTop; i < len(l) && i < m.listTop+m.listRows(); i++ {
		for _, row := range m.chatRow(l[i], w) {
			rows = append(rows, row+edge)
		}
	}
	for len(rows) < m.bodyHeight() {
		add("")
	}
	return rows[:m.bodyHeight()]
}

func (m *Model) chatRow(c *chat.Chat, w int) []string {
	var bg color.Color
	switch {
	case c.ID == m.cursor && m.sidebarFocused():
		bg = cRow
	case c == m.conv.chat:
		bg = cRowSoft
	}
	on := func(s lipgloss.Style) lipgloss.Style {
		if bg != nil {
			return s.Background(bg)
		}
		return s
	}

	name, count := on(sSubtext), ""
	if c.New() {
		color := sYellow
		if c.Muted {
			color = sDim
		}
		name = on(sText).Bold(true)
		label := "●"
		if c.Unread > 0 {
			label = fmt.Sprint(c.Unread)
		}
		count = on(color).Bold(true).Render(label)
	}
	if c.Mentions > 0 {
		badge := on(sAccent).Bold(true).Render("@")
		if count != "" {
			badge += on(lipgloss.NewStyle()).Render(" ")
		}
		count = badge + count
	}
	if c == m.conv.chat {
		name = on(sAccent).Bold(true)
	}
	when := shown(shortTime(c.Last, time.Now()))
	if m.pinnedHere(c) {
		when = strings.TrimSpace("⌃ " + when)
	}
	prefix := map[chat.Kind]string{chat.Group: "# ", chat.Channel: "» "}[c.Kind]
	if c.Secret != nil {
		prefix = icons.lock + " "
	}

	space := on(lipgloss.NewStyle())
	fill := func(left, right string) string {
		gap := max(0, w-1-ansi.StringWidth(left)-ansi.StringWidth(right))
		return left + space.Render(strings.Repeat(" ", gap)) + right + space.Render(" ")
	}
	title := prefix + fit(c.Name, w-8-ansi.StringWidth(when)-ansi.StringWidth(prefix))
	preview, previewStyle := cut(strings.ReplaceAll(c.Preview, "\n", " "), w-8-ansi.StringWidth(count)), on(sDim)
	if d := strings.Join(strings.Fields(m.drafts[c.ID]), " "); d != "" && c != m.conv.chat {
		preview = cut(trf("draft: %s", d), w-8-ansi.StringWidth(count))
	}
	if t := m.typingIn(c.ID); t != "" {
		preview, previewStyle = cut(t, w-8-ansi.StringWidth(count)), on(sAccent)
	}
	top, bottom := space.Render("    "), space.Render("    ")
	if c.PhotoID == 0 || !m.has(avatarKey(c.ID, c.PhotoID)) {
		// Initials on a colored block stand in for the picture.
		tint := personColor(c.ID)
		top = lipgloss.NewStyle().Background(tint).Foreground(lipgloss.Color("0")).Bold(true).Render(initials(c.Name))
		bottom = on(fg(tint)).Render("▀▀▀▀")
	}
	return []string{
		fill(space.Render(" ")+top+space.Render(" ")+name.Render(title), on(sDim).Render(when)),
		fill(space.Render(" ")+bottom+space.Render(" ")+previewStyle.Render(shownAs(preview)), count),
	}
}

// initials returns up to two letters, centered in four cells.
func initials(name string) string {
	letters := firstLetters(name)
	if w := ansi.StringWidth(letters); w == 0 || w > 4 {
		letters = "#"
	}
	if direction != rtl.Off && rtl.Has(letters) {
		first, n := utf8.DecodeRuneInString(letters)
		letters = shown(string(first) + "\u200c" + letters[n:]) // not joined
	}
	return pad(strings.Repeat(" ", (4-ansi.StringWidth(letters))/2)+letters, 4)
}

func firstLetters(name string) string {
	letters := ""
	for _, word := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(word)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters += string(unicode.ToUpper(r))
		}
		if utf8.RuneCountInString(letters) == 2 {
			break
		}
	}
	return letters
}

// between puts text at both ends of a row.
func between(left, right string, width int) string {
	left = cut(left, width-ansi.StringWidth(right)-1)
	gap := max(0, width-ansi.StringWidth(left)-ansi.StringWidth(right))
	return left + strings.Repeat(" ", gap) + right
}

// Conversation.

func (m *Model) pane(width int) []string {
	total := m.bodyHeight()
	if m.help {
		rows, space := m.helpText(), max(1, total-2)
		m.helpTop = min(max(0, m.helpTop), max(0, len(rows)-space))
		m.paneBar("help", 1, space, len(rows), space, m.helpTop, func(top int) tea.Cmd { m.helpTop = top; return nil })
		m.statusZones(0, tr("esc: close"))
		return box(rows[m.helpTop:], tr("keys"), tr("esc: close"), width, total, cAccent)
	}
	if m.prompt != nil {
		return m.promptPane(width, total)
	}
	if m.menu != nil {
		return m.menuPane(width, total)
	}
	if v := m.viewer; v != nil {
		msg := tr("loading…")
		if p := m.pictures[m.largeKey()]; p != nil && p.failed {
			msg = tr("couldn't load this photo")
		}
		status := tr("s: save · esc: close")
		if isMovie(v) {
			msg = tr("loading…")
			if !m.inViewer() {
				msg = tr("press space to play")
				status = tr("space: play again · esc: close")
			}
		}
		m.closeZone(width, func() tea.Cmd { m.viewer = nil; return nil })
		rows := make([]string, max(0, total/2-1))
		rows = append(rows, center(sDim.Render(shown(msg)), width-4))
		title := v.Sender
		if m.inAlbum() {
			title = strings.TrimSuffix(m.profile.data.Name+" · "+m.profile.albumLabel(), " · ")
			if status = tr("m: menu · esc: close"); len(m.profile.photos) > 1 {
				status = "←→ · " + status
			}
		}
		m.statusZones(0, status)
		return box(rows, title, status, width, total, cAccent)
	}
	if m.keyShown != nil {
		return m.keyPane(width, total)
	}
	if m.packs != nil {
		return m.packsPane(width, total)
	}
	if m.shared != nil {
		return m.sharedPane(width, total)
	}
	if m.profile != nil {
		return m.profilePane(width, total)
	}
	if m.members != nil {
		return m.membersPane(width, total)
	}
	if m.finder != nil {
		return m.finderPane(width, total)
	}
	c := m.conv.chat
	if c == nil {
		rows := make([]string, max(0, (total-2)/2-2))
		m.zone(m.sidebarWidth()+1, len(rows)+4, width-2, m.openHelp)
		for _, l := range []string{sAccent.Bold(true).Render("tuigram"), "", sDim.Render(shown(tr("pick a chat and press enter"))), sDim.Render(shown(tr("? shows all keys")))} {
			rows = append(rows, center(l, width-4))
		}
		return box(rows, "", "", width, total, cLine)
	}

	border := cLine
	if m.focus == onMessages {
		border = cAccent
	}
	status := map[chat.Kind]string{chat.Bot: tr("bot"), chat.Group: tr("group"), chat.Channel: tr("channel")}[c.Kind]
	if m.conv.loading {
		status = tr("loading…")
	} else if !m.conv.follow || m.conv.gap {
		status = tr("G: newest")
		if c.Unread > 0 {
			status = trf("%d new · G: newest", c.Unread)
		}
	} else if t := m.typingIn(c.ID); t != "" {
		status = t
	} else if c.Secret != nil {
		status = secretStatus(c.Secret)
	} else if c.Muted {
		status = strings.TrimPrefix(status+" · muted", " · ")
	}
	body := m.conv.view()
	if len(m.conv.msgs) == 0 && !m.conv.loading {
		body[len(body)-1] = center(sDim.Render(shown(tr("no messages yet"))), m.conv.width)
	}
	// The top border has the sidebar button and the name, which opens the
	// profile or the members.
	side := m.sidebarWidth()
	m.zone(side, 0, width, func() tea.Cmd {
		if c.Kind == chat.Group {
			return m.openMembers(c.ID)
		}
		return m.openProfile(c.ID)
	})
	m.zone(side, 0, 5, m.toggleSidebar)
	if !m.conv.follow || m.conv.gap {
		m.zone(side+width-ansi.StringWidth(status)-4, 0, ansi.StringWidth(status)+4, m.toNewest)
	}
	m.paneBar("messages", 1, m.conv.height, len(m.conv.lines), m.conv.height, m.conv.offset, func(top int) tea.Cmd {
		m.conv.scroll(top - m.conv.offset)
		return m.older()
	})
	name := c.Name
	if m.conv.topic != 0 {
		name += " › " + m.conv.topicName
	}
	if c.Secret != nil {
		name = icons.lock + " " + name
	}
	frame := box
	if b := m.conv.back; b != nil {
		name, frame = tr("comments"), rails
		if ch := m.chat(b.ChatID); ch != nil {
			name += " · " + ch.Name
		}
		status = strings.TrimPrefix(strings.TrimPrefix(status, tr("group")), " · ")
		status = strings.TrimPrefix(status+" · esc: back", " · ")
	}
	if c.Mentions > 0 && m.conv.back == nil {
		label := fmt.Sprintf("@%d", c.Mentions)
		status = strings.TrimSuffix(label+" · "+status, " · ")
		w := ansi.StringWidth(cut(status, (width-2)/2))
		m.zone(side+width-3-w, 0, ansi.StringWidth(label), func() tea.Cmd { return m.nextMention(c.ID) })
	}
	blank := max(0, m.conv.height-len(m.conv.lines))
	for _, s := range m.conv.spots {
		if y := blank + s.line - m.conv.offset; y >= 0 && y < m.conv.height && s.w > 0 {
			m.zone(side+2+s.col, 1+y, s.w, func() tea.Cmd { return m.act(s) })
		}
	}
	if m.conv.barRows() > 0 {
		body[0] = m.pinBar()
		m.zone(side+2, 1, m.conv.width, m.showPins)
	}
	out := frame(body, icons.menu+" "+name, status, width, m.conv.height+2, border)
	if m.pick != nil {
		out = append(out, m.pickerBox(width)...)
	}
	if m.suggestHeight() > 0 {
		out = append(out, m.suggestBox(width)...)
	}

	border = cLine
	if m.focus == onComposer || m.focus == onPath {
		border = cAccent
	}
	if r := m.record; r != nil {
		start := sRed.Render(shown(trf("%s recording ", icons.mic))) + sText.Render(pad(clock(int(time.Since(r.rec.Started).Seconds())), 8))
		send, stop := shown(trf("%s send", icons.send)), shown(trf("%s cancel", icons.cancel))
		line := start + sAccent.Render(send) + "    " + sDim.Render(stop)
		at := side + 2 + ansi.StringWidth(start)
		m.zone(at, len(out)+1, ansi.StringWidth(send), func() tea.Cmd { return m.keyRecording(tea.KeyPressMsg{Code: tea.KeyEnter}) })
		m.zone(at+ansi.StringWidth(send)+4, len(out)+1, ansi.StringWidth(stop), func() tea.Cmd { return m.keyRecording(tea.KeyPressMsg{Code: tea.KeyEscape}) })
		m.statusZones(len(out), tr("enter: send · esc: cancel"))
		return append(out, box([]string{line}, "", tr("enter: send · esc: cancel"), width, total-len(out), cRed)...)
	}
	if m.focus == onPath {
		return append(out, box([]string{m.path.View()}, tr("attach"), "", width, total-len(out), border)...)
	}
	var input []string
	if m.editing != 0 {
		input = append(input, sAccent.Render(shown(trf("%s editing", icons.edit)))+sDim.Render(shownAfter(tr("  esc cancels"))))
	}
	if files, ok := m.attached(); ok {
		input = append(input, sAccent.Render("+ ")+sSubtext.Render(fit(uploadNames(files), width-7-ansi.StringWidth(tr("esc removes"))))+sDim.Render(shownAfter(tr("  esc removes"))))
	}
	if m.replyTo != 0 {
		quote := tr("a message")
		if i, ok := m.conv.find(m.replyTo); ok {
			quote = m.conv.msgs[i].Sender + ": " + m.conv.msgs[i].Summary()
			if q := m.quoted(); q != nil {
				quote = m.conv.msgs[i].Sender + ": “" + chat.CleanLine(q.Text) + "”"
			}
		}
		room := width - 8 - ansi.StringWidth(tr("esc cancels"))
		input = append(input, sAccent.Render("↳ ")+sSubtext.Render(pad(shownAs(cut(trf("replying to %s", quote), room)), room))+sDim.Render(shownAfter(tr("  esc cancels"))))
	}
	if c.CanSend {
		m.composer.Placeholder = tr("write a message")
		if m.conv.back != nil {
			m.composer.Placeholder = tr("write a comment")
		}
		if _, ok := m.attached(); ok {
			m.composer.Placeholder = tr("add a caption, or just press enter")
		}
		if m.conv.closed {
			m.composer.Placeholder = tr("this topic is closed")
		}
	} else if c.Secret != nil {
		m.composer.Placeholder = secretWhy(c.Secret)
		m.zone(side+1, len(out)+1, width-2, func() tea.Cmd { return m.secretMenu(c) })
	} else if c.Outside {
		m.composer.Placeholder = tr("click here to join")
		m.zone(side+1, len(out)+1, width-2, func() tea.Cmd { return m.askJoin(chat.Invite{Chat: c, Name: c.Name, Kind: c.Kind}) })
	} else {
		m.composer.Placeholder = tr("you can't write here")
	}
	if m.pasting == c.ID {
		m.composer.Placeholder = tr("getting the picture…")
	}
	if s := m.composer.Placeholder; rtl.Has(s) {
		m.composer.Placeholder = fit(s, m.composer.Width())
	}
	// The notes about esc do their own thing, whatever esc would undo first.
	note := len(out) + 1
	if m.editing != 0 {
		m.zone(side+2+ansi.StringWidth(trf("%s editing", icons.edit)), note, 2+ansi.StringWidth(tr("esc cancels")), func() tea.Cmd { m.stopEdit(); return nil })
		note++
	}
	if _, ok := m.attached(); ok {
		w := ansi.StringWidth(input[note-len(out)-1])
		undo := ansi.StringWidth(tr("esc removes"))
		m.zone(side+2+w-undo, note, undo, func() tea.Cmd { delete(m.attachments, c.ID); return nil })
		note++
	}
	if m.replyTo != 0 {
		undo := ansi.StringWidth(tr("esc cancels"))
		m.zone(side+width-3-undo, note, undo+1, func() tea.Cmd { m.replyTo = 0; return nil })
	}
	for i, l := range strings.Split(m.composer.View(), "\n") {
		if i == 0 && c.CanSend {
			l = pad(l, width-4-toolbarWidth) + m.toolbar(side+width-2-toolbarWidth, len(out)+1+len(input))
		}
		input = append(input, l)
	}
	return append(out, frame(input, "", "", width, total-len(out), border)...)
}

// toolbar draws the buttons of the text field: a file, emojis and stickers,
// and a voice message. Enter sends.
func (m *Model) toolbar(x, y int) string {
	out, at := " ", 1
	for _, b := range []struct {
		icon string
		act  func() tea.Cmd
	}{
		{icons.attach, func() tea.Cmd { return m.browse() }},
		{icons.smile, func() tea.Cmd { return m.openPicker(m.pickTab) }},
		{icons.more, func() tea.Cmd { m.setFocus(onComposer); return m.sendMenu() }},
		{icons.mic, func() tea.Cmd { m.setFocus(onComposer); return m.startRecording() }},
	} {
		w := ansi.StringWidth(b.icon)
		m.zone(x+at, y, w+1, b.act) // with the space after it, easier to hit
		out += sAccent.Render(b.icon) + "  "
		at += w + 2
	}
	return out
}

// box draws rows inside a rounded border with a title. Text from other people
// is already clean at this point, so it can't break out.
func box(rows []string, title, status string, width, height int, border color.Color) []string {
	line := fg(border)
	inner := width - 2
	top := ""
	if status != "" {
		status = " " + shownParts(cut(status, inner/2)) + " "
	}
	if title != "" {
		title = " " + shownTitle(cut(title, inner-ansi.StringWidth(status)-5)) + " "
		top = line.Render("─") + sText.Bold(true).Render(title)
	}
	dashes := max(0, inner-ansi.StringWidth(top)-ansi.StringWidth(status)-1)
	out := []string{line.Render("╭") + top + line.Render(strings.Repeat("─", dashes)) + sDim.Render(status) + line.Render("─╮")}
	for i := range height - 2 {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		out = append(out, line.Render("│")+" "+pad(row, inner-2)+" "+line.Render("│"))
	}
	return append(out, line.Render("╰"+strings.Repeat("─", inner)+"╯"))
}

// rails is box without the top and bottom border: lines on both sides only.
func rails(rows []string, title, status string, width, height int, border color.Color) []string {
	line := fg(border)
	inner := width - 2
	top := ""
	if title != "" || status != "" {
		top = between(" "+sText.Bold(true).Render(shownTitle(cut(title, inner/2))), sDim.Render(shownParts(cut(status, inner/2-1)))+" ", width)
	}
	out := []string{pad(top, width)}
	for i := range height - 2 {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		out = append(out, line.Render("│")+" "+pad(row, inner-2)+" "+line.Render("│"))
	}
	return append(out, strings.Repeat(" ", width))
}

func (m *Model) helpText() []string {
	var rows []string
	for _, s := range []struct {
		title string
		keys  [][2]string
	}{
		{"anywhere", [][2]string{{"ctrl+k", "jump to a chat"}, {"tab", "next area"}, {",", "settings: color, cache, notifications"}, {"P", "my profile"}, {"ctrl+b", "show or hide the sidebar"}, {"alt+d", "decline a call; answer it on your phone"}, {"ctrl+q", "quit"}}},
		{"while a sound plays, anywhere", [][2]string{{"click the song, tab", "the player gets the keys (click again to leave): ←→ songs, , . 5 s, ↑↓ volume"}, {"alt+p", "pause or go on"}, {"alt+[ alt+]", "previous, next song"}, {"alt+, alt+.", "back, ahead 5 s; or click on the bar"}, {"alt+s", "speed"}, {"alt+- alt+=", "volume (or scroll on the player)"}, {"alt+x", "stop"}}},
		{"sidebar", [][2]string{{"j k", "move"}, {"enter", "open"}, {"p", "profile; also to clear, delete, leave"}, {"/", "find"}, {"1-9 F", "switch folder, pick one from a list"}, {"n", "new chat, group or channel; open a link"}, {"M A", "mute, archive"}, {"T R", "pin to the top, mark as read or unread"}, {"@", "next message which mentions you"}, {"ctrl+f", "search all messages"}, {"u", "members of a group"}, {"b f", "hide the sidebar, the folders"}}},
		{"messages", [][2]string{{"j k", "pick a message"}, {"drag on text", "copy it, or reply to that part"}, {"click on code", "copy it"}, {"o enter", "open a photo, video, sound, link, poll or button"}, {"w", "in a video: open it in a window"}, {"space [ ] x", "pause, skip 5 s, stop"}, {"m", "menu: pin, delete, moderate…"}, {"+", "react, or click on a reaction"}, {"@", "next message which mentions or answers you, or click on @"}, {"S", "who has seen your message, or click on ✓✓"}, {"f", "forward"}, {"v", "mark several to forward or delete"}, {"/ ctrl+f", "search this chat"}, {"from: has:", "there: who wrote it, or what is in it: photo, link, file…"}, {"after: before:", "there: since a day, until the day before one"}, {"t", "topics of a forum"}, {"T", "pinned messages, or click on the bar"}, {"c", "comments on a channel post"}, {"r y e d", "reply, copy, edit, delete"}, {"u", "members, admins and group settings"}, {"a", "stop or play GIFs"}, {"p", "profile of the chat, with shared photos, videos, files, links… (sender: m)"}, {"s", "save the file"}, {"g G", "oldest loaded, newest"}, {"ctrl+u ctrl+d", "scroll"}, {"i", "write"}, {"esc", "back to the sidebar"}, {"ctrl+r", "reload"}}},
		{"writing", [][2]string{{"enter", "send"}, {"shift+enter", "new line (or ctrl+j)"}, {"drag, shift+←→", "select, which copies"}, {"ctrl+o", "attach a file, twice to browse"}, {"** __ ~~ ` ||", "around words: bold, italic, struck, code, hidden"}, {"[text](link)", "a link"}, {"/", "commands of a bot"}, {"@", "mention someone"}, {"@pic cats", "search with a bot: pic, gif, vid, wiki…"}, {"ctrl+t", "send later or quietly, polls"}, {"ctrl+t", "in a secret chat: its key, timer and end"}, {"ctrl+e ctrl+s", "emojis and GIFs, stickers"}, {"ctrl+p", "there: add or remove packs"}, {"ctrl+t", "there: favorite, show the pack"}, {"type, ctrl+a", "there: search all GIFs and stickers; save a GIF, add a pack"}, {"ctrl+v", "attach a copied picture"}, {"ctrl+r", "record a voice message"}, {"esc", "undo, then leave"}}},
	} {
		rows = append(rows, sHeading.Render(shown(tr(s.title))))
		for _, k := range s.keys {
			what := tr(k[1])
			if rtl.Has(what) {
				what = fit(what, m.width-m.sidebarWidth()-4-17)
			}
			rows = append(rows, "  "+pad(sAccent.Render(fit(m.opts.Keys.label(tr(k[0]), s.title == "writing"), 15)), 15)+sSubtext.Render(what))
		}
		rows = append(rows, "")
	}
	return rows
}

func (m *Model) openHelp() tea.Cmd {
	m.help, m.helpTop = true, 0
	return nil
}

// hints is the bottom row. A click on a key there is the same as pressing it.
func (m *Model) hints() string {
	right := sGreen.Render("● ") + sDim.Render(shown(tr("online"))+" ")
	if !m.online {
		right = sRed.Render("● ") + sDim.Render(shown(tr("connecting…"))+" ")
	}
	if p := m.play; p != nil && m.playerRows() == 0 {
		icon := icons.play + " "
		if p.state.Paused {
			icon = icons.pause + " "
		}
		right = sAccent.Render(icon) + sSubtext.Render(fit(p.name, 18)) + " " + sDim.Render(clock(int(p.state.Pos))+" ") + right
	}
	if m.notice != "" {
		style := sYellow
		if m.noticeIsErr {
			style = sRed
		}
		return pad(between(" "+style.Render(shownAs(cut(m.notice, m.width-ansi.StringWidth(right)-2))), right, m.width), m.width)
	}
	var keys []string
	switch {
	case m.help:
		keys = []string{"↑↓", "scroll", "esc", "close"}
	case m.prompt != nil:
		keys = []string{"enter", "ok", "esc", "cancel"}
	case m.spectrum() != nil:
		keys = []string{"enter", "use this color", "esc", m.menu.leave()}
	case m.menu != nil:
		keys = []string{"↑↓", "move", "enter", "choose", "esc", m.menu.leave()}
		if m.menu.rowHeight() > 1 {
			keys = append([]string{"→", "profile and photo"}, keys...)
		}
	case m.playerOn && m.play != nil:
		keys = []string{"←→", "previous, next song", "space", "pause", ",", "back 5 s", ".", "ahead 5 s", "↑↓", "volume", "s", "speed", "o", "show it", "x", "stop", "esc", "leave"}
	case m.record != nil:
		keys = []string{"enter", "send", "esc", "cancel"}
	case m.inAlbum():
		keys = []string{"←→", "other photos", "s", "save", "m", "menu", "esc", "close"}
	case isMovie(m.viewer):
		keys = []string{"space", "pause", "←→", "skip", "↑↓", "volume", "w", "open in a window", "s", "save", "esc", "close"}
	case m.viewer != nil:
		keys = []string{"s", "save", "esc", "close"}
	case m.keyShown != nil:
		keys = []string{"esc", "close"}
	case m.packs != nil && m.packs.open != nil:
		keys = []string{"←↑↓→", "move", "enter", "send", "a", "add or remove the pack", "m", "menu", "esc", "back"}
	case m.packs != nil:
		keys = []string{"enter", "look inside", "a", "add or remove", "1", "mine", "2", "trending", "/", "find", "esc", "close"}
	case m.shared != nil:
		keys = []string{"enter", "open", "s", "save", "y", "copy", "esc", "back"}
	case m.profile != nil:
		keys = []string{"↑↓", "move", "enter", "choose", "o", "enlarge the photo", "esc", m.profile.leave()}
		if len(m.profile.photos) > 1 {
			keys = append([]string{"←→", "photos"}, keys...)
		}
	case m.finder != nil:
		keys = []string{"↑↓", "move", "enter", "go there", "/", "search again", "esc", "close"}
	case m.members != nil:
		keys = []string{"enter", "actions", "p", "profile", "/", "find", "a", "group", "esc", "close"}
	case m.focus == onPicker:
		keys = []string{"←↑↓→", "move", "enter", "pick", "tab", "emoji, stickers, gifs", "type", "search", "ctrl+a", "save, add pack", "ctrl+t", "menu", "ctrl+p", "packs", "esc", "close"}
	case m.focus == onPath:
		keys = []string{"ctrl+o", "browse in a window", "tab", "complete", "enter", "attach", "esc", "cancel"}
	case m.focus == onSearch:
		keys = []string{"enter", "open", "↑↓", "move", "esc", "cancel"}
	case m.focus == onSidebar:
		keys = []string{"enter", "open", "p", "profile", "n", "new", "/", "find", "1-9", "folder", "?", "keys"}
	case m.focus == onMessages && m.secretHere():
		keys = []string{"j/k", "pick", "m", "menu", "o", "open", "r", "reply", "p", "secret chat", "/", "search", "i", "write", "?", "keys"}
	case m.secretHere():
		keys = []string{"enter", "send", "ctrl+o", "file", "ctrl+e", "emoji", "ctrl+t", "secret chat", "ctrl+r", "voice", "esc", "messages", "ctrl+k", "jump"}
	case m.focus == onMessages:
		keys = []string{"j/k", "pick", "m", "menu", "o", "open", "r", "reply", "+", "react", "f", "forward", "/", "search", "i", "write", "?", "keys"}
	default:
		keys = []string{"enter", "send", "ctrl+o", "file", "ctrl+e", "emoji", "ctrl+t", "later, poll", "ctrl+r", "voice", "esc", "messages", "ctrl+k", "jump"}
	}
	var b strings.Builder
	x, limit := 0, m.width-ansi.StringWidth(right)-1
	for i := 0; i < len(keys); i += 2 {
		label, text := m.opts.Keys.label(keys[i], m.isTyping()), shown(tr(keys[i+1]))
		if label == "type" {
			label = shown(tr(label))
		}
		m.hintZones(x+1, m.height-1, keys[i], label, text, limit)
		x += ansi.StringWidth(label) + ansi.StringWidth(text) + 3
		b.WriteString(" " + sAccent.Render(label) + " " + sDim.Render(text) + " ")
	}
	return pad(between(b.String(), right, m.width), m.width)
}
