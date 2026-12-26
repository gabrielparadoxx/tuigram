package ui

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tuigram/internal/chat"
	"tuigram/internal/emoji"
)

const (
	emojiTab = iota
	stickerTab
	gifTab
)

// picker offers emojis, stickers and GIFs above the composer.
type picker struct {
	tab         int
	query       string
	emojis      []emoji.Emoji
	set         int
	files       []chat.File
	cursor, top int
	loading     bool
	waiting     int // answers still missing for a search
	err         error
	// next is where found GIFs go on, empty at the end.
	next string
}

// searchDelay waits for more typing before asking Telegram.
const searchDelay = 300 * time.Millisecond

type (
	setsMsg struct {
		sets []chat.StickerSet
		err  error
	}
	filesMsg struct {
		view  *picker
		files []chat.File
		err   error
	}
	searchTickMsg struct{ view *picker }
	foundMsg      struct {
		view  *picker
		files []chat.File
		next  string // for GIFs
		err   error
	}
)

func (m *Model) openPicker(tab int) tea.Cmd {
	if m.conv.chat == nil || !m.conv.chat.CanSend {
		return nil
	}
	if m.secretHere() && tab != emojiTab {
		if m.pick != nil {
			return m.say(tr("Stickers and GIFs don't work in secret chats yet"), false)
		}
		tab = emojiTab
	}
	if m.pick != nil && m.pick.tab == tab {
		return m.closePicker()
	}
	m.pick, m.pickTab = &picker{tab: tab}, tab
	if m.pickerHeight() < 5 {
		m.pick = nil
		return m.say(tr("The window is too small for this"), false)
	}
	focus := m.setFocus(onPicker)
	switch tab {
	case emojiTab:
		m.findEmojis()
	case stickerTab:
		if m.sets == nil {
			m.pick.loading = true
			return tea.Batch(focus, func() tea.Msg {
				ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
				defer cancel()
				sets, err := m.backend.StickerSets(ctx)
				return setsMsg{sets, err}
			})
		}
		return tea.Batch(focus, m.loadFiles())
	case gifTab:
		return tea.Batch(focus, m.loadFiles())
	}
	return focus
}

func (m *Model) closePicker() tea.Cmd {
	m.pick = nil
	return m.setFocus(onComposer)
}

func (m *Model) findEmojis() {
	p := m.pick
	p.emojis, p.cursor, p.top = emoji.Search(p.query), 0, 0
	if p.query == "" {
		p.emojis = slices.Concat(m.usedEmojis, p.emojis)
	}
}

func (m *Model) loadFiles() tea.Cmd {
	// A fresh value, so late answers for another set are recognized.
	p := &picker{tab: m.pick.tab, set: m.pick.set, loading: true}
	m.pick = p
	var set chat.StickerSet
	if p.tab == stickerTab {
		if p.set >= len(m.sets) {
			p.loading = false
			return nil
		}
		set = m.sets[p.set]
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		if p.tab == gifTab {
			files, err := m.backend.SavedGIFs(ctx)
			return filesMsg{p, files, err}
		}
		files, err := m.backend.Stickers(ctx, set)
		return filesMsg{p, files, err}
	}
}

// findStickers searches for what was typed.
func (m *Model) findStickers(query string) tea.Cmd {
	p := &picker{tab: stickerTab, set: m.pick.set, query: query, loading: true}
	m.pick = p
	if strings.TrimSpace(query) == "" {
		p.query = ""
		return m.loadFiles()
	}
	return tea.Tick(searchDelay, func(time.Time) tea.Msg { return searchTickMsg{p} })
}

func (m *Model) searchNow(p *picker) tea.Cmd {
	if p != m.pick {
		return nil // more was typed
	}
	if p.tab == gifTab {
		return m.askGIFs(p, "")
	}
	p.waiting = 2
	return tea.Batch(m.searchStickers(p.query, func(files []chat.File, err error) tea.Msg { return foundMsg{view: p, files: files, err: err} })...)
}

func (m *Model) gotFound(msg foundMsg) {
	p := msg.view
	p.waiting--
	p.loading = p.waiting > 0
	if msg.next != "" {
		p.next = msg.next
	}
	if msg.err != nil && len(p.files) == 0 {
		p.err = msg.err
		return
	}
	p.files = merge(p.files, msg.files)
	if len(p.files) > 0 {
		p.err = nil
	}
}

func (m *Model) gotSets(msg setsMsg) tea.Cmd {
	if msg.err == nil {
		m.sets = msg.sets
	}
	if m.pick == nil || m.pick.tab != stickerTab || m.pick.query != "" {
		return nil
	}
	if msg.err != nil {
		m.pick.loading, m.pick.err = false, msg.err
		return nil
	}
	return m.loadFiles()
}

func (m *Model) changeSet(by int) tea.Cmd {
	if m.pick.tab != stickerTab || len(m.sets) == 0 {
		return nil
	}
	m.pick.set = (m.pick.set + by + len(m.sets)) % len(m.sets)
	return m.loadFiles()
}

