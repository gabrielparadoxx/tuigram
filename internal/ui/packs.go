package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

const (
	myPacks = iota
	trendingPacks
	foundPacks
)

// packsView is for adding and removing sticker packs: a list of them, and the
// content of one.
type packsView struct {
	tab         int
	query       string
	sets        []chat.StickerSet
	cursor, top int
	loading     bool
	err         error
	open        *packView
	// direct is set if the pack was opened without the list.
	direct bool
}

type packView struct {
	set         chat.StickerSet
	files       []chat.File
	cursor, top int
	loading     bool
	err         error
}

type (
	packsMsg struct {
		view *packsView
		sets []chat.StickerSet
		err  error
	}
	packMsg struct {
		view  *packView
		set   chat.StickerSet
		files []chat.File
		err   error
	}
)

func (m *Model) openPacks(tab int, query string) tea.Cmd {
	v := &packsView{tab: tab, query: query, loading: true}
	m.packs = v
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		if tab != myPacks {
			sets, err := m.backend.FindSets(ctx, query)
			return packsMsg{v, sets, err}
		}
		all, err := m.backend.StickerSets(ctx)
		var sets []chat.StickerSet
		for _, s := range all {
			if !s.List {
				sets = append(sets, s)
			}
		}
		return packsMsg{v, sets, err}
	}
}

func (m *Model) findPacks() tea.Cmd {
	return m.ask(tr("find sticker packs"), tr("name of a pack"), m.packs.query, 64, func(q string) tea.Cmd {
		if q == "" {
			return m.openPacks(trendingPacks, "")
		}
		return m.openPacks(foundPacks, q)
	})
}

func (m *Model) openPack(set chat.StickerSet) tea.Cmd {
	p := &packView{set: set, loading: true}
	m.packs.open = p
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		files, err := m.backend.Stickers(ctx, set)
		return packMsg{p, set, files, err}
	}
}

// openPackOf shows the pack a sticker is from.
func (m *Model) openPackOf(f chat.File) tea.Cmd {
	p := &packView{set: chat.StickerSet{Title: tr("sticker pack"), List: true}, loading: true}
	m.packs = &packsView{open: p, direct: true}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		set, err := m.backend.SetOf(ctx, f)
		if err != nil {
			return packMsg{p, p.set, nil, err}
		}
		files, err := m.backend.Stickers(ctx, set)
		return packMsg{p, set, files, err}
	}
}

func (m *Model) gotPack(msg packMsg) {
	p := msg.view
	p.loading, p.set, p.files, p.err = false, msg.set, msg.files, msg.err
}

// install adds a pack, or removes it after asking.
func (m *Model) install(set chat.StickerSet) tea.Cmd {
	if set.List {
		return nil
	}
	change := func(add bool, ok string) tea.Cmd {
		return m.do(tr("That didn't work"), ok, func(ctx context.Context) error { return m.backend.InstallSet(ctx, set, add) },
			func() tea.Cmd {
				m.sets = nil // loaded again when needed
				v := m.packs
				if v == nil {
					return nil
				}
				// Removed packs stay in view, so a mistake is easy to undo.
				for i := range v.sets {
					if v.sets[i].Ref == set.Ref {
						v.sets[i].Installed = add
					}
				}
				if v.open != nil && v.open.set.Ref == set.Ref {
					v.open.set.Installed = add
				}
				return nil
			})
	}
	if !set.Installed {
		return change(true, trf("Added %s", set.Title))
	}
	return m.confirm(trf("remove %s?", set.Title), tr("You can add it again later."), tr("remove"), func() tea.Cmd {
		return change(false, trf("Removed %s", set.Title))
	})
}

func (m *Model) closePack() {
	if m.packs.direct || m.packs.open == nil {
		m.packs = nil
		return
	}
	m.packs.open = nil
}

func (m *Model) keyPacks(k tea.KeyPressMsg) tea.Cmd {
	v := m.packs
	if v.open != nil {
		return m.keyPack(k)
	}
	move := func(by int) { v.cursor = min(max(0, v.cursor+by), max(0, len(v.sets)-1)) }
	switch k.String() {
	case "esc", "q", "h", "left":
		m.packs = nil
	case "1":
		return m.openPacks(myPacks, "")
	case "2":
		return m.openPacks(trendingPacks, "")
	case "/", "3":
		return m.findPacks()
	case "j", "down":
		move(1)
	case "k", "up":
		move(-1)
	case "pgdown", "ctrl+d":
		move(10)
	case "pgup", "ctrl+u":
		move(-10)
	case "g", "home":
		move(-len(v.sets))
	case "G", "end":
		move(len(v.sets))
	case "enter", "l", "right":
		if v.cursor < len(v.sets) {
			return m.openPack(v.sets[v.cursor])
		}
	case "a":
		if v.cursor < len(v.sets) {
			return m.install(v.sets[v.cursor])
		}
	}
	return nil
}

func (m *Model) keyPack(k tea.KeyPressMsg) tea.Cmd {
	p, g := m.packs.open, m.packGrid()
	move := func(by int) { p.cursor = min(max(0, p.cursor+by), max(0, len(p.files)-1)) }
	switch k.String() {
	case "esc", "q":
		m.closePack()
	case "h", "left":
		move(-1)
	case "l", "right":
		move(1)
	case "j", "down":
		move(g.cols)
	case "k", "up":
		move(-g.cols)
	case "pgdown", "ctrl+d":
		move(g.cols * g.rows)
	case "pgup", "ctrl+u":
		move(-g.cols * g.rows)
	case "a":
		return m.install(p.set)
	case "enter":
		if p.cursor < len(p.files) {
			return g.click(p.cursor)
		}
	case "m":
		if p.cursor < len(p.files) {
			return g.rightClick(p.cursor)
		}
	}
	return nil
}

