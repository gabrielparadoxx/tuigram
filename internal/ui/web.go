package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

const (
	cardWidth = 64 // the most cells a preview of a link takes
	cardLines = 4  // of the description of the page
	// A small picture goes beside the text if that leaves room for some.
	thumbCols, thumbRows = 12, 5
	minCardText          = 24
)

// card is the preview of a link, drawn: lines which are all w wide, with a
// bar on the left that holds them together. pic is where its picture goes,
// counted from the top left of the card, if it has one.
type card struct {
	lines []string
	w     int
	pic   *pic
}

// webCard draws the preview of a link to fit in width cells. It's empty if
// previews are off, or there is no room.
func (c *conversation) webCard(web *chat.WebPage, width int) card {
	inner := min(width, cardWidth) - 2 // after the bar
	if web == nil || c.previews == PreviewsOff || inner < 10 {
		return card{}
	}
	photo := web.Photo
	if c.previews == PreviewsText || !photo.HasPicture() {
		photo = nil
	}
	// A small picture goes on the right, a large one under the text.
	var cols, rows int
	textW := inner
	if photo != nil && !web.Large {
		cols, rows = c.cell.fit(photo.W, photo.H, thumbCols, thumbRows)
		if inner-cols-1 >= minCardText {
			textW = inner - cols - 1
		} else {
			photo = nil
		}
	}

	type styled struct {
		text  string
		style func(...string) string
	}
	var text []styled
	head := web.Site
	if web.Duration > 0 {
		head = strings.TrimPrefix(head+" · ▶ "+clock(web.Duration), " · ")
	}
	if head != "" {
		text = append(text, styled{shownParts(cut(head, textW)), sAccent.Bold(true).Render})
	}
	for _, l := range ordered(clamp(wrap(web.Title, textW), 2, textW)) {
		text = append(text, styled{l, sText.Bold(true).Render})
	}
	desc := strings.Join(strings.Fields(web.Text), " ")
	if desc != "" {
		for _, l := range ordered(clamp(wrap(desc, textW), cardLines, textW)) {
			text = append(text, styled{l, sSubtext.Render})
		}
	}

	// The card is only as wide as what is in it.
	w := 0
	for _, t := range text {
		w = max(w, ansi.StringWidth(t.text))
	}
	out := card{}
	if photo != nil && !web.Large {
		w = textW + 1 + cols // the picture stays at the right edge
		out.pic = &pic{col: 2 + textW + 1, cols: cols, rows: rows, web: true}
	}
	if photo != nil && web.Large {
		cols, rows = c.cell.fit(photo.W, photo.H, min(inner, 44), min(12, max(4, c.height/2)))
		w = max(w, cols)
		out.pic = &pic{line: len(text), col: 2, cols: cols, rows: rows, web: true}
	}
	if w == 0 {
		return card{}
	}
	n := len(text)
	if out.pic != nil {
		n = max(n, out.pic.line+out.pic.rows)
	}
	bar := sAccent.Render("┃") + " "
	for i := range n {
		line := ""
		if i < len(text) {
			line = text[i].style(text[i].text)
		}
		out.lines = append(out.lines, bar+pad(line, w))
	}
	out.w = w + 2
	return out
}

// clamp keeps the first n lines, and marks that there was more.
func clamp(lines []string, n, width int) []string {
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	if len(lines) <= n {
		return lines
	}
	last := strings.TrimRight(lines[n-1], " ")
	if ansi.StringWidth(last)+1 > width {
		last = ansi.Truncate(last, width-1, "")
	}
	return append(lines[:n-1:n-1], last+"…")
}
