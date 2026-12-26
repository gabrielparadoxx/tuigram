package ui

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

const (
	assistRows  = 6 // at most, without the border
	peopleDelay = 200 * time.Millisecond
	inlineDelay = 400 * time.Millisecond
)

type assistKind int

const (
	commandList assistKind = iota
	peopleList
	inlineList
)

var (
	commandStart = regexp.MustCompile(`^/[A-Za-z0-9_@]*$`)
	mentionStart = regexp.MustCompile(`(?:^|[^\pL\pN_@/.])(@[\pL\pN_]*)$`)
	inlineStart  = regexp.MustCompile(`(?s)^@([A-Za-z][A-Za-z0-9_]{2,31})\s(.*)$`)
)

// searchBots are well-known bots which work in every chat.
var searchBots = []assistItem{
	{name: "@pic", about: "search pictures", insert: "@pic "},
	{name: "@gif", about: "search GIFs", insert: "@gif "},
	{name: "@vid", about: "search videos", insert: "@vid "},
	{name: "@wiki", about: "search Wikipedia", insert: "@wiki "},
}

type assistItem struct {
	name, about string
	insert      string // takes the place of what was typed
	exact       bool   // it's already there as a whole
}

// assist is the list above the text field: the commands of bots after a slash,
// people after an @, or what a bot found for a text like "@pic cats".
type assist struct {
	kind   assistKind
	chat   int64
	typed  string // the part the list is about
	items  []assistItem
	cursor int // -1 while the text field has the keys, only with results
	top    int
	closed bool

	// For the results of a bot.
	bot, query string
	isBot      bool // it has answered before, or is well known
	loading    bool
	gallery    bool
	results    []chat.InlineResult
	next       string
	err        error
}

// known is what we learned about the open chat.
type known struct {
	open     int
	commands []chat.Command
	asked    map[string]bool // what we searched people for, and "/"
	people   []chat.Member
	all      bool // these are all of them
}

type (
	commandsMsg struct {
		open int
		list []chat.Command
		err  error
	}
	peopleTickMsg struct{ view *assist }
	peopleMsg     struct {
		open int
		list []chat.Member
		all  bool
		err  error
	}
	inlineTickMsg struct{ view *assist }
	inlineMsg     struct {
		view   *assist
		offset string
		found  chat.Inline
		err    error
	}
)

// updateAssist keeps the list in step with the text. It runs after every
// update.
func (m *Model) updateAssist() tea.Cmd {
	c := m.conv.chat
	if c == nil || !c.CanSend || c.Secret != nil { // bots and the server would read along
		m.assist = nil
		return nil
	}
	if m.known.open != m.open || m.known.asked == nil {
		m.known = known{open: m.open, asked: map[string]bool{}}
		m.assist = nil
	}
	text := m.composer.Value()
	if text == "" {
		m.assist = nil
		return nil
	}
	_, files := m.attached()
	plain := m.editing == 0 && !files
	a := &assist{chat: c.ID}
	before := m.beforeCursor()
	if x := inlineStart.FindStringSubmatch(text); x != nil && plain {
		a.kind, a.typed, a.bot, a.query, a.cursor = inlineList, text, strings.ToLower(x[1]), strings.TrimSpace(x[2]), -1
	} else if plain && m.composer.Line() == 0 && commandStart.MatchString(before) && (c.Kind == chat.Bot || c.Kind == chat.Group) {
		a.kind, a.typed = commandList, before
	} else if x := mentionStart.FindStringSubmatch(before); x != nil {
		a.kind, a.typed = peopleList, x[1]
	} else {
		m.assist = nil
		return nil
	}
	old := m.assist
	if old != nil && old.kind == a.kind && old.typed == a.typed {
		return nil
	}
	if old != nil && old.kind == a.kind && old.bot == a.bot {
		a.closed = old.closed // until something else is written
	}
	m.assist = a

	switch a.kind {
	case commandList:
		m.listCommands()
		if m.known.asked["/"] {
			return nil
		}
		m.known.asked["/"] = true
		open, id := m.open, c.ID
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			list, err := m.backend.Commands(ctx, id)
			return commandsMsg{open, list, err}
		}
	case peopleList:
		m.listPeople()
		if m.known.all || m.known.asked[strings.ToLower(a.typed)] {
			return nil
		}
		return tea.Tick(peopleDelay, func(time.Time) tea.Msg { return peopleTickMsg{a} })
	}
	a.loading = true
	a.isBot = slices.ContainsFunc(searchBots, func(b assistItem) bool { return b.name == "@"+a.bot })
	if old != nil && old.kind == inlineList && old.bot == a.bot {
		if old.query == a.query && !old.loading { // only a space
			old.typed = a.typed
			m.assist = old
			return nil
		}
		a.isBot = a.isBot || old.isBot
		// The old results stay until there are new ones.
		a.results, a.gallery, a.items = old.results, old.gallery, old.items
	}
	return tea.Tick(inlineDelay, func(time.Time) tea.Msg { return inlineTickMsg{a} })
}