func (m *Model) packGrid() grid {
	p, inner := m.packs.open, m.inner()
	width, height := max(1, inner.Dx()-2), max(1, inner.Dy()-2)
	g := grid{files: p.files, x: inner.Min.X + 1, y: inner.Min.Y + 2, w: min(12, width), h: min(6, height), cursor: p.cursor, clip: inner}
	g.cols, g.rows = max(1, width/g.w), max(1, height/g.h)
	g.top = scrolled(p.top, p.cursor, g.cols, g.rows)
	g.click = func(i int) tea.Cmd {
		f := p.files[i]
		m.packs = nil
		return tea.Batch(m.compose(), m.sendSticker(f))
	}
	g.rightClick = func(i int) tea.Cmd {
		p.cursor = i
		return m.stickerMenu(p.files[i], func() tea.Cmd { return g.click(i) })
	}
	return g
}

// heading is a row of buttons.
type heading struct {
	m        *Model
	x, y, at int
	text     string
}

func (h *heading) put(text string, style lipgloss.Style, act func() tea.Cmd) {
	w := ansi.StringWidth(text)
	if act != nil {
		h.m.zone(h.x+h.at, h.y, w+1, act)
	}
	h.text += style.Render(shown(text)) + "  "
	h.at += w + 2
}

func (m *Model) packsPane(width, height int) []string {
	v := m.packs
	x, inner := m.sidebarWidth()+2, width-4
	head := &heading{m: m, x: x, y: 1}
	m.closeZone(width, func() tea.Cmd { m.closePack(); return nil })
	problem := func(err error) string { return sRed.Render(fit(chat.CleanLine(tr(err.Error())), inner)) }

	if p := v.open; p != nil {
		g := m.packGrid()
		p.top = g.top
		m.paneBar("pack", 3, g.rows*g.h, rowsOf(len(p.files), g.cols), g.rows, g.top, func(top int) tea.Cmd {
			p.top, p.cursor = top, within(p.cursor, top, g.cols, g.rows, len(p.files))
			return nil
		})
		switch {
		case p.set.List: // not known yet
		case p.set.Installed:
			head.put(tr("a  remove this pack"), sRed, func() tea.Cmd { return m.install(p.set) })
		default:
			head.put(tr("a  add this pack"), sGreen.Bold(true), func() tea.Cmd { return m.install(p.set) })
		}
		rows := []string{cut(head.text, inner), ""}
		switch {
		case p.loading:
			rows = append(rows, sDim.Render(shown(tr("loading…"))))
		case p.err != nil:
			rows = append(rows, problem(p.err))
		default:
			rows = append(rows, g.lines(m)...)
		}
		return box(rows[:min(len(rows), max(0, height-2))], p.set.Title, tr("esc: back"), width, height, cAccent)
	}

	for i, name := range []string{tr("1 my packs"), tr("2 trending"), tr("/ find")} {
		style := sDim
		if i == v.tab {
			style = sAccent.Bold(true)
		}
		head.put(name, style, func() tea.Cmd {
			if i == foundPacks {
				return m.findPacks()
			}
			return m.openPacks(i, "")
		})
	}
	rows := []string{cut(head.text, inner), ""}
	if v.tab == foundPacks {
		rows[1] = sSubtext.Render(fit(trf("matching “%s”", v.query), inner))
	}
	space := max(1, height-2-len(rows))
	v.top = scrolled(v.top, v.cursor, 1, space)
	m.paneBar("packs", 1+len(rows), space, len(v.sets), space, v.top, func(top int) tea.Cmd {
		v.top, v.cursor = top, within(v.cursor, top, 1, space, len(v.sets))
		return nil
	})
	for i := v.top; i < len(v.sets) && i < v.top+space; i++ {
		s := v.sets[i]
		action, style := tr("+ add"), sGreen
		if s.Installed {
			action, style = tr("remove"), sDim
		}
		line := between(sText.Render(fit(s.Title, inner-3-ansi.StringWidth(action)))+sDim.Render("  "+shown(plural(s.Count, "sticker"))), style.Render(shown(action)), inner-2)
		y := 1 + len(rows)
		m.zone(x, y, inner, func() tea.Cmd { v.cursor = i; return m.openPack(s) })
		m.zone(x+inner-ansi.StringWidth(action)-1, y, ansi.StringWidth(action)+1, func() tea.Cmd { v.cursor = i; return m.install(s) })
		if i == v.cursor {
			line = sAccent.Render("▌ ") + line
		} else {
			line = "  " + line
		}
		rows = append(rows, line)
	}
	switch {
	case v.loading:
		rows = append(rows, sDim.Render(shownAfter(tr("  loading…"))))
	case v.err != nil:
		rows = append(rows, problem(v.err))
	case len(v.sets) == 0:
		rows = append(rows, sDim.Render(shownAfter(tr("  no packs"))))
	}
	return box(rows[:min(len(rows), max(0, height-2))], tr("sticker packs"), tr("esc: back"), width, height, cAccent)
}