func (p *picker) count() int {
	if p.tab == emojiTab {
		return len(p.emojis)
	}
	return len(p.files)
}

// pickerHeight includes the border. It leaves at least one line of messages.
func (m *Model) pickerHeight() int {
	if m.pick == nil {
		return 0
	}
	return min(15, m.bodyHeight()-2-m.inputRows()-3-m.suggestHeight())
}

// grid returns the size of a cell and how many fit.
func (m *Model) grid() (w, h, cols, rows int) {
	space := max(1, m.pickerHeight()-3)
	switch m.pick.tab {
	case emojiTab:
		w, h = 4, 1
	case stickerTab:
		w, h = 10, min(5, space)
	default:
		w, h = 18, min(6, space)
	}
	return w, h, max(1, m.conv.width/w), max(1, space/h)
}

func (m *Model) movePick(by int) {
	p := m.pick
	p.cursor = min(max(0, p.cursor+by), max(0, p.count()-1))
	_, _, cols, rows := m.grid()
	row := p.cursor / cols
	p.top = max(min(p.top, row), row-rows+1)
}

func (m *Model) keyPicker(k tea.KeyPressMsg) tea.Cmd {
	p := m.pick
	_, _, cols, rows := m.grid()
	// The suggestions are below the picker, so "down" leads there.
	if m.suggestHeight() > 0 {
		if m.hint.cursor >= 0 {
			if cmd, ok := m.keySuggest(k); ok {
				return cmd
			}
		} else if k.String() == "down" && p.cursor/cols == max(0, p.count()-1)/cols {
			m.hint.cursor = 0
			return nil
		}
	}
	switch k.String() {
	case "esc":
		if p.query != "" && p.tab != emojiTab {
			return m.pickerSearch("")
		}
		return m.closePicker()
	case "ctrl+a":
		return m.addPick()
	case "ctrl+p":
		return m.openPacks(myPacks, "")
	case "ctrl+t":
		if p.tab != emojiTab && p.cursor < len(p.files) {
			return m.pickerGrid().rightClick(p.cursor)
		}
	case "ctrl+e":
		return m.openPicker(emojiTab)
	case "ctrl+s":
		return m.openPicker(stickerTab)
	case "tab":
		return m.openPicker((p.tab + 1) % 3)
	case "shift+tab":
		return m.openPicker((p.tab + 2) % 3)
	case "left":
		m.movePick(-1)
	case "right":
		m.movePick(1)
		return m.morePicks()
	case "up":
		m.movePick(-cols)
	case "down":
		m.movePick(cols)
		return m.morePicks()
	case "pgup":
		m.movePick(-cols * rows)
	case "pgdown":
		m.movePick(cols * rows)
		return m.morePicks()
	case "enter":
		return m.take(p.cursor)
	case "ctrl+left":
		return m.changeSet(-1)
	case "ctrl+right":
		return m.changeSet(1)
	case "backspace":
		if p.query != "" {
			_, n := utf8.DecodeLastRuneInString(p.query)
			return m.pickerSearch(p.query[:len(p.query)-n])
		}
	default:
		if p.tab == stickerTab && p.query == "" && (k.Text == "[" || k.Text == "]") {
			return m.changeSet(map[string]int{"[": -1, "]": 1}[k.Text])
		}
		if k.Text != "" {
			return m.pickerSearch(p.query + k.Text)
		}
	}
	return nil
}

func (m *Model) pickerSearch(query string) tea.Cmd {
	switch m.pick.tab {
	case emojiTab:
		m.pick.query = query
		m.findEmojis()
	case stickerTab:
		return m.findStickers(query)
	case gifTab:
		return m.findGIFs(query)
	}
	return nil
}

// take inserts an emoji, or sends a sticker or GIF.
func (m *Model) take(i int) tea.Cmd {
	p := m.pick
	if i < 0 || i >= p.count() {
		return nil
	}
	p.cursor = i
	if p.tab == emojiTab {
		e := p.emojis[i]
		m.composer.InsertString(e.Text)
		m.usedEmojis = slices.DeleteFunc(m.usedEmojis, func(x emoji.Emoji) bool { return x == e })
		m.usedEmojis = slices.Insert(m.usedEmojis, 0, e)
		m.usedEmojis = m.usedEmojis[:min(len(m.usedEmojis), 16)]
		return nil // stays open, to add more
	}
	f := p.files[i]
	return tea.Batch(m.closePicker(), m.sendSticker(f))
}

// choosePack lists our packs to jump to one.
func (m *Model) choosePack() tea.Cmd {
	var items []menuItem
	for i, s := range m.sets {
		items = append(items, menuItem{label: s.Title, run: func() tea.Cmd {
			m.pick = &picker{tab: stickerTab, set: i}
			return tea.Batch(m.setFocus(onPicker), m.loadFiles())
		}})
	}
	return m.showMenu(tr("sticker packs"), "", append(items,
		menuItem{label: tr("add or remove packs…"), run: func() tea.Cmd { return m.openPacks(myPacks, "") }})...)
}