// beforeCursor is the part of the line before the cursor.
func (m *Model) beforeCursor() string {
	lines := strings.Split(m.composer.Value(), "\n")
	if n := m.composer.Line(); n < len(lines) {
		line := []rune(lines[n])
		return string(line[:min(len(line), m.composer.Column())])
	}
	return ""
}

func (m *Model) gotCommands(msg commandsMsg) tea.Cmd {
	if msg.open != m.known.open {
		return nil
	}
	if msg.err != nil {
		return m.fail(tr("Couldn't load the commands"), msg.err)
	}
	m.known.commands = msg.list
	if m.assist != nil && m.assist.kind == commandList {
		m.listCommands()
	}
	return nil
}

func (m *Model) listCommands() {
	a := m.assist
	a.items, a.cursor, a.top = nil, 0, 0
	typed := strings.ToLower(a.typed)
	for _, c := range m.known.commands {
		name := "/" + c.Name
		if c.Bot != "" {
			name += "@" + c.Bot
		}
		if strings.HasPrefix(strings.ToLower(name), typed) {
			a.items = append(a.items, assistItem{name: name, about: c.About, insert: name + " ",
				exact: typed == strings.ToLower(name) || typed == "/"+strings.ToLower(c.Name)})
		}
	}
	exactFirst(a.items)
}

func exactFirst(items []assistItem) {
	slices.SortStableFunc(items, func(x, y assistItem) int {
		rank := func(i assistItem) int {
			if i.exact {
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(x), rank(y))
	})
}

func (m *Model) findPeople(a *assist) tea.Cmd {
	key := strings.ToLower(a.typed)
	if a != m.assist || a.closed || m.known.asked[key] {
		return nil
	}
	m.known.asked[key] = true
	open, id, topic := m.open, a.chat, m.conv.topic
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		list, all, err := m.backend.Mentions(ctx, id, topic, a.typed[1:])
		return peopleMsg{open, list, all, err}
	}
}

func (m *Model) gotPeople(msg peopleMsg) tea.Cmd {
	if msg.open != m.known.open {
		return nil
	}
	if msg.err != nil {
		return m.fail(tr("Couldn't load who is in the chat"), msg.err)
	}
	k := &m.known
	k.all = k.all || msg.all
	for _, p := range msg.list {
		if !slices.ContainsFunc(k.people, func(x chat.Member) bool { return x.ID == p.ID }) {
			k.people = append(k.people, p)
		}
	}
	if a := m.assist; a != nil && a.kind == peopleList {
		chosen := ""
		if a.cursor > 0 && a.cursor < len(a.items) {
			chosen = a.items[a.cursor].name
		}
		m.listPeople()
		if i := slices.IndexFunc(a.items, func(x assistItem) bool { return x.name == chosen }); i > 0 {
			a.cursor = i // stays where the person moved it
		}
	}
	return nil
}

// listPeople shows those who wrote lately first.
func (m *Model) listPeople() {
	a := m.assist
	a.items, a.cursor, a.top = nil, 0, 0
	typed := strings.ToLower(a.typed[1:])
	seen := map[int64]bool{m.backend.Self(): true}
	add := func(p chat.Member) {
		if seen[p.ID] || p.Self || p.Name == "" {
			return
		}
		seen[p.ID] = true
		if !nameMatches(p, typed) {
			return
		}
		it := assistItem{name: p.Name, about: cmp.Or(p.Title, p.Status)}
		if p.Username != "" {
			it.insert, it.exact = "@"+p.Username+" ", strings.ToLower(p.Username) == typed
			it.about = strings.TrimSuffix("@"+p.Username+" · "+it.about, " · ")
		} else {
			// Without a username it takes a link to the person.
			name := strings.NewReplacer("[", "", "]", "").Replace(p.Name)
			if strings.TrimSpace(name) == "" {
				return
			}
			it.insert = chat.ToMarkdown(name, []chat.Entity{{Style: chat.Mention, From: 0, To: len(name), User: p.ID}}) + " "
		}
		a.items = append(a.items, it)
	}
	if m.conv.chat.Kind == chat.Group {
		for _, msg := range slices.Backward(m.conv.msgs) {
			if msg.Out || msg.Service || msg.SenderID <= 0 {
				continue
			}
			p := chat.Member{ID: msg.SenderID, Name: msg.Sender}
			if i := slices.IndexFunc(m.known.people, func(x chat.Member) bool { return x.ID == p.ID }); i >= 0 {
				p = m.known.people[i]
			}
			add(p)
		}
	}
	for _, p := range m.known.people {
		add(p)
	}
	exactFirst(a.items)
	if _, files := m.attached(); !files && m.editing == 0 && m.composer.Value() == a.typed {
		var bots []assistItem
		for _, b := range searchBots {
			b.about = tr(b.about)
			if strings.HasPrefix(b.name, "@"+typed) {
				bots = append(bots, b)
			}
		}
		if typed == "" {
			a.items = append(a.items, bots...)
		} else {
			a.items = append(bots, a.items...)
		}
	}
}

