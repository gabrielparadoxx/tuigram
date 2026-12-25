package ui

import (
	"context"
	"fmt"
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tuigram/internal/chat"
)

// grid lays out files in cells of w by h, from the cell x, y of the screen on.
type grid struct {
	files             []chat.File
	x, y              int
	w, h, cols, rows  int
	cursor, top       int // the cursor is an entry, the top a row
	clip              image.Rectangle
	click, rightClick func(i int) tea.Cmd
}

// lines draws the cells. The pictures are laid over them later.
func (g grid) lines(m *Model) []string {
	var out []string
	for r := g.top; r < g.top+g.rows && r*g.cols < len(g.files); r++ {
		lines := make([]string, g.h)
		for c := 0; c < g.cols && r*g.cols+c < len(g.files); c++ {
			i := r*g.cols + c
			style := lipgloss.NewStyle()
			if i == g.cursor {
				style = style.Background(cRow)
			}
			for l := range g.h {
				text := ""
				if l == 0 && !g.files[i].HasPreview {
					text = " " + g.files[i].Emoji
				}
				lines[l] += style.Render(pad(cut(text, g.w), g.w))
				m.zone(g.x+c*g.w, g.y+(r-g.top)*g.h+l, g.w, func() tea.Cmd { return g.click(i) })
				m.zones[len(m.zones)-1].right = func() tea.Cmd { return g.rightClick(i) }
			}
		}
		out = append(out, lines...)
	}
	return out
}

func (g grid) placements(m *Model) []placement {
	var out []placement
	for i := g.top * g.cols; i < len(g.files) && i < (g.top+g.rows)*g.cols; i++ {
		f := g.files[i]
		pw, ph := m.cell.fit(f.W, f.H, g.w-2, max(1, g.h-1))
		if !f.HasPreview || pw == 0 {
			continue
		}
		w, h := pw*m.cell.w, ph*m.cell.h
		out = append(out, placement{
			key:  fmt.Sprintf("small:%s:%dx%d", f.Key, pw, ph),
			load: func(ctx context.Context) ([]byte, error) { return m.stillOf(ctx, chat.Message{File: &f}, w, h) },
			x:    g.x + (i%g.cols)*g.w + (g.w-pw)/2, y: g.y + (i/g.cols-g.top)*g.h, w: pw, h: ph, clip: g.clip,
		})
	}
	return out
}

// scrolled returns the top row which keeps the cursor visible.
func scrolled(top, cursor, cols, rows int) int {
	row := cursor / cols
	return max(min(top, row), row-rows+1, 0)
}

// sendSticker sends a sticker or GIF Telegram already has.
func (m *Model) sendSticker(f chat.File) tea.Cmd {
	if m.conv.chat == nil || !m.conv.chat.CanSend {
		return m.say(tr("You can't write here"), true)
	}
	o := outgoing{chatID: m.conv.chat.ID, topic: m.conv.topic, replyTo: m.replyTo, quote: m.quoted(), resend: &f}
	m.replyTo = 0
	return m.enqueue(o)
}

// stickerMenu is what can be done with a sticker or GIF besides sending it.
func (m *Model) stickerMenu(f chat.File, send func() tea.Cmd) tea.Cmd {
	items := []menuItem{{label: tr("send"), run: send}}
	if f.Kind != chat.Sticker {
		return m.showMenu(tr("GIF"), "", append(items, m.gifItems(f)...)...)
	}
	return m.showMenu(trf("sticker %s", f.Emoji), "", append(items, m.stickerItems(f)...)...)
}

func (m *Model) stickerItems(f chat.File) []menuItem {
	keep := func(on bool, ok string) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do(tr("That didn't work"), ok, func(ctx context.Context) error { return m.backend.KeepSticker(ctx, f, on) }, nil)
		}
	}
	return []menuItem{
		{label: tr("show its pack"), run: func() tea.Cmd { return m.openPackOf(f) }},
		{label: tr("add to favorites"), run: keep(true, tr("Added to your favorites"))},
		{label: tr("remove from favorites"), run: keep(false, tr("Removed from your favorites"))},
	}
}

func (m *Model) gifItems(f chat.File) []menuItem {
	keep := func(on bool, ok string) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do(tr("That didn't work"), ok, func(ctx context.Context) error { return m.backend.KeepGIF(ctx, f, on) }, nil)
		}
	}
	return []menuItem{
		{label: tr("add to saved GIFs"), run: keep(true, tr("Saved the GIF"))},
		{label: tr("remove from saved GIFs"), run: keep(false, tr("Removed the GIF"))},
	}
}