func (m *Model) pickerBox(width int) []string {
	p := m.pick
	height, inner := m.pickerHeight(), width-4
	x, y := m.sidebarWidth()+2, m.conv.height+3 // the first cell inside the border
	head := &heading{m: m, x: x, y: y}
	for i, name := range []string{trf("%s emoji", icons.smile), trf("%s stickers", icons.sticker), trf("%s gifs", icons.gif)} {
		if i == p.tab {
			head.put(name, sAccent.Bold(true), nil)
		} else {
			head.put(name, sDim, func() tea.Cmd { return m.openPicker(i) })
		}
	}
	head.put("│", sLine, nil)
	status := tr("esc: close")
	hint := icons.search + " " + map[int]string{emojiTab: tr("type to search"), stickerTab: tr("type to search all stickers"), gifTab: tr("type to search all GIFs")}[p.tab]
	if p.query != "" {
		head.put(icons.search+" "+p.query+"▏", sText, nil)
	} else if p.tab != stickerTab {
		head.put(hint, sDim, nil)
	}
	switch {
	case p.tab == emojiTab && p.cursor < len(p.emojis):
		status = p.emojis[p.cursor].Name
	case p.tab == stickerTab && p.query != "":
		status = tr("your packs first · ctrl+a: add its pack · esc: clear")
	case p.tab == gifTab && p.query != "":
		status = tr("ctrl+a: save to your GIFs · esc: your saved ones")
	case p.tab == gifTab:
		status = tr("your saved GIFs · ctrl+t: remove · esc: close")
	case p.tab == stickerTab && p.set < len(m.sets):
		head.put("‹", sAccent, func() tea.Cmd { return m.changeSet(-1) })
		head.put(cut(m.sets[p.set].Title, 18), sText, m.choosePack)
		head.put("›", sAccent, func() tea.Cmd { return m.changeSet(1) })
		status = tr("[ ]: other pack · ctrl+p: add or remove packs")
	}
	if p.tab == stickerTab {
		head.put(trf("%s packs", icons.packs), sDim, func() tea.Cmd { return m.openPacks(myPacks, "") })
	}
	if p.tab == stickerTab && p.query == "" {
		head.put(hint, sDim, nil) // the least important, so the one cut off
	}
	rows := []string{cut(head.text, inner)}

	switch {
	case p.loading && p.count() == 0:
		rows = append(rows, sDim.Render(shown(tr("loading…"))))
	case p.err != nil:
		rows = append(rows, sRed.Render(fit(chat.CleanLine(tr(p.err.Error())), inner)))
	case p.count() == 0:
		rows = append(rows, sDim.Render(shown(tr("nothing found"))))
	case p.tab == emojiTab:
		rows = append(rows, m.emojiRows(x, y+1)...)
	default:
		rows = append(rows, m.pickerGrid().lines(m)...)
	}
	_, h, cols, visible := m.grid()
	m.paneBar("picker", y+1, h*visible, rowsOf(p.count(), cols), visible, p.top, func(top int) tea.Cmd {
		p.top, p.cursor = top, within(p.cursor, top, cols, visible, p.count())
		return nil
	})
	if m.focus == onPicker {
		m.statusZones(y-1, status)
	}
	return box(rows, "", status, width, height, cAccent)
}

func (m *Model) emojiRows(x, y int) (rows []string) {
	p := m.pick
	w, _, cols, visible := m.grid()
	for r := p.top; r < p.top+visible && r*cols < p.count(); r++ {
		line := ""
		for c := 0; c < cols && r*cols+c < p.count(); c++ {
			i := r*cols + c
			style := lipgloss.NewStyle()
			if i == p.cursor {
				style = style.Background(cRow)
			}
			line += style.Render(pad(" "+p.emojis[i].Text, w))
			m.zone(x+c*w, y+r-p.top, w, func() tea.Cmd { return m.take(i) })
		}
		rows = append(rows, line)
	}
	return rows
}

func (m *Model) pickerGrid() grid {
	p := m.pick
	g := grid{files: p.files, x: m.sidebarWidth() + 2, y: m.conv.height + 4, cursor: p.cursor, top: p.top, clip: m.inner(), click: m.take}
	g.w, g.h, g.cols, g.rows = m.grid()
	g.rightClick = func(i int) tea.Cmd {
		p.cursor = i
		return m.stickerMenu(p.files[i], func() tea.Cmd { return m.sendFromMenu(p.files[i]) })
	}
	return g
}

func (m *Model) sendFromMenu(f chat.File) tea.Cmd {
	return tea.Batch(m.closePicker(), m.sendSticker(f))
}

// pickerPlacements lists the pictures of the picker and the suggestions.
func (m *Model) pickerPlacements() []placement {
	var out []placement
	if m.pick != nil && m.pick.tab != emojiTab && m.pickerHeight() >= 5 {
		out = m.pickerGrid().placements(m)
	}
	if m.assistHeight() > 0 {
		if m.assist.gallery {
			out = append(out, m.assistGrid().placements(m)...)
		}
	} else if m.suggestHeight() > 0 {
		out = append(out, m.suggestGrid().placements(m)...)
	}
	return out
}