// nameMatches reports whether the username or a part of the name starts with
// the text, which is in lower case.
func nameMatches(p chat.Member, text string) bool {
	if strings.HasPrefix(strings.ToLower(p.Username), text) {
		return true
	}
	return slices.ContainsFunc(strings.Fields(strings.ToLower(p.Name)), func(s string) bool { return strings.HasPrefix(s, text) })
}

// askInline asks the bot, or for more if there is an offset.
func (m *Model) askInline(a *assist, offset string) tea.Cmd {
	if a != m.assist || a.closed {
		return nil // the text has changed since
	}
	a.loading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		found, err := m.backend.AskInline(ctx, a.chat, a.bot, a.query, offset)
		return inlineMsg{a, offset, found, err}
	}
}

func (m *Model) gotInline(msg inlineMsg) {
	a := msg.view
	a.loading, a.err = false, msg.err
	if msg.err != nil {
		a.next = ""
		if msg.offset == "" {
			a.results, a.items = nil, nil
		}
		return
	}
	a.isBot, a.next = msg.found.Bot, msg.found.Next
	if msg.offset == "" {
		a.results, a.items, a.cursor, a.top = nil, nil, -1, 0
		// Pictures without a title say nothing in a list.
		a.gallery = msg.found.Gallery || !slices.ContainsFunc(msg.found.Results, func(r chat.InlineResult) bool { return r.Title != "" || r.About != "" })
	} else if len(msg.found.Results) == 0 {
		a.next = ""
	}
	for _, r := range msg.found.Results {
		a.results = append(a.results, r)
		it := assistItem{name: cmp.Or(r.Title, r.About, tr("untitled")), about: r.About}
		if r.Title == "" {
			it.about = ""
		}
		a.items = append(a.items, it)
	}
}

// assistSpace is how many rows there are for the list with its border.
func (m *Model) assistSpace() int { return m.bodyHeight() + 1 - (1 + 2 + m.inputRows() + 3) }

// assistHeight is 0 unless there is something to show and room for it.
func (m *Model) assistHeight() int {
	a := m.assist
	if a == nil || a.closed || m.focus != onComposer || m.pick != nil || m.record != nil {
		return 0
	}
	rows := min(len(a.items), assistRows, m.assistSpace()-2)
	if a.kind == inlineList {
		if !a.isBot {
			return 0
		}
		if a.gallery && len(a.items) > 0 {
			h, n := m.assistCell()
			rows = h * n
		} else if len(a.items) == 0 {
			rows = min(1, m.assistSpace()-2) // says why
		}
	}
	if rows < 1 {
		return 0
	}
	return rows + 2
}

// assistCell is the height of a picture and how many rows of them there are.
func (m *Model) assistCell() (h, rows int) {
	space := m.assistSpace() - 2
	if h = 5; space < h+3 {
		return max(0, min(h, space)), 1
	}
	if space >= 2*h+8 {
		return h, 2
	}
	return h, 1
}

func (m *Model) assistGrid() grid {
	a := m.assist
	g := grid{x: m.sidebarWidth() + 2, y: m.conv.height + 3, w: 16, cursor: a.cursor, clip: m.inner(), click: m.takeAssist}
	g.h, g.rows = m.assistCell()
	g.cols = max(1, m.conv.width/g.w)
	for i, r := range a.results {
		f := chat.File{}
		if r.File != nil {
			f = *r.File
		}
		if !f.HasPreview {
			f.Emoji = a.items[i].name // shown in place of the picture
		}
		g.files = append(g.files, f)
	}
	a.top = scrolled(min(a.top, max(0, rowsOf(len(g.files), g.cols)-g.rows)), max(0, a.cursor), g.cols, g.rows)
	g.top = a.top
	g.rightClick = g.click
	return g
}

func (m *Model) assistCols() int {
	if m.assist.gallery {
		return max(1, m.conv.width/16)
	}
	return 1
}

func (m *Model) assistBox(width int) []string {
	a := m.assist
	height := m.assistHeight()
	title := map[assistKind]string{commandList: tr("commands"), peopleList: tr("mention"), inlineList: "@" + a.bot}[a.kind]
	status := tr("enter: pick · esc: close")
	if a.kind == inlineList {
		switch {
		case a.loading:
			status = tr("searching…")
		case len(a.items) == 0:
			status = tr("esc: close")
		case a.cursor >= 0:
			status = tr("enter: send · esc: back")
		default:
			status = tr("↑: pick one")
		}
	}
	m.statusZones(m.conv.height+2, status)
	if len(a.items) == 0 {
		line := sDim.Render(shown(tr("nothing found")))
		switch {
		case a.err != nil:
			line = sRed.Render(fit(chat.CleanLine(tr(a.err.Error())), width-4))
		case a.loading:
			line = sDim.Render(shown(tr("searching…")))
		case a.query == "":
			line = sDim.Render(shown(tr("write what to search for")))
		}
		return box([]string{line}, title, status, width, height, cLine)
	}
	if a.gallery {
		return box(m.assistGrid().lines(m), title, status, width, height, cLine)
	}
	visible := height - 2
	a.top = scrolled(min(a.top, max(0, len(a.items)-visible)), max(0, a.cursor), 1, visible)
	m.paneBar("suggestions", m.conv.height+3, visible, len(a.items), visible, a.top, func(top int) tea.Cmd {
		a.top, a.cursor = top, within(max(0, a.cursor), top, 1, visible, len(a.items))
		return nil
	})
	var rows []string
	for i := a.top; i < min(len(a.items), a.top+visible); i++ {
		it := a.items[i]
		m.zone(m.sidebarWidth()+1, m.conv.height+3+len(rows), width-2, func() tea.Cmd { return m.takeAssist(i) })
		room := width - 4
		name := fitIn(&room, it.name)
		about := fit(it.about, room-2)
		if i == a.cursor {
			rows = append(rows, sText.Background(cRow).Bold(true).Render(pad(name+"  "+about, width-4)))
		} else {
			rows = append(rows, cut(sAccent.Render(name)+"  "+sDim.Render(about), width-4))
		}
	}
	return box(rows, title, status, width, height, cLine)
}

// moveAssist moves the cursor, and loads more results near the end.
func (m *Model) moveAssist(by int) tea.Cmd {
	a := m.assist
	if len(a.items) == 0 {
		return nil
	}
	if a.cursor < 0 {
		a.cursor = 0
	} else {
		a.cursor = min(max(0, a.cursor+by), len(a.items)-1)
	}
	if a.kind == inlineList && a.next != "" && !a.loading && a.cursor >= len(a.items)-2*m.assistCols() {
		return m.askInline(a, a.next)
	}
	return nil
}

// keyAssist handles keys for the list, and reports whether it did.
func (m *Model) keyAssist(k tea.KeyPressMsg) (tea.Cmd, bool) {
	a := m.assist
	name := k.String()
	if a.kind != inlineList {
		switch name {
		case "up", "ctrl+p":
			return m.moveAssist(-1), true
		case "down", "ctrl+n":
			return m.moveAssist(1), true
		case "enter":
			if a.items[a.cursor].exact {
				return nil, false // it's all there, so send it
			}
			return m.takeAssist(a.cursor), true
		case "tab":
			return m.takeAssist(a.cursor), true
		case "esc":
			a.closed = true
			return nil, true
		}
		return nil, false
	}
	if a.cursor < 0 {
		switch name {
		case "up", "tab", "enter":
			if len(a.items) > 0 {
				return m.moveAssist(0), true
			}
			if a.loading && name == "enter" {
				return m.say(tr("Still searching…"), false), true
			}
		case "esc":
			a.closed = true
			return nil, true
		}
		return nil, false
	}
	cols := m.assistCols()
	switch name {
	case "left":
		return m.moveAssist(-1), true
	case "right", "tab":
		return m.moveAssist(1), true
	case "up":
		if a.cursor < cols {
			a.cursor = -1
			return nil, true
		}
		return m.moveAssist(-cols), true
	case "down":
		return m.moveAssist(cols), true
	case "enter":
		return m.takeAssist(a.cursor), true
	case "esc":
		a.cursor = -1
		return nil, true
	}
	a.cursor = -1 // typing goes on
	return nil, false
}

// takeAssist writes what was picked into the text, or sends a result.
func (m *Model) takeAssist(i int) tea.Cmd {
	a := m.assist
	if a == nil || i < 0 || i >= len(a.items) {
		return nil
	}
	if a.kind == inlineList {
		o := outgoing{chatID: a.chat, topic: m.conv.topic, replyTo: m.replyTo, quote: m.quoted(), inline: &a.results[i], typed: m.composer.Value()}
		m.assist, m.replyTo = nil, 0
		m.composer.Reset()
		return m.enqueue(o)
	}
	for range utf8.RuneCountInString(a.typed) {
		m.composer, _ = m.composer.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	m.composer.InsertString(a.items[i].insert)
	return m.tellTyping()
}
